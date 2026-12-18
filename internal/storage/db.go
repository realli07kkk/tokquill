// Package storage 管理 TokQuill 专用数据库。调用写入口前须持有扫描锁。
package storage

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"github.com/realli07kkk/tokquill/internal/core"
	_ "modernc.org/sqlite"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed 001.sql
var schema string

//go:embed archive.sql
var archive string

type DB struct {
	read, write    *sql.DB
	mu             sync.Mutex
	tombstoneReady bool
	tombstoneHasCl bool
	tombstoneCl    Cleanup
	tombstones     int64
}

func (d *DB) Close() {
	if d.read != nil {
		d.read.Close()
	}
	if d.write != nil {
		d.write.Close()
	}
}

type reader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func classify(err error) error {
	if err == nil {
		return nil
	}
	var code core.Code
	if errors.As(err, &code) {
		return code
	}
	if errors.Is(err, context.Canceled) {
		return core.Code("CANCELLED")
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "integer overflow"), strings.Contains(s, "REAL value in INTEGER"):
		return core.Overflow
	case strings.Contains(s, "SQLITE_BUSY"), strings.Contains(s, "locked"), errors.Is(err, context.DeadlineExceeded):
		return core.Busy
	}
	return core.Storage
}
func pool(path string, ro bool) (*sql.DB, error) {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	q := url.Values{"_pragma": {"busy_timeout(5000)", "foreign_keys(1)", "trusted_schema(0)", "cache_size(-8000)", "temp_store(MEMORY)"}}
	if ro {
		q.Set("mode", "ro")
		q.Add("_pragma", "query_only(1)")
	} else {
		q.Set("_txlock", "immediate")
		q.Add("_pragma", "synchronous(NORMAL)")
		// 按本轮 WAL 的有效帧调度被动回写，文件分配长度在复用后仍可能很大。
		q.Add("_pragma", "wal_autocheckpoint(4096)")
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: q.Encode()}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	if ro {
		db.SetMaxOpenConns(4)
		db.SetMaxIdleConns(2)
		db.SetConnMaxIdleTime(2 * time.Minute)
	} else {
		db.SetMaxOpenConns(1)
	}
	return db, nil
}

const structure = "SELECT coalesce(group_concat(sql,char(10) ORDER BY name),'') FROM sqlite_schema WHERE name NOT LIKE 'sqlite_%'"

var expected = sync.OnceValue(func() string {
	db, e := sql.Open("sqlite", ":memory:")
	if e != nil {
		return ""
	}
	defer db.Close()
	if _, e = db.Exec(schema); e != nil {
		return ""
	}
	var s string
	db.QueryRow(structure).Scan(&s)
	return s
})

func inspect(ctx context.Context, q reader, allowNew bool) (bool, error) {
	var id, v int
	var ddl string
	err := q.QueryRowContext(ctx, "SELECT application_id,user_version FROM pragma_application_id,pragma_user_version").Scan(&id, &v)
	if err != nil {
		return false, err
	}
	if err = q.QueryRowContext(ctx, structure).Scan(&ddl); err != nil {
		return false, err
	}
	if allowNew && id == 0 && v == 0 && ddl == "" {
		return true, nil
	}
	if id != 0x54513031 || v != 1 || ddl == "" || ddl != expected() {
		return false, core.Incompatible
	}
	return false, nil
}
func verify(ctx context.Context, db *sql.DB, ro bool) error {
	var version, mode string
	var fk, busy, syncMode, queryOnly int
	err := db.QueryRowContext(ctx, "SELECT sqlite_version(),journal_mode,foreign_keys,timeout,synchronous,query_only FROM pragma_journal_mode,pragma_foreign_keys,pragma_busy_timeout,pragma_synchronous,pragma_query_only").Scan(&version, &mode, &fk, &busy, &syncMode, &queryOnly)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(version, "3.") || mode != "wal" || fk != 1 || busy != 5000 || (queryOnly == 1) != ro || !ro && syncMode != 1 {
		return core.Incompatible
	}
	return nil
}

// 只读打开不创建库。新建和迁移前先核查旧文件，写事务内再次确认。
func Open(ctx context.Context, dir string, writable bool) (*DB, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	path := filepath.Join(dir, "usage.db")
	st, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, core.Storage
	}
	if err == nil {
		if !st.Mode().IsRegular() {
			return nil, core.Incompatible
		}
		p, e := pool(path, true)
		if e != nil {
			return nil, classify(e)
		}
		_, e = inspect(ctx, p, writable)
		if e == nil && !writable {
			e = verify(ctx, p, true)
			if e == nil {
				return &DB{read: p}, nil
			}
		}
		p.Close()
		if e != nil {
			return nil, classify(e)
		}
	} else if !writable {
		return nil, os.ErrNotExist
	} else {
		f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if e != nil {
			return nil, core.Storage
		}
		f.Close()
	}
	p, err := pool(path, false)
	if err != nil {
		return nil, classify(err)
	}
	d := &DB{write: p}
	if _, err = p.ExecContext(ctx, "PRAGMA journal_mode=WAL"); err == nil {
		err = verify(ctx, p, false)
	}
	if err == nil {
		err = d.tx(ctx, func(t *sql.Tx) error {
			fresh, e := inspect(ctx, t, true)
			if e == nil && fresh {
				_, e = t.ExecContext(ctx, schema)
			}
			return e
		})
	}
	if err == nil {
		d.read, err = pool(path, true)
	}
	if err == nil {
		err = verify(ctx, d.read, true)
	}
	if err != nil {
		d.Close()
		return nil, classify(err)
	}
	return d, nil
}
func (d *DB) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	t, e := d.write.BeginTx(ctx, nil)
	if e != nil {
		return classify(e)
	}
	defer t.Rollback()
	if e = fn(t); e != nil {
		return classify(e)
	}
	return classify(t.Commit())
}

type Cleanup struct {
	At       int64 `json:"at_ms"`
	Archived int64 `json:"archived"`
	Expired  int64 `json:"expired"`
}

func (d *DB) Archive(ctx context.Context, now int64) (Cleanup, error) {
	c := Cleanup{At: now}
	err := d.tx(ctx, func(t *sql.Tx) error {
		for _, stmt := range strings.Split(archive, ";") {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			args := []any{sql.Named("cut_day", now/core.Day-29)}
			if strings.Contains(stmt, ":now_ms") {
				args = append(args, sql.Named("now_ms", now))
			}
			r, e := t.ExecContext(ctx, stmt, args...)
			if e != nil {
				return e
			}
			c.Archived, _ = r.RowsAffected()
		}
		r, e := t.ExecContext(ctx, "DELETE FROM latency_bindings WHERE first_seen_ms<=?", now-30*core.Day)
		if e != nil {
			return e
		}
		c.Expired, _ = r.RowsAffected()
		_, e = t.ExecContext(ctx, "INSERT OR REPLACE INTO cleanup VALUES (1,?,?,?)", now, c.Archived, c.Expired)
		return e
	})
	if err != nil {
		return Cleanup{}, err
	}
	d.mu.Lock()
	if d.tombstoneReady {
		d.tombstones += c.Archived
		d.tombstoneHasCl = true
		d.tombstoneCl = c
	}
	d.mu.Unlock()
	if c.Archived > 0 || c.Expired > 0 {
		// 自动检查点已经按帧数运行，归档不另做一次强制回写。
		_, _ = d.write.ExecContext(ctx, "PRAGMA optimize")
	}
	return c, nil
}

// ArchiveIfNeeded 在没有待归档明细与过期时延且已有清理记录时跳过写事务，避免空闲轮询反复刷 WAL。
func (d *DB) ArchiveIfNeeded(ctx context.Context, now int64) (Cleanup, error) {
	var c Cleanup
	err := d.read.QueryRowContext(ctx, "SELECT at_ms,archived,expired FROM cleanup").Scan(&c.At, &c.Archived, &c.Expired)
	if err == nil {
		var marker int
		oldEvents := d.read.QueryRowContext(ctx, "SELECT 1 FROM usage_events WHERE day < ? LIMIT 1", now/core.Day-29).Scan(&marker)
		if oldEvents == sql.ErrNoRows {
			oldBindings := d.read.QueryRowContext(ctx, "SELECT 1 FROM latency_bindings WHERE first_seen_ms<=? LIMIT 1", now-30*core.Day).Scan(&marker)
			if oldBindings == sql.ErrNoRows {
				return c, nil
			}
			if oldBindings != nil {
				return Cleanup{}, classify(oldBindings)
			}
		} else if oldEvents != nil {
			return Cleanup{}, classify(oldEvents)
		}
	} else if err != sql.ErrNoRows {
		return Cleanup{}, classify(err)
	}
	return d.Archive(ctx, now)
}

// Checkpoint 触发一次非阻塞 WAL 检查点，限制常驻场景下的 WAL 体积。
func (d *DB) Checkpoint(ctx context.Context) {
	if d == nil || d.write == nil {
		return
	}
	_, _ = d.write.ExecContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)")
}
