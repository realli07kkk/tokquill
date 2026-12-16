package external

import (
	"bytes"
	"encoding/json"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/storage"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

type disconnect struct {
	agent.Sink
	after bool
}

func (d disconnect) Commit(b core.Batch) (core.Checkpoint, error) {
	if len(b.Events) == 0 {
		return d.Sink.Commit(b)
	}
	if d.after {
		if _, e := d.Sink.Commit(b); e != nil {
			return core.Checkpoint{}, e
		}
	}
	return core.Checkpoint{}, core.Code("CONNECTION_LOST")
}
func TestDatabaseRecoveryAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	name := "toy"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	cmd := exec.Command("go", "build", "-o", path, ".")
	cmd.Dir = "../../examples/toy"
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(string(b))
	}
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile("../../testdata/manifest.example.json")
	if e != nil {
		t.Fatal(e)
	}
	var m map[string]any
	json.Unmarshal(raw, &m)
	m["entry"] = name
	m["entry_sha256"] = core.Hash(b)
	m["platform"] = runtime.GOOS + "-" + runtime.GOARCH
	raw, _ = json.Marshal(m)
	os.WriteFile(filepath.Join(dir, "plugin.json"), raw, 0600)
	p, e := Inspect(dir)
	if e != nil {
		t.Fatal(e)
	}
	p, e = Install(platformPath(t), dir, p.Fingerprint)
	if e != nil {
		t.Fatal(e)
	}
	r := core.Root{ID: "root", Path: t.TempDir()}
	if e = os.CopyFS(r.Path, os.DirFS("../../testdata/input")); e != nil {
		t.Fatal(e)
	}
	ctx := t.Context()
	work := t.TempDir()
	for i := range 5 {
		if i == 3 || i == 4 {
			f, e := os.OpenFile(filepath.Join(r.Path, "counts.toy"), os.O_APPEND|os.O_WRONLY, 0600)
			if e != nil {
				t.Fatal(e)
			}
			if i == 3 {
				f.WriteString(`{"id":"b","at":1735689600001,"out":3}`)
			} else {
				f.WriteString("\n")
			}
			f.Close()
		}
		db, e := storage.Open(ctx, work, true)
		if e != nil {
			t.Fatal(e)
		}
		s, e := db.Start(ctx, p.Descriptor(), r.ID, false, nil)
		if e != nil {
			t.Fatal(e)
		}
		var sink agent.Sink = s
		if i < 2 {
			sink = disconnect{s, i == 1}
		}
		e = p.Scan(ctx, r, sink)
		if (i < 2 && e != core.Code("CONNECTION_LOST")) || (i >= 2 && e != nil) {
			t.Fatal(i, e)
		}
		if i == 2 && (s.Inserted+s.Duplicates+s.Bindings) != 0 {
			t.Fatal("lost ack replayed committed batch")
		}
		page, e := db.Recent(ctx, storage.Filter{From: "2025-01-01", To: "2025-01-02", Limit: 10}, 1735776000000)
		if e != nil || len(page.Rows) != []int{0, 1, 1, 1, 2}[i] {
			t.Fatal(i, e, page)
		}
		if i > 0 {
			a := page.Rows[len(page.Rows)-1]
			if a.Latency == nil || *a.Latency != 87 {
				t.Fatal("missing latency")
			}
		}
		for _, suffix := range []string{"", "-wal", "-shm"} {
			raw, e := os.ReadFile(filepath.Join(work, "usage.db"+suffix))
			if e != nil && !os.IsNotExist(e) {
				t.Fatal(e)
			}
			if bytes.Contains(raw, []byte("SYNTHETIC_DO_NOT_PERSIST")) {
				t.Fatal("sentinel")
			}
		}
		db.Close()
	}
}
func platformPath(t *testing.T) string {
	t.Helper()
	p, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	return p
}
