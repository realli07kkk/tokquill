package ingest

import (
	"context"
	"strconv"
	"testing"

	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/storage"
)

func TestSnapshotResumeAndCorrection(t *testing.T) {
	ctx := t.Context()
	d, err := storage.Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	desc := core.Descriptor{ID: "builtin.snap", Identity: 1, State: 1, Version: "1"}
	src := core.Source{Key: core.Key("input"), Generation: core.Key("original"), Role: "usage"}
	reads := 0
	scan := func(version string, n int, stop bool, want error) storage.Counts {
		t.Helper()
		s, e := d.Start(ctx, desc, "root", false, nil)
		if e != nil {
			t.Fatal(e)
		}
		e = Snapshot(ctx, s, src, core.Key(version), func() bool { return !stop || s.Inserted == 0 }, func(emit Emit) error {
			reads++
			for i := range n {
				if err := emit(&Sample{Event: core.Event{Key: core.Key(strconv.Itoa(i)), Output: core.Ptr(int64(i))}}, ""); err != nil {
					return err
				}
			}
			return nil
		})
		if e != want || !s.Closed() {
			t.Fatalf("got %v want %v", e, want)
		}
		return s.Counts
	}
	if c := scan("first", 300, true, core.Code("SOURCE_CHANGED")); c.Inserted != 256 {
		t.Fatal(c)
	}
	if c := scan("first", 300, false, nil); c.Inserted != 44 || c.Duplicates != 0 {
		t.Fatal(c)
	}
	if c := scan("first", 300, false, nil); c.Inserted != 0 || c.Duplicates != 0 || reads != 2 {
		t.Fatal(c, reads)
	}
	if c := scan("second", 310, false, nil); c.Inserted != 10 || c.Duplicates != 0 {
		t.Fatal(c)
	}
	if c := scan("shrunk", 2, false, nil); c.Inserted != 0 || c.Duplicates != 2 {
		t.Fatal(c)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	s, err := d.Start(ctx, desc, "root", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = Snapshot(cancelled, s, src, core.Key("cancelled"), func() bool { return true }, func(emit Emit) error { return emit(nil, "") }); err != context.Canceled || !s.Closed() {
		t.Fatal(err)
	}
}
