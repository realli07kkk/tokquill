package storage

import (
	"context"
	"reflect"
	"strconv"
	"testing"

	"github.com/realli07kkk/tokquill/internal/core"
)

func TestDashboardMatchesSeparateQueries(t *testing.T) {
	d := database(t)
	s := session(t, d, false)
	p := core.Key("project")
	var events []core.Event
	for i, ms := range []int64{0, 3600000, core.Day - 1, core.Day, core.Day + 3600000, 2*core.Day - 1, 2 * core.Day, 3 * core.Day} {
		v := core.Event{Key: core.Key(strconv.Itoa(i)), At: ms, Output: core.Ptr(int64(i))}
		if i%2 == 0 {
			v.Model = core.Ptr("gpt-test")
			v.Read = core.Ptr(int64(7))
			v.InputTotal = core.Ptr(int64(12))
		}
		if i%3 != 0 {
			v.Project = &p
		}
		events = append(events, v)
	}
	if _, err := s.Commit(batch(0, events...)); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish("success", ""); err != nil {
		t.Fatal(err)
	}
	for _, archive := range []bool{false, true} {
		if archive {
			if _, e := d.Archive(t.Context(), 30*core.Day); e != nil {
				t.Fatal(e)
			}
		}
		for _, f := range []Filter{
			{Group: "history"}, {Group: "history", Model: "~"}, {Group: "history", Model: "gpt-test", Project: p},
			{Group: "project", Agent: desc.ID, Model: "gpt-test"}, {Group: "agent", Project: "~"}, {Group: "model", Agent: "builtin.none"},
			{Group: "model", Model: "absent"}, {Group: "model"}, {Group: "agent"},
		} {
			for _, offset := range []int{-480, 0, 330, 840} {
				f.TZOffset = offset
				for _, bounds := range [][2]int64{{0, 4}, {0, 1}, {1, 2}, {2, 4}} {
					f.From, f.To = Date(bounds[0]), Date(bounds[1])
					got, e := d.Dashboard(t.Context(), f)
					if e != nil {
						t.Fatal(e)
					}
					axis := "day"
					if f.Group != "history" && bounds[1]-bounds[0] == 1 {
						axis = "hour"
					}
					wanted := []string{axis, "model"}
					if f.Group == "history" || f.Group == "project" {
						wanted = append(wanted, "project")
					}
					if f.Group == "agent" {
						wanted = append(wanted, "agent")
					}
					if f.Model != "" {
						wanted = append(wanted, "catalog")
					}
					if len(got) != len(wanted) {
						t.Fatal("wrong dimensions")
					}
					for _, key := range wanted {
						same := f
						same.Group = key
						if key == "catalog" {
							same.Group = "model"
							same.Model = ""
						}
						want, e := d.Overview(t.Context(), same)
						if e != nil {
							t.Fatal(e)
						}
						actual := got[key]
						want.At = actual.At
						if !reflect.DeepEqual(actual, want) {
							t.Fatalf("archive=%v key=%s f=%+v got=%+v want=%+v", archive, key, f, actual, want)
						}
					}
				}
			}
		}
	}
	if _, err := d.Dashboard(t.Context(), Filter{From: Date(0), To: Date(1), Group: "hour"}); err != core.Invalid {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.Dashboard(ctx, Filter{From: Date(0), To: Date(1), Group: "history"}); err != core.Code("CANCELLED") {
		t.Fatal(err)
	}
}

func TestDashboardWALAndTombstones(t *testing.T) {
	dir := t.TempDir()
	d, err := Open(t.Context(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var threshold int
	if err := d.write.QueryRow("PRAGMA wal_autocheckpoint").Scan(&threshold); err != nil || threshold != 4096 {
		t.Fatal(threshold, err)
	}
	for i := range 3 {
		s := session(t, d, i > 0)
		if _, e := s.Commit(batch(0, core.Event{Key: core.Key(strconv.Itoa(i)), At: 0, Output: core.Ptr(int64(0))})); e != nil {
			t.Fatal(e)
		}
		if _, e := d.Archive(t.Context(), 30*core.Day+int64(i)); e != nil {
			t.Fatal(e)
		}
		reader, err := Open(t.Context(), dir, false)
		if err != nil {
			t.Fatal(err)
		}
		st, err := reader.State(t.Context())
		reader.Close()
		if err != nil || st.Tombstones != int64(i+1) || st.Tombstones != query(t, d, "SELECT count(*) FROM purged_usage_events") {
			t.Fatal(st, err)
		}
	}
}

func TestDetailRangeRemainsInSnapshot(t *testing.T) {
	ctx := t.Context()
	d := database(t)
	s := session(t, d, false)
	add := func(n, at int64) {
		t.Helper()
		if _, err := s.Commit(batch(n, core.Event{Key: core.Key(strconv.FormatInt(n, 10)), At: at, Output: core.Ptr(int64(12))})); err != nil {
			t.Fatal(err)
		}
	}
	add(0, 0)
	tx, err := d.read.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	f := Filter{From: Date(0), To: Date(1), Group: "history"}
	where, params, err := detailRange(ctx, tx, f, 0, 1)
	if err != nil || len(params) != 0 {
		t.Fatal("wide query did not skip index lookup", err)
	}
	add(1, core.Day)
	d.Checkpoint(ctx)
	var n int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM usage_events"+where, params...).Scan(&n); err != nil || n != 1 {
		t.Fatal("reader saw later commit", n, err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	d.Checkpoint(ctx)
	for _, end := range []int64{1, 2} {
		f.To = Date(end)
		got, err := d.Dashboard(ctx, f)
		if err != nil || got["day"].N != end {
			t.Fatal("incorrect result after checkpoint", end, err)
		}
	}
}
