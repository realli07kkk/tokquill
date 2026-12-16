package storage

import (
	"errors"
	"github.com/realli07kkk/tokquill/internal/core"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

var desc = core.Descriptor{ID: "builtin.test", Identity: 1, State: 1, Version: "1"}
var source = core.Source{Key: core.Key("s"), Generation: core.Key("g"), Role: "usage"}

func database(t *testing.T) *DB {
	path := filepath.Join(t.TempDir(), "测试 # +")
	if e := os.Mkdir(path, 0700); e != nil {
		t.Fatal(e)
	}
	d, e := Open(t.Context(), path, true)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(d.Close)
	p, e := Open(t.Context(), path, false)
	if e != nil {
		t.Fatal(e)
	}
	p.Close()
	return d
}
func session(t *testing.T, d *DB, replay bool) *Session {
	s, e := d.Start(t.Context(), desc, "root", replay, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Open(source); e != nil {
		t.Fatal(e)
	}
	return s
}
func batch(n int64, ev ...core.Event) core.Batch {
	return core.Batch{Checkpoint: core.Checkpoint{Rev: n, Cursor: &core.Cursor{Position: strconv.FormatInt(n+1, 10), State: []string{}}}, Events: ev}
}
func query(t *testing.T, d *DB, q string) int64 {
	var n int64
	if e := d.read.QueryRow(q).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}
func TestRecover(t *testing.T) {
	d := database(t)
	s := session(t, d, false)
	stale := session(t, d, false)
	link := core.Key("link")
	v := core.Event{Key: core.Key("a"), Link: &link, Output: core.Ptr(int64(7)), Read: core.Ptr(int64(0))}
	b := batch(0)
	b.Bindings = []core.Binding{{Link: link, MS: 87}}
	if _, e := s.Commit(b); e != nil {
		t.Fatal(e)
	}
	if _, e := stale.Commit(b); e != core.Stale {
		t.Fatal(e)
	}
	if _, e := d.write.Exec("CREATE TRIGGER fail BEFORE UPDATE ON source_checkpoints BEGIN SELECT RAISE(ABORT,'fail'); END"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Commit(batch(1, v)); e == nil || query(t, d, "SELECT count(*) FROM event_ids") != 0 || query(t, d, "SELECT count(*) FROM latency_bindings") != 1 {
		t.Fatal("rollback")
	}
	d.write.Exec("DROP TRIGGER fail")
	if _, e := s.Commit(batch(1, v)); e != nil {
		t.Fatal(e)
	}
	s = session(t, d, false)
	if s.cp.Rev != 2 || query(t, d, "SELECT latency_ms FROM usage_events WHERE input IS NULL AND cache_read=0") != 87 {
		t.Fatal("lost ack")
	}
	b.Rev = 2
	b.Cursor.Position = "3"
	b.Bindings[0].MS = 88
	if _, e := s.Commit(b); e != core.BindingConflict {
		t.Fatal(e)
	}
	if c, e := d.Archive(t.Context(), 29*core.Day); e != nil || c.Archived != 0 {
		t.Fatal(c, e)
	}
	if c, e := d.Archive(t.Context(), 30*core.Day); e != nil || c.Archived != 1 {
		t.Fatal(c, e)
	}
	s = session(t, d, true)
	if _, e := s.Commit(batch(0, v)); e != nil || s.Duplicates != 1 || query(t, d, "SELECT count(*) FROM usage_events") != 0 || query(t, d, "SELECT output_sum FROM daily_usage") != 7 {
		t.Fatal(e)
	}
	v.Output = core.Ptr(int64(8))
	if _, e := s.Commit(batch(1, v)); e != core.Conflict {
		t.Fatal(e)
	}
}
func TestForeign(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "usage.db")
	if _, e := Open(t.Context(), dir, false); !errors.Is(e, os.ErrNotExist) {
		t.Fatal(e)
	}
	db, _ := pool(p, false)
	db.Exec("CREATE TABLE other(x)")
	db.Close()
	before, _ := os.ReadFile(p)
	if _, e := Open(t.Context(), dir, true); e != core.Incompatible {
		t.Fatal(e)
	}
	after, _ := os.ReadFile(p)
	if string(before) != string(after) {
		t.Fatal("changed")
	}
}
