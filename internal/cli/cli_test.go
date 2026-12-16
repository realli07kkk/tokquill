package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type toy struct{}

func (toy) Descriptor() core.Descriptor {
	return core.Descriptor{ID: "builtin.toy", Version: "1.0.0", State: 1, Identity: 1}
}
func (toy) Scan(ctx context.Context, r core.Root, s agent.Sink) error {
	for _, name := range []string{"times.toy", "counts.toy"} {
		role := "usage"
		if name == "times.toy" {
			role = "latency"
		}
		cp, e := s.Open(core.Source{Key: core.Key(name), Generation: core.Key("fixed"), Role: role})
		if e != nil {
			return e
		}
		b, e := os.ReadFile(filepath.Join(r.Path, name))
		if e != nil {
			return core.Denied
		}
		if cp.Rev == 0 {
			var v struct {
				ID          string
				At, MS, Out int64
			}
			if json.Unmarshal(b, &v) != nil {
				return core.Invalid
			}
			link := core.Key(v.ID)
			batch := core.Batch{Checkpoint: core.Checkpoint{Cursor: &core.Cursor{Position: "1", State: []string{}}}}
			if role == "usage" {
				batch.Events = []core.Event{{Key: core.Key("key", v.ID), Link: &link, At: v.At, Model: core.Ptr("toy-1"), Read: core.Ptr(int64(0)), Output: &v.Out}}
			} else {
				batch.Bindings = []core.Binding{{Link: link, MS: v.MS}}
			}
			if _, e = s.Commit(batch); e != nil {
				return e
			}
		}
		if e = s.End(); e != nil {
			return e
		}
	}
	return nil
}

// 只在测试二进制注册合成内置来源。实际使用同一 CLI 入口、权限和数据库。
func TestCLIHelper(t *testing.T) {
	if os.Getenv("TQ_CHILD") != "1" {
		return
	}
	now := func() time.Time { return time.UnixMilli(1735776000000) }
	var registry agent.Registry
	if err := registry.Add(agent.Registration{Adapter: toy{}, Name: "Test", Dirs: agent.Directories{Darwin: ".test/logs", Windows: ".test/logs"}}); err != nil {
		t.Fatal(err)
	}
	os.Exit(Run(context.Background(), os.Args[3:], os.Stdout, os.Stderr, registry, nil, now))
}
func TestTwoPaths(t *testing.T) {
	base := t.TempDir()
	dir := t.TempDir()
	bin := "toy"
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(dir, bin), ".")
	cmd.Dir = "../../examples/toy"
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	b, _ := os.ReadFile(filepath.Join(dir, bin))
	raw, _ := os.ReadFile("../../testdata/manifest.example.json")
	var m map[string]any
	json.Unmarshal(raw, &m)
	m["platform"] = runtime.GOOS + "-" + runtime.GOARCH
	m["entry"] = bin
	m["entry_sha256"] = core.Hash(b)
	raw, _ = json.Marshal(m)
	os.WriteFile(filepath.Join(dir, "plugin.json"), raw, 0600)
	root, _ := filepath.Abs("../../testdata/input")
	var golden []byte
	for _, id := range []string{"builtin.toy", "custom.example.toy"} {
		work := filepath.Join(base, id)
		run := func(exit int, args ...string) json.RawMessage {
			t.Helper()
			cmd := exec.Command(os.Args[0], append([]string{"-test.run=TestCLIHelper", "--", "--workspace", work, "--json"}, args...)...)
			cmd.Env = append(os.Environ(), "TQ_CHILD=1", "HOME="+base, "USERPROFILE="+base, "LOCALAPPDATA="+base, "XDG_CONFIG_HOME="+base)
			var out, errout bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &errout
			cmd.Run()
			var res struct {
				Data json.RawMessage
				OK   bool
			}
			if cmd.ProcessState.ExitCode() != exit || errout.Len() != 0 || bytes.Count(out.Bytes(), []byte{10}) != 1 || json.Unmarshal(out.Bytes(), &res) != nil || res.OK != (exit == 0) || strings.Contains(out.String(), "SYNTHETIC_DO_NOT_PERSIST") {
				t.Fatalf("%s exit %d %s", args[0], cmd.ProcessState.ExitCode(), out.String())
			}
			return res.Data
		}
		run(0, "status")
		if _, e := os.Stat(work); !os.IsNotExist(e) {
			t.Fatal("read created workspace")
		}
		if id == "custom.example.toy" {
			run(3, "agents", "enable", id, "--root", root)
			var p struct{ Fingerprint string }
			json.Unmarshal(run(0, "plugins", "inspect", dir), &p)
			run(0, "plugins", "trust", dir, "--fingerprint", p.Fingerprint)
		}
		sub := ".test"
		if id == "custom.example.toy" {
			sub = ".toy"
		}
		defaultRoot := filepath.Join(base, sub, "logs")
		if err := os.CopyFS(defaultRoot, os.DirFS(root)); err != nil {
			t.Fatal(err)
		}
		run(0, "agents", "enable", id, "--default")
		run(0, "rescan", "--agent", id)
		if !bytes.Contains(run(0, "recent", "events"), []byte(`"latency_ms":87`)) {
			t.Fatal("default directory did not collect events")
		}
		run(0, "agents", "enable", id, "--root", root)
		run(2, "rescan", "--replay")
		run(0, "rescan")
		run(0, "rescan")
		run(0, "rescan", "--agent", id, "--replay")
		data := run(0, "recent", "events")
		data = bytes.ReplaceAll(data, []byte(id), []byte("id"))
		if !bytes.Contains(data, []byte(`"latency_ms":87`)) || !bytes.Contains(data, []byte(`"input":null`)) || !bytes.Contains(data, []byte(`"cache_read":0`)) {
			t.Fatal(string(data))
		}
		if golden == nil {
			golden = data
		} else if !bytes.Equal(golden, data) {
			t.Fatal("different projections")
		}
		if id == "custom.example.toy" {
			run(0, "plugins", "revoke", id)
			run(3, "rescan")
		}
		data = run(0, "overview", "--from", "2025-01-01", "--to", "2025-01-02")
		if !bytes.Contains(data, []byte(`"event_count":1`)) || !bytes.Contains(data, []byte(`"output":{"sum":7`)) {
			t.Fatal(string(data))
		}
	}
}

func TestDefaultFlag(t *testing.T) {
	args := []string{"agents", "enable", "builtin.codex"}
	if r, err := Parse(append(args, "--default")); err != nil || r.Op != "enable-default" || len(r.Paths) != 0 {
		t.Fatal("explicit default", err)
	}
	for _, invalid := range [][]string{nil, {"--default", "--root", "other"}, {"--root", "other", "--default"}, {"--default=false"}} {
		if _, err := Parse(append(args, invalid...)); err != core.Invalid {
			t.Fatal("ambiguous or missing root")
		}
	}
}
