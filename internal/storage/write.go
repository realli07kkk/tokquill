package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/realli07kkk/tokquill/internal/core"
	"strconv"
	"time"
)

type Counts struct {
	Inserted   int64  `json:"inserted"`
	Duplicates int64  `json:"duplicates"`
	Skipped    int64  `json:"skipped"`
	Bindings   int64  `json:"bindings"`
	Discarded  int64  `json:"discarded"`
	Issue      string `json:"issue,omitempty"`
}
type Session struct {
	ctx      context.Context
	db       *DB
	agent    core.Descriptor
	root     string
	guard    func() error
	src      core.Source
	seen     map[[2]string]bool
	cp       core.Checkpoint
	OnInsert func(int64)
	Counts
}

func (d *DB) Interrupt(ctx context.Context) error {
	_, e := d.write.ExecContext(ctx, "UPDATE scan_status SET result='interrupted',issue_code=coalesce(issue_code,'INTERRUPTED'),finished_ms=? WHERE result='running'", time.Now().UnixMilli())
	return classify(e)
}

// 执行前目录丢失或信任变化时，也要使旧的成功状态失效。禁止在此路径清游标。
func (d *DB) Blocked(ctx context.Context, id, root, issue string) error {
	now := time.Now().UnixMilli()
	_, e := d.write.ExecContext(ctx, `UPDATE scan_status SET result='failed',issue_code=?,
started_ms=?,finished_ms=?,inserted_count=0,duplicate_count=0,skipped_count=0
WHERE agent_id=? AND root_id=?`, issue, now, now, id, root)
	return classify(e)
}

func (d *DB) Start(ctx context.Context, a core.Descriptor, root string, replay bool, guard func() error) (*Session, error) {
	s := &Session{ctx: ctx, db: d, agent: a, root: root, guard: guard, seen: map[[2]string]bool{}}
	err := d.tx(ctx, func(t *sql.Tx) error {
		if _, e := t.ExecContext(ctx, "INSERT OR IGNORE INTO agents VALUES(?,?,?)", a.ID, a.Origin(), a.Identity); e != nil {
			return e
		}
		var id int
		if e := t.QueryRowContext(ctx, "SELECT identity_version FROM agents WHERE agent_id=?", a.ID).Scan(&id); e != nil {
			return e
		}
		if id != a.Identity {
			return core.Incompatible
		}
		if !replay {
			var low, high int
			if e := t.QueryRowContext(ctx, `SELECT coalesce(min(state_version),?),coalesce(max(state_version),?)
FROM source_checkpoints WHERE agent_id=? AND root_id=?`, a.State, a.State, a.ID, root).Scan(&low, &high); e != nil {
				return e
			}
			// 无变化的增量扫描不能证明先前跳过的记录已经修复。
			var previous string
			// 失败时未确认出错行，下次会原位重试。同名的批次诊断才需跨扫描保留。
			e := t.QueryRowContext(ctx, "SELECT coalesce(issue_code,'') FROM scan_status WHERE agent_id=? AND root_id=? AND result<>'failed'", a.ID, root).Scan(&previous)
			if e != nil && e != sql.ErrNoRows {
				return e
			}
			switch previous {
			case "PARTIAL_USAGE", "MALFORMED_RECORD", "UNKNOWN_MODEL", "RESET_BASELINE", "AMBIGUOUS_ID":
				s.Issue = previous
			}
			if low != a.State || high != a.State {
				if a.Origin() != "builtin" || a.CompatibleState <= 0 || low != high || low != a.CompatibleState || low >= a.State {
					return core.Code("INCOMPATIBLE_STATE")
				}
				// 旧版只留下目录级告警，无法定位到文件。仅有告警的目录需重核一次。
				if s.Issue != "" {
					replay = true
					s.Issue = ""
				} else if _, e := t.ExecContext(ctx, "UPDATE source_checkpoints SET state_version=? WHERE agent_id=? AND root_id=?", a.State, a.ID, root); e != nil {
					return e
				}
			}
		}
		if replay {
			if _, e := t.ExecContext(ctx, "DELETE FROM source_checkpoints WHERE agent_id=? AND root_id=?", a.ID, root); e != nil {
				return e
			}
		}
		_, e := t.ExecContext(ctx, `INSERT INTO scan_status(agent_id,root_id,started_ms,result,issue_code) VALUES (?,?,?,'running',nullif(?,''))
ON CONFLICT DO UPDATE SET started_ms=excluded.started_ms,finished_ms=NULL,result='running',issue_code=excluded.issue_code,inserted_count=0,duplicate_count=0,skipped_count=0`, a.ID, root, time.Now().UnixMilli(), s.Issue)
		return e
	})
	return s, err
}
func (s *Session) Finish(result, issue string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	now := time.Now().UnixMilli()
	_, e := s.db.write.ExecContext(ctx, `UPDATE scan_status SET result=?,issue_code=nullif(?,''),finished_ms=?,last_success_ms=CASE WHEN ?='success' THEN ? ELSE last_success_ms END WHERE agent_id=? AND root_id=?`, result, issue, now, result, now, s.agent.ID, s.root)
	return classify(e)
}
func (s *Session) Open(src core.Source) (core.Checkpoint, error) {
	key := [2]string{src.Key, src.Generation}
	if s.src.Key != "" || !src.Valid() || s.seen[key] || len(s.seen) >= 1000000 {
		return core.Checkpoint{}, core.Protocol
	}
	s.seen[key] = true
	p, e := s.load(s.db.read, src)
	if e == nil {
		s.src = src
		s.cp = p
	}
	return p, classify(e)
}

// Touch 记录已被内存快速路径确认未变化的来源，供扫描完成后安全回收已删文件的陈旧游标。
func (s *Session) Touch(src core.Source) {
	if !src.Valid() {
		return
	}
	s.seen[[2]string{src.Key, src.Generation}] = true
}

// SeenSources 包含已打开及走快速路径的每一代来源。
func (s *Session) SeenSources() int {
	if s == nil {
		return 0
	}
	return len(s.seen)
}

// PruneStaleCheckpoints 仅在整目录扫描完全成功后清理不再存在于磁盘的旧游标，避免游标表无限增长。
func (s *Session) PruneStaleCheckpoints(ctx context.Context) error {
	rows, err := s.db.read.QueryContext(ctx, `SELECT source_key,generation FROM source_checkpoints WHERE agent_id=? AND root_id=?`, s.agent.ID, s.root)
	if err != nil {
		return classify(err)
	}
	var stale [][2]string
	for rows.Next() {
		var k [2]string
		if err = rows.Scan(&k[0], &k[1]); err != nil {
			rows.Close()
			return classify(err)
		}
		if !s.seen[k] {
			stale = append(stale, k)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(stale) == 0 {
		return classify(err)
	}
	return s.db.tx(ctx, func(t *sql.Tx) error {
		del, e := t.PrepareContext(ctx, `DELETE FROM source_checkpoints WHERE agent_id=? AND root_id=? AND source_key=? AND generation=?`)
		if e != nil {
			return e
		}
		defer del.Close()
		for _, k := range stale {
			if _, e = del.ExecContext(ctx, s.agent.ID, s.root, k[0], k[1]); e != nil {
				return e
			}
		}
		return nil
	})
}
func (s *Session) load(q reader, src core.Source) (core.Checkpoint, error) {
	var cp core.Checkpoint
	var role, state string
	var v int
	var pos int64
	err := q.QueryRowContext(s.ctx, `SELECT role,state_version,rev,position,state_json FROM source_checkpoints WHERE agent_id=? AND root_id=? AND source_key=? AND generation=?`, s.agent.ID, s.root, src.Key, src.Generation).Scan(&role, &v, &cp.Rev, &pos, &state)
	if err == sql.ErrNoRows {
		return cp, nil
	}
	if err != nil {
		return cp, err
	}
	cp.Cursor = &core.Cursor{Position: strconv.FormatInt(pos, 10)}
	if v != s.agent.State || role != src.Role || cp.Rev > core.Max || json.Unmarshal([]byte(state), &cp.Cursor.State) != nil || !cp.Cursor.Valid() {
		return core.Checkpoint{}, core.Code("INCOMPATIBLE_STATE")
	}
	return cp, nil
}
func (s *Session) End() error {
	if s.src.Key == "" {
		return core.Protocol
	}
	s.src = core.Source{}
	return nil
}
func (s *Session) Closed() bool { return s.src.Key == "" }
func (s *Session) Commit(b core.Batch) (core.Checkpoint, error) {
	if err := b.Normalize(s.src.Role, s.cp); err != nil {
		return s.cp, err
	}
	if s.guard != nil {
		if err := s.guard(); err != nil {
			return s.cp, err
		}
	}
	ctx := s.ctx
	a := s.agent.ID
	src := s.src
	n := Counts{}
	now := time.Now().UnixMilli()
	for _, d := range b.Diagnostics {
		n.Skipped += d.Count
		if d.Code != "SKIPPED_METADATA" && d.Code != "INHERITED_PREFIX" {
			n.Issue = d.Code
		}
	}
	state, _ := json.Marshal(b.Cursor.State)
	err := s.db.tx(ctx, func(t *sql.Tx) error {
		old, e := s.load(t, src)
		if e != nil {
			return e
		}
		if old.Rev != b.Rev || old.Cursor.Offset() != s.cp.Cursor.Offset() {
			return core.Stale
		}
		var id int
		if e = t.QueryRowContext(ctx, "SELECT identity_version FROM agents WHERE agent_id=?", a).Scan(&id); e != nil {
			return e
		}
		if id != s.agent.Identity {
			return core.Incompatible
		}
		if len(b.Events) > 0 {
			var insID, selHash, insPlain, insLinked, delBind *sql.Stmt
			if len(b.Events) > 1 {
				if insID, e = t.PrepareContext(ctx, "INSERT INTO event_ids VALUES(?,?,?,?,NULL) ON CONFLICT DO NOTHING"); e != nil {
					return e
				}
				defer insID.Close()
			}
			defer func() {
				for _, st := range []*sql.Stmt{selHash, insPlain, insLinked, delBind} {
					if st != nil {
						st.Close()
					}
				}
			}()
			for _, ev := range b.Events {
				fresh, e := insert(ctx, t, a, ev, len(b.Events) > 1, insID, &selHash, &insPlain, &insLinked, &delBind)
				if e != nil {
					return e
				}
				if fresh {
					n.Inserted++
				} else {
					n.Duplicates++
				}
			}
		}
		for _, v := range b.Bindings {
			used, e := bind(ctx, t, a, v, now)
			if e != nil {
				return e
			}
			if used {
				n.Bindings++
			} else {
				n.Discarded++
			}
		}
		var r sql.Result
		if old.Rev == 0 {
			r, e = t.ExecContext(ctx, `INSERT INTO source_checkpoints VALUES(?,?,?,?,?,?,1,?,?,?)`, a, s.root, src.Key, src.Generation, src.Role, s.agent.State, b.Cursor.Offset(), string(state), now)
		} else {
			r, e = t.ExecContext(ctx, `UPDATE source_checkpoints SET rev=rev+1,position=?,state_json=?,updated_ms=? WHERE agent_id=? AND root_id=? AND source_key=? AND generation=? AND rev=? AND position=?`, b.Cursor.Offset(), string(state), now, a, s.root, src.Key, src.Generation, b.Rev, old.Cursor.Offset())
		}
		if e != nil {
			return e
		}
		if rows, _ := r.RowsAffected(); rows != 1 {
			return core.Stale
		}
		_, e = t.ExecContext(ctx, `UPDATE scan_status SET inserted_count=inserted_count+?,duplicate_count=duplicate_count+?,skipped_count=skipped_count+?,issue_code=coalesce(nullif(?,''),issue_code) WHERE agent_id=? AND root_id=?`, n.Inserted, n.Duplicates, n.Skipped, n.Issue, a, s.root)
		return e
	})
	if err != nil {
		return s.cp, err
	}
	s.Inserted += n.Inserted
	s.Duplicates += n.Duplicates
	s.Skipped += n.Skipped
	s.Bindings += n.Bindings
	s.Discarded += n.Discarded
	if n.Issue != "" {
		s.Issue = n.Issue
	}
	s.cp = core.Checkpoint{Rev: b.Rev + 1, Cursor: b.Cursor}
	if s.OnInsert != nil && n.Inserted > 0 {
		s.OnInsert(n.Inserted)
	}
	return s.cp, nil
}
func insert(ctx context.Context, t *sql.Tx, a string, v core.Event, batch bool, insID *sql.Stmt, selHash, insPlain, insLinked, delBind **sql.Stmt) (bool, error) {
	hash := v.Fact()
	var r sql.Result
	var e error
	if insID != nil {
		r, e = insID.ExecContext(ctx, a, v.Key, v.Link, hash)
	} else {
		r, e = t.ExecContext(ctx, "INSERT INTO event_ids VALUES(?,?,?,?,NULL) ON CONFLICT DO NOTHING", a, v.Key, v.Link, hash)
	}
	if e != nil {
		return false, e
	}
	if n, _ := r.RowsAffected(); n == 0 {
		var prior string
		if batch {
			if *selHash == nil {
				if *selHash, e = t.PrepareContext(ctx, "SELECT fact_hash FROM event_ids WHERE agent_id=? AND event_key=?"); e != nil {
					return false, e
				}
			}
			e = (*selHash).QueryRowContext(ctx, a, v.Key).Scan(&prior)
		} else {
			e = t.QueryRowContext(ctx, "SELECT fact_hash FROM event_ids WHERE agent_id=? AND event_key=?", a, v.Key).Scan(&prior)
		}
		if e == sql.ErrNoRows {
			return false, core.BindingConflict
		}
		if e == nil && prior != hash {
			return false, core.Conflict
		}
		return false, e
	}
	if v.Link == nil {
		const sqlPlain = `INSERT INTO usage_events(agent_id,event_key,at_ms,project_key,model,input,cache_read,cache_write,output,input_total,latency_ms) VALUES(?,?,?,?,?,?,?,?,?,?,NULL)`
		if batch {
			if *insPlain == nil {
				if *insPlain, e = t.PrepareContext(ctx, sqlPlain); e != nil {
					return false, e
				}
			}
			_, e = (*insPlain).ExecContext(ctx, a, v.Key, v.At, v.Project, v.Model, v.Input, v.Read, v.Write, v.Output, v.InputTotal)
		} else {
			_, e = t.ExecContext(ctx, sqlPlain, a, v.Key, v.At, v.Project, v.Model, v.Input, v.Read, v.Write, v.Output, v.InputTotal)
		}
		return true, e
	}
	const sqlLinked = `INSERT INTO usage_events(agent_id,event_key,at_ms,project_key,model,input,cache_read,cache_write,output,input_total,latency_ms) VALUES(?,?,?,?,?,?,?,?,?,?,(SELECT latency_ms FROM latency_bindings WHERE agent_id=? AND link_key=?))`
	if batch {
		if *insLinked == nil {
			if *insLinked, e = t.PrepareContext(ctx, sqlLinked); e != nil {
				return false, e
			}
		}
		_, e = (*insLinked).ExecContext(ctx, a, v.Key, v.At, v.Project, v.Model, v.Input, v.Read, v.Write, v.Output, v.InputTotal, a, v.Link)
		if e == nil {
			if *delBind == nil {
				if *delBind, e = t.PrepareContext(ctx, "DELETE FROM latency_bindings WHERE agent_id=? AND link_key=?"); e != nil {
					return false, e
				}
			}
			_, e = (*delBind).ExecContext(ctx, a, v.Link)
		}
	} else {
		_, e = t.ExecContext(ctx, sqlLinked, a, v.Key, v.At, v.Project, v.Model, v.Input, v.Read, v.Write, v.Output, v.InputTotal, a, v.Link)
		if e == nil {
			_, e = t.ExecContext(ctx, "DELETE FROM latency_bindings WHERE agent_id=? AND link_key=?", a, v.Link)
		}
	}
	return true, e
}
func bind(ctx context.Context, t *sql.Tx, a string, b core.Binding, now int64) (bool, error) {
	var key string
	var gone bool
	var prior *int64
	e := t.QueryRowContext(ctx, `SELECT i.event_key,i.purged_ms IS NOT NULL,u.latency_ms FROM event_ids i LEFT JOIN usage_events u USING(agent_id,event_key) WHERE i.agent_id=? AND i.link_key=?`, a, b.Link).Scan(&key, &gone, &prior)
	if e == sql.ErrNoRows {
		r, e := t.ExecContext(ctx, `INSERT INTO latency_bindings VALUES(?,?,?,?) ON CONFLICT DO UPDATE SET latency_ms=excluded.latency_ms WHERE latency_ms=excluded.latency_ms`, a, b.Link, b.MS, now)
		if e == nil {
			if n, _ := r.RowsAffected(); n == 0 {
				return false, core.BindingConflict
			}
		}
		return true, e
	}
	if e != nil || gone {
		return false, e
	}
	if prior != nil && *prior != b.MS {
		return false, core.BindingConflict
	}
	_, e = t.ExecContext(ctx, "UPDATE usage_events SET latency_ms=? WHERE agent_id=? AND event_key=?", b.MS, a, key)
	return true, e
}
