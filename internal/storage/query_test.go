package storage

import (
	"github.com/realli07kkk/tokquill/internal/core"
	"testing"
)

func TestRead(t *testing.T) {
	d := database(t)
	s := session(t, d, false)
	v := core.Event{Key: core.Key("1"), At: core.Day, Output: core.Ptr(int64(7)), Read: core.Ptr(int64(0)), Model: core.Ptr("test")}
	w := v
	w.Key = core.Key("2")
	w.InputTotal = core.Ptr(int64(3))
	x := v
	x.Key = core.Key("3")
	x.At = 0
	x.Model = nil
	if _, e := s.Commit(batch(0, v, w, x)); e != nil {
		t.Fatal(e)
	}
	if e := s.Finish("success", ""); e != nil {
		t.Fatal(e)
	}
	f := Filter{From: Date(0), To: Date(3), Limit: 1}
	for i := range 2 {
		for _, g := range []string{"", "day", "agent", "project", "model"} {
			f.Group = g
			o, e := d.Overview(t.Context(), f)
			if e != nil || o.N != 3 || *o.Metrics["output"].Sum != 21 || o.Metrics["total"].Quality != "Partial" || o.Metrics["input"].Sum != nil {
				t.Fatal(e, o)
			}
			if g == "model" && len(o.Groups) != 2 {
				t.Fatal(o)
			}
		}
		if i == 0 {
			if _, e := d.Archive(t.Context(), 30*core.Day); e != nil {
				t.Fatal(e)
			}
		}
	}
	st, e := d.State(t.Context())
	if e != nil || st.Tombstones != 1 || st.Scans[0].Inserted != 3 {
		t.Fatal(e, st)
	}
	p, e := d.Recent(t.Context(), f, 30*core.Day)
	if e != nil || !p.Truncated || p.Next == "" {
		t.Fatal(p, e)
	}
	f.Cursor = p.Next
	next, e := d.Recent(t.Context(), f, 30*core.Day)
	if e != nil || next.Next != "" || len(next.Rows) != 1 || (p.Rows[0].Total == nil) == (next.Rows[0].Total == nil) {
		t.Fatal(next, e)
	}
	f.Model = "~"
	if _, e = d.Recent(t.Context(), f, 30*core.Day); e == nil {
		t.Fatal("cursor reused")
	}
	if o, e := d.Overview(t.Context(), f); e != nil || o.N != 1 {
		t.Fatal(o, e)
	}
}
