package storage

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/realli07kkk/tokquill/internal/core"
	"math"
	"strconv"
	"strings"
	"time"
)

var names = []string{"input", "cache_read", "cache_write", "output", "input_total", "total"}

type Filter struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Agent    string `json:"agent"`
	Project  string `json:"project"`
	Model    string `json:"model"`
	Group    string `json:"group_by"`
	Cursor   string `json:"cursor"`
	Limit    int    `json:"limit"`
	TZOffset int    `json:"tz_offset_minutes,omitempty"`
}

func Date(day int64) string { return time.UnixMilli(day * core.Day).UTC().Format(time.DateOnly) }
func (f Filter) bounds() (int64, int64, error) {
	l, e := time.Parse(time.DateOnly, f.From)
	h, e2 := time.Parse(time.DateOnly, f.To)
	if e != nil || e2 != nil || !h.After(l) || f.TZOffset < -840 || f.TZOffset > 840 || f.Agent != "" && !core.AgentID(f.Agent) || f.Project != "" && f.Project != "~" && !core.Digest(f.Project) || f.Model != "" && f.Model != "~" && !core.Model(f.Model) {
		return 0, 0, core.Invalid
	}
	return l.UnixMilli() / core.Day, h.UnixMilli() / core.Day, nil
}
func (f Filter) where() (string, []any) {
	var clause string
	var args []any
	for i, v := range []string{f.Agent, f.Project, f.Model} {
		if v != "" {
			col := []string{"agent_id", "project_key", "model"}[i]
			if v == "~" {
				clause += " AND coalesce(" + col + ",'')=''"
			} else {
				clause += " AND " + col + "=?"
				args = append(args, v)
			}
		}
	}
	return clause, args
}

type Bucket struct {
	Key     *string                `json:"key"`
	N       int64                  `json:"event_count"`
	Metrics map[string]core.Metric `json:"metrics"`
}
type Overview struct {
	Bucket
	Groups   []Bucket `json:"groups"`
	Coverage string   `json:"coverage"`
	At       int64    `json:"snapshot_ms"`
}
type counts [13]int64

func (c counts) bucket(key string) Bucket {
	b := Bucket{N: c[0], Metrics: map[string]core.Metric{}}
	if key != "" {
		b.Key = &key
	}
	for i, n := range names {
		b.Metrics[n] = core.Measure(c[1+i*2], c[2+i*2], c[0])
	}
	return b
}

// detailRange 在同一快照中通过索引探测两端，全部命中才省去时间索引的逐条回表。
// 窄窗口和指定 Agent 的查询仍通过索引定位。探测和读取之间不能切换快照。
func detailRange(ctx context.Context, tx *sql.Tx, f Filter, lo, hi int64) (string, []any, error) {
	clause, params := f.where()
	offset := int64(f.TZOffset) * 60000
	from, to := lo*core.Day-offset, hi*core.Day-offset
	if f.Agent == "" {
		var all bool
		err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS(SELECT 1 FROM usage_events WHERE at_ms<?)
          AND NOT EXISTS(SELECT 1 FROM usage_events WHERE at_ms>=?)`, from, to).Scan(&all)
		if err != nil {
			return "", nil, err
		}
		if all {
			return " WHERE 1=1" + clause, params, nil
		}
	}
	if f.TZOffset == 0 && f.Group != "hour" && f.Agent == "" {
		return " WHERE day>=? AND day<?" + clause, append([]any{lo, hi}, params...), nil
	}
	return " WHERE at_ms>=? AND at_ms<?" + clause, append([]any{from, to}, params...), nil
}

// 每一侧先按同一维度聚合，避免日桶与明细互相放大。
func (d *DB) Overview(ctx context.Context, f Filter) (Overview, error) {
	var total counts
	out := Overview{Bucket: total.bucket(""), Groups: []Bucket{}, At: time.Now().UnixMilli()}
	lo, hi, e := f.bounds()
	if e != nil {
		return out, e
	}
	key, ok := map[string]string{"": "''", "day": "date(day*86400,'unixepoch')", "hour": "''", "agent": "agent_id", "project": "coalesce(project_key,'')", "model": "coalesce(model,'')"}[f.Group]
	if !ok {
		return out, core.Invalid
	}
	if d == nil {
		return out, nil
	}
	table := "daily_usage"
	if f.Project != "" || f.Model != "" || f.Group == "project" || f.Group == "model" {
		table += "_groups"
	}
	history, detail, outer := "sum(event_count) n", "count(*)", "sum(n)"
	for _, n := range names {
		history += fmt.Sprintf(",sum(%[1]s_sum) %[1]s_s,sum(%[1]s_known) %[1]s_k", n)
		detail += fmt.Sprintf(",coalesce(sum(%s),0),count(%s)", n, n)
		outer += fmt.Sprintf(",sum(%s_s),sum(%s_k)", n, n)
	}
	clause, params := f.where()
	histWhere := " WHERE day>=? AND day<?" + clause + " GROUP BY 1 "
	histArgs := append([]any{lo, hi}, params...)
	detailKey := key
	var detailArgs []any
	tx, e := d.read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return out, classify(e)
	}
	defer tx.Rollback()
	detailWhere, whereArgs, e := detailRange(ctx, tx, f, lo, hi)
	if e != nil {
		return out, classify(e)
	}
	detailWhere += " GROUP BY 1 "
	if f.TZOffset != 0 || f.Group == "hour" {
		// 存储保持 UTC；近期明细有精确毫秒，按请求时区偏移对齐本地日界/小时界，已归档日桶继续按日汇总合并（按小时分组时归档行记为空键）。
		offsetMs := int64(f.TZOffset) * 60_000
		switch f.Group {
		case "day":
			detailKey = "date((CASE WHEN at_ms+?>=0 THEN (at_ms+?)/86400000 ELSE (at_ms+?-86399999)/86400000 END)*86400,'unixepoch')"
			detailArgs = append(detailArgs, offsetMs, offsetMs, offsetMs)
		case "hour":
			detailKey = "strftime('%Y-%m-%d %H',(CASE WHEN at_ms+?>=0 THEN (at_ms+?)/3600000 ELSE (at_ms+?-3599999)/3600000 END)*3600,'unixepoch')"
			detailArgs = append(detailArgs, offsetMs, offsetMs, offsetMs)
		}
	}
	detailArgs = append(detailArgs, whereArgs...)
	q := "WITH buckets AS (SELECT " + key + " AS k," + history + " FROM " + table + histWhere + " UNION ALL SELECT " + detailKey + "," + detail + " FROM usage_events" + detailWhere + ") SELECT k," + outer + " FROM buckets GROUP BY k ORDER BY k"
	rows, e := tx.QueryContext(ctx, q, append(histArgs, detailArgs...)...)
	if e != nil {
		return out, classify(e)
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var c counts
		dest := []any{&k}
		for i := range c {
			dest = append(dest, &c[i])
		}
		if e = rows.Scan(dest...); e != nil {
			return out, classify(e)
		}
		for i, v := range c {
			if v > math.MaxInt64-total[i] {
				return out, core.Overflow
			}
			total[i] += v
		}
		if f.Group != "" {
			out.Groups = append(out.Groups, c.bucket(k))
		}
	}
	if e = rows.Err(); e != nil {
		return out, classify(e)
	}
	out.Bucket = total.bucket("")
	return out, classify(tx.Commit())
}

type Row struct {
	Agent      string  `json:"agent_id"`
	At         int64   `json:"at_ms"`
	Project    *string `json:"project_key"`
	Model      *string `json:"model"`
	Input      *int64  `json:"input"`
	Read       *int64  `json:"cache_read"`
	Write      *int64  `json:"cache_write"`
	Output     *int64  `json:"output"`
	InputTotal *int64  `json:"input_total"`
	Total      *int64  `json:"total"`
	Latency    *int64  `json:"latency_ms"`
}
type Page struct {
	Rows      []Row  `json:"rows"`
	Next      string `json:"next_cursor"`
	Since     string `json:"retained_from"`
	Truncated bool   `json:"truncated"`
}
type position struct {
	Version            int
	Filter, Agent, Key string
	At                 int64
}

func (d *DB) Recent(ctx context.Context, f Filter, now int64) (Page, error) {
	cut := now/core.Day - 29
	out := Page{Rows: []Row{}, Since: Date(cut)}
	lo, hi, e := f.bounds()
	if e != nil || f.Limit < 1 || f.Limit > 500 {
		return out, core.Invalid
	}
	out.Truncated = lo < cut
	lo = max(lo, cut)
	clause, args := f.where()
	fingerprint := core.Key(f.From, f.To, f.Agent, f.Project, f.Model, strconv.Itoa(f.TZOffset))
	if f.Cursor != "" {
		var pos position
		b, e := base64.RawURLEncoding.DecodeString(f.Cursor)
		if e != nil || len(b) > 512 || json.Unmarshal(b, &pos) != nil || pos.Version != 1 || pos.Filter != fingerprint || !core.Digest(pos.Key) || !core.AgentID(pos.Agent) || pos.At < 0 {
			return out, core.Code("INVALID_CURSOR")
		}
		clause += " AND (at_ms<? OR (at_ms=? AND (agent_id,event_key)>(?,?)))"
		args = append(args, pos.At, pos.At, pos.Agent, pos.Key)
	}
	if d == nil {
		return out, nil
	}
	offsetMs := int64(f.TZOffset) * 60_000
	startMs := lo*core.Day - offsetMs
	endMs := hi*core.Day - offsetMs
	q := `SELECT agent_id,event_key,at_ms,project_key,model,input,cache_read,cache_write,output,input_total,total,latency_ms FROM usage_events WHERE at_ms>=? AND at_ms<?` + clause + " ORDER BY at_ms DESC,agent_id,event_key LIMIT ?"
	args = append(append([]any{startMs, endMs}, args...), f.Limit+1)
	rows, e := d.read.QueryContext(ctx, q, args...)
	if e != nil {
		return out, classify(e)
	}
	defer rows.Close()
	var last position
	for rows.Next() {
		if len(out.Rows) == f.Limit {
			b, _ := json.Marshal(last)
			out.Next = base64.RawURLEncoding.EncodeToString(b)
			break
		}
		var r Row
		var key string
		if e = rows.Scan(&r.Agent, &key, &r.At, &r.Project, &r.Model, &r.Input, &r.Read, &r.Write, &r.Output, &r.InputTotal, &r.Total, &r.Latency); e != nil {
			return out, classify(e)
		}
		out.Rows = append(out.Rows, r)
		last = position{1, fingerprint, r.Agent, key, r.At}
	}
	return out, classify(rows.Err())
}

type Scan struct {
	ID         string `json:"agent_id"`
	Root       string `json:"root_id"`
	Result     string `json:"result"`
	Issue      string `json:"issue"`
	Success    *int64 `json:"last_success_ms"`
	Started    int64  `json:"started_ms"`
	Finished   *int64 `json:"finished_ms"`
	Inserted   int64  `json:"inserted"`
	Duplicates int64  `json:"duplicates"`
	Skipped    int64  `json:"skipped"`
}
type State struct {
	Scans      []Scan   `json:"scans"`
	Tombstones int64    `json:"tombstones"`
	Cleanup    *Cleanup `json:"cleanup"`
}

// Scans 仅查询各目录最近一次扫描状态，避免概览路径触发 event_ids 全表扫描。
func (d *DB) Scans(ctx context.Context) ([]Scan, error) {
	out := []Scan{}
	if d == nil {
		return out, nil
	}
	rows, e := d.read.QueryContext(ctx, `SELECT agent_id,root_id,result,coalesce(issue_code,''),last_success_ms,started_ms,finished_ms,inserted_count,duplicate_count,skipped_count FROM scan_status ORDER BY agent_id,root_id`)
	if e != nil {
		return out, classify(e)
	}
	defer rows.Close()
	for rows.Next() {
		var r Scan
		if e = rows.Scan(&r.ID, &r.Root, &r.Result, &r.Issue, &r.Success, &r.Started, &r.Finished, &r.Inserted, &r.Duplicates, &r.Skipped); e != nil {
			return out, classify(e)
		}
		if !core.AgentID(r.ID) || strings.ContainsAny(r.Issue, "\r\n") {
			return out, core.Storage
		}
		out = append(out, r)
	}
	return out, classify(rows.Err())
}

func (d *DB) State(ctx context.Context) (State, error) {
	st := State{Scans: []Scan{}}
	if d == nil {
		return st, nil
	}
	t, e := d.read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return st, classify(e)
	}
	defer t.Rollback()
	rows, e := t.QueryContext(ctx, `SELECT agent_id,root_id,result,coalesce(issue_code,''),last_success_ms,started_ms,finished_ms,inserted_count,duplicate_count,skipped_count FROM scan_status ORDER BY agent_id,root_id`)
	if e != nil {
		return st, classify(e)
	}
	defer rows.Close()
	for rows.Next() {
		var r Scan
		if e = rows.Scan(&r.ID, &r.Root, &r.Result, &r.Issue, &r.Success, &r.Started, &r.Finished, &r.Inserted, &r.Duplicates, &r.Skipped); e != nil {
			return st, classify(e)
		}
		if !core.AgentID(r.ID) || strings.ContainsAny(r.Issue, "\r\n") {
			return st, core.Storage
		}
		st.Scans = append(st.Scans, r)
	}
	if e = rows.Err(); e != nil {
		return st, classify(e)
	}
	var c Cleanup
	hasCleanup := false
	e = t.QueryRowContext(ctx, "SELECT at_ms,archived,expired FROM cleanup").Scan(&c.At, &c.Archived, &c.Expired)
	if e == nil {
		hasCleanup = true
		st.Cleanup = &c
	} else if e != sql.ErrNoRows {
		return st, classify(e)
	}
	d.mu.Lock()
	cached := d.tombstoneReady && d.tombstoneHasCl == hasCleanup && (!hasCleanup || d.tombstoneCl == c)
	tombstones := d.tombstones
	d.mu.Unlock()
	if cached {
		st.Tombstones = tombstones
	} else {
		// 归档事务按事件同时增加日桶与永久墓碑，避免冷启动扫描全部身份与事实指纹。
		if e = t.QueryRowContext(ctx, "SELECT coalesce(sum(event_count),0) FROM daily_usage").Scan(&st.Tombstones); e != nil {
			return st, classify(e)
		}
		d.mu.Lock()
		d.tombstoneReady = true
		d.tombstoneHasCl = hasCleanup
		d.tombstoneCl = c
		d.tombstones = st.Tombstones
		d.mu.Unlock()
	}
	return st, classify(t.Commit())
}
