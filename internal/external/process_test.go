package external

import (
	"encoding/json"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/platform"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestFaults(t *testing.T) {
	dir := t.TempDir()
	name := "fault"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if b, e := exec.Command("go", "build", "-o", path, "./testdata/fault.go").CombinedOutput(); e != nil {
		t.Fatal(string(b))
	}
	b, _ := os.ReadFile(path)
	m := map[string]any{"manifest_version": 1, "protocol": 1, "agent_id": "custom.example.fault", "version": "1.0.0", "identity_version": 1, "state_version": 1, "display_name": "test", "platform": runtime.GOOS + "-" + runtime.GOARCH, "entry": name, "entry_sha256": core.Hash(b)}
	raw, _ := json.Marshal(m)
	os.WriteFile(filepath.Join(dir, "plugin.json"), raw, 0600)
	p, e := Inspect(dir)
	if e != nil {
		t.Fatal(e)
	}
	host := platform.Canonical(t.TempDir())
	if _, e = Install(host, dir, core.Key("wrong")); e != core.Untrusted {
		t.Fatal(e)
	}
	p, e = Install(host, dir, p.Fingerprint)
	if e != nil {
		t.Fatal(e)
	}
	for _, mode := range []string{"success", "extra", "missing", "oversize", "timeout", "exit", "stderr"} {
		wait := 5 * time.Second
		if mode == "timeout" {
			wait = 10 * time.Millisecond
		}
		e = p.run(t.Context(), core.Root{Path: mode}, nil, wait, wait)
		if (mode == "success") != (e == nil) {
			t.Fatal(mode, e)
		}
	}
	os.WriteFile(p.path, []byte("tamper"), 0700)
	if e = p.Scan(t.Context(), core.Root{}, nil); e != core.Untrusted {
		t.Fatal("tampered")
	}
}
