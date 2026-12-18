package ingest

import (
	"bufio"
	"context"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/storage"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiscardLine(t *testing.T) {
	for _, n := range []int{1, 2, 3} {
		text := "first😀\n"
		cut := len("first") + n
		rd := bufio.NewReader(strings.NewReader(text[cut:] + "next\n"))
		size, err := discardLine(t.Context(), rd, nil, []byte(text[:cut]), bufio.ErrBufferFull)
		if err != nil || size != int64(len(text)) {
			t.Fatal(n, size, err)
		}
		if next, err := rd.ReadString('\n'); err != nil || next != "next\n" {
			t.Fatal("consumed extra line")
		}
	}
	rd := bufio.NewReader(strings.NewReader("\xff\n"))
	if _, err := discardLine(t.Context(), rd, nil, []byte("valid"), bufio.ErrBufferFull); err != core.Code("BAD_FORMAT") {
		t.Fatal("invalid encoding", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := discardLine(ctx, rd, nil, []byte("valid"), bufio.ErrBufferFull); err != context.Canceled {
		t.Fatal("cancel during discard", err)
	}
}

type record struct{}

func (record) Restore([]string, func(int64) ([]byte, error)) error { return nil }
func (record) State() []string                                     { return nil }
func (record) Line(b []byte, _ int64) (*Sample, string, error) {
	if !strings.HasPrefix(string(b), "id") {
		return nil, "", core.Code("BAD_FORMAT")
	}
	return &Sample{Event: core.Event{Key: core.Key(string(b)), Output: core.Ptr(int64(1))}}, "", nil
}
func TestAppend(t *testing.T) {
	root := core.Root{ID: "root", Path: t.TempDir()}
	d, e := storage.Open(t.Context(), t.TempDir(), true)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	a := JSONL{Info: core.Descriptor{ID: "builtin.test", Identity: 1, State: 1}, New: func() Parser { return record{} }}
	scan := func(n int64) {
		t.Helper()
		s, e := d.Start(t.Context(), a.Info, root.ID, false, nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = a.Scan(t.Context(), root, s); e != nil || s.Inserted != n {
			t.Fatal(n, s.Counts, e)
		}
	}
	p := filepath.Join(root.Path, "测试.jsonl")
	b := "\ufeffid1\r\nid" + strings.Repeat("x", 200000) + "\nid3"
	write := func(text string) {
		if e := os.WriteFile(p, []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write(b)
	scan(2)
	scan(0)
	write(b + "\n")
	scan(1)
	write("id4\n")
	scan(1)
	write("id5\n")
	scan(1)
	if e = os.Rename(p, p+".jsonl"); e != nil {
		t.Fatal(e)
	}
	write("id5\nid6\n")
	scan(1)
	if e = os.Symlink(p, p+"link.jsonl"); e == nil {
		scan(0)
	}
}

func TestStopBeforeUnsupported(t *testing.T) {
	root := core.Root{ID: "root", Path: t.TempDir()}
	d, e := storage.Open(t.Context(), t.TempDir(), true)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	a := JSONL{Info: core.Descriptor{ID: "builtin.test", Identity: 1, State: 1}, New: func() Parser { return record{} }}
	if e = os.WriteFile(filepath.Join(root.Path, "events.jsonl"), []byte("id1\nunknown\nid2\n"), 0600); e != nil {
		t.Fatal(e)
	}
	for i := range 2 {
		s, e := d.Start(t.Context(), a.Info, root.ID, false, nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = a.Scan(t.Context(), root, s); e != core.Code("BAD_FORMAT") || s.Inserted != int64(1-i) || s.Duplicates != 0 {
			t.Fatal("invalid cursor at format boundary", i, s.Counts, e)
		}
	}
}

func TestStatCacheScanLifecycle(t *testing.T) {
	cache := NewStatCache()
	a := core.Source{Key: core.Key("a"), Generation: core.Key("1"), Role: "usage"}
	b := core.Source{Key: core.Key("b"), Generation: core.Key("1"), Role: "usage"}
	now := time.Now()
	stamp := FileStamp{Size: 1, ModTimeNs: now.Add(-time.Minute).UnixNano()}
	cache.Record(a, stamp)
	cache.Record(b, stamp)
	if cache.FinishScan(true, 2) {
		t.Fatal("first pass cannot skip pruning")
	}
	if !cache.Match(a, stamp, now) || !cache.Match(b, stamp, now) || !cache.FinishScan(true, 2) {
		t.Fatal("missed unchanged files")
	}
	if !cache.Match(b, stamp, now) || cache.FinishScan(true, 1) || cache.Match(a, stamp, now) {
		t.Fatal("deleted file survived")
	}
	if !cache.Match(b, stamp, now) || cache.FinishScan(true, 2) || !cache.Match(b, stamp, now) || cache.FinishScan(true, 1) {
		t.Fatal("uncached source must prevent skipping cleanup")
	}
	if cache.FinishScan(false, 0) || cache.Match(b, stamp, now) {
		t.Fatal("failed scan left stale cache")
	}
	cache.Record(a, stamp)
	cache.Delete(a)
	if cache.FinishScan(true, 0) || cache.FinishScan(true, 0) {
		t.Fatal("incomplete source set skipped cleanup")
	}
}
