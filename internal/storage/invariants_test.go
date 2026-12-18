package storage

import (
	"github.com/realli07kkk/tokquill/internal/core"
	"strconv"
	"testing"
)

func TestLateAndRollback(t *testing.T) {
	d := database(t)
	s := session(t, d, false)
	v := core.Event{Key: core.Key("one"), Output: core.Ptr(int64(1))}
	if _, e := s.Commit(batch(0, v)); e != nil {
		t.Fatal(e)
	}
	if _, e := d.write.Exec("CREATE TRIGGER stop BEFORE DELETE ON usage_events BEGIN SELECT RAISE(ABORT,'abort'); END"); e != nil {
		t.Fatal(e)
	}
	if _, e := d.Archive(t.Context(), 30*core.Day); e == nil {
		t.Fatal("failure not propagated")
	}
	for _, table := range []string{"daily_usage", "daily_usage_groups", "purged_usage_events"} {
		if query(t, d, "SELECT count(*) FROM "+table) != 0 {
			t.Fatal(table)
		}
	}
	if _, e := d.write.Exec("DROP TRIGGER stop"); e != nil {
		t.Fatal(e)
	}
	if _, e := d.Archive(t.Context(), 30*core.Day); e != nil {
		t.Fatal(e)
	}
	v.Key = core.Key("late")
	if _, e := s.Commit(batch(1, v)); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		o, e := d.Overview(t.Context(), Filter{From: Date(0), To: Date(1), Group: "project"})
		if e != nil || o.N != 2 || o.Groups[0].Key != nil || *o.Metrics["output"].Sum != 2 {
			t.Fatal(o, e)
		}
		if _, e := d.Archive(t.Context(), 30*core.Day); e != nil {
			t.Fatal(e)
		}
	}
}
func TestOverflow(t *testing.T) {
	d := database(t)
	s := session(t, d, false)
	for n := range 5 {
		var events []core.Event
		for i := range 205 {
			events = append(events, core.Event{Key: core.Key(strconv.Itoa(n*205 + i)), Output: core.Ptr(core.Max)})
		}
		if _, e := s.Commit(batch(int64(n), events...)); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := d.Overview(t.Context(), Filter{From: Date(0), To: Date(1)}); e != core.Overflow {
		t.Fatal(e)
	}
	if _, e := d.Dashboard(t.Context(), Filter{From: Date(0), To: Date(1), Group: "history"}); e != core.Overflow {
		t.Fatal("dashboard overflow", e)
	}
	if _, e := d.Archive(t.Context(), 30*core.Day); e != core.Overflow {
		t.Fatal(e)
	}
	if query(t, d, "SELECT count(*) FROM usage_events") != 1025 {
		t.Fatal("overflow removed facts")
	}
}
func TestLateBindingAndUpgrade(t *testing.T) {
	d := database(t)
	s := session(t, d, false)
	link := core.Key("l")
	v := core.Event{Key: core.Key("one"), Link: &link, Output: core.Ptr(int64(0))}
	if _, e := s.Commit(batch(0, v)); e != nil {
		t.Fatal(e)
	}
	for i := range 2 {
		b := batch(int64(i + 1))
		b.Bindings = []core.Binding{{Link: link, MS: 0}}
		if _, e := s.Commit(b); e != nil {
			t.Fatal(e)
		}
	}
	if query(t, d, "SELECT count(*) FROM usage_events WHERE latency_ms=0") != 1 {
		t.Fatal("missing zero")
	}
	v.Key = core.Key("two")
	if _, e := s.Commit(batch(3, v)); e != core.BindingConflict {
		t.Fatal(e)
	}
	next := desc
	next.Identity++
	if _, e := d.Start(t.Context(), next, s.root, true, nil); e != core.Incompatible {
		t.Fatal(e)
	}
	next = desc
	next.State++
	if _, e := d.Start(t.Context(), next, s.root, false, nil); e != core.Code("INCOMPATIBLE_STATE") {
		t.Fatal(e)
	}
	if _, e := d.Start(t.Context(), next, s.root, true, nil); e != nil {
		t.Fatal(e)
	}
	if query(t, d, "SELECT count(*) FROM usage_events") != 1 {
		t.Fatal("upgrade lost history")
	}
}

func TestUpgradeRejectsUnrelatedVersions(t *testing.T) {
	d := database(t)
	s := session(t, d, false)
	if _, err := s.Commit(batch(0)); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish("partial", "PARTIAL_USAGE"); err != nil {
		t.Fatal(err)
	}
	next := desc
	next.State, next.CompatibleState = 3, 2
	if _, err := d.Start(t.Context(), next, s.root, false, nil); err != core.Code("INCOMPATIBLE_STATE") {
		t.Fatal(err)
	}
	next.State, next.CompatibleState = 2, 1
	if _, err := d.write.Exec("UPDATE source_checkpoints SET state_version=3"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Start(t.Context(), next, s.root, false, nil); err != core.Code("INCOMPATIBLE_STATE") {
		t.Fatal(err)
	}
	if query(t, d, "SELECT count(*) FROM source_checkpoints WHERE state_version=3") != 1 {
		t.Fatal("unexpected cursor reset")
	}
}
