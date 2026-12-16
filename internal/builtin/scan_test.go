package builtin

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/storage"
)

// 每种内置来源走同一条真实宿主路径，包含游标恢复、事实冲突检查和时延绑定。
type fixture struct {
	t       *testing.T
	root    core.Root
	work    string
	db      *storage.DB
	adapter agent.Adapter
}

func newFixture(t *testing.T, id string) *fixture {
	t.Helper()
	root := core.Root{ID: "root", Path: t.TempDir()}
	work := t.TempDir()
	db, err := storage.Open(t.Context(), work, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a := Registry().Get("builtin." + id).Adapter
	if a == nil {
		t.Fatal("missing builtin", id)
	}
	return &fixture{t, root, work, db, a}
}

func (f *fixture) write(path string, data []byte) {
	f.t.Helper()
	name := filepath.Join(f.root.Path, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) scan(replay bool, want error) storage.Counts {
	f.t.Helper()
	ctx := f.t.Context()
	s, err := f.db.Start(ctx, f.adapter.Descriptor(), f.root.ID, replay, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	if err = f.adapter.Scan(ctx, f.root, s); err != want || !s.Closed() {
		f.t.Fatalf("scan error %v, want %v, closed=%t", err, want, s.Closed())
	}
	result := "success"
	if err != nil || s.Issue != "" {
		result = "partial"
	}
	if err = s.Finish(result, s.Issue); err != nil {
		f.t.Fatal(err)
	}
	return s.Counts
}

func (f *fixture) rows() []storage.Row {
	f.t.Helper()
	page, err := f.db.Recent(f.t.Context(), storage.Filter{From: "2026-01-01", To: "2026-01-02", Limit: 500}, 1767225600000)
	if err != nil {
		f.t.Fatal(err)
	}
	return page.Rows
}

func (f *fixture) assertPrivate() {
	f.t.Helper()
	entries, err := os.ReadDir(f.work)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(f.work, entry.Name()))
		if err != nil || bytes.Contains(b, []byte("SYNTHETIC_PRIVATE")) || bytes.Contains(b, []byte(f.root.Path)) {
			f.t.Fatal("source metadata in workspace or unreadable file")
		}
	}
}
