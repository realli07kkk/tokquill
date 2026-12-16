package service

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/realli07kkk/tokquill/internal/builtin"
	"github.com/realli07kkk/tokquill/internal/config"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/platform"
)

func TestDefaultDirectory(t *testing.T) {
	home := filepath.Join(t.TempDir(), "SYNTHETIC_PRIVATE_HOME")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	ctx := t.Context()
	s := Service{Config: config.Store{Work: t.TempDir(), Host: t.TempDir()}, Registry: builtin.Registry(), Now: time.Now}
	const id = "builtin.claude-code"
	root := filepath.Join(home, ".claude", "projects")
	snapshot, err := s.Do(ctx, Request{Op: "settings"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := snapshot.(Settings)
	if cfg.DefaultDirs[id] != root || len(cfg.Config.Agents) != 0 {
		t.Fatal("bad initial directories")
	}
	for _, op := range []string{"status", "agents", "plugins"} {
		result, e := s.Do(ctx, Request{Op: op})
		data, _ := json.Marshal(result)
		if e != nil || bytes.Contains(data, []byte(filepath.Base(home))) || bytes.Contains(data, []byte(".claude/")) || bytes.Contains(data, []byte(`.claude\`)) || bytes.Contains(data, []byte("default_dirs")) {
			t.Fatal("path in status", op)
		}
	}
	if list, err := os.ReadDir(s.Config.Work); err != nil || len(list) != 0 {
		t.Fatal("settings wrote workspace")
	}
	start := Request{Op: "enable-default", ID: id, Digest: cfg.Config.Digest}
	if _, e := s.Do(ctx, start); e != core.Denied {
		t.Fatal("missing root", e)
	}
	if _, e := os.Stat(root); !os.IsNotExist(e) {
		t.Fatal("created source directory")
	}
	if c, e := s.Config.Load(); e != nil || len(c.Agents) > 0 {
		t.Fatal("persisted failed authorization")
	}
	if e := os.MkdirAll(root, 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Do(ctx, start); e != nil {
		t.Fatal(e)
	}
	enabled, e := s.Config.Load()
	a := enabled.Agents[id]
	if e != nil || !a.Enabled || len(a.Roots) != 1 || a.Roots[0].Path != platform.Canonical(root) || s.Config.Check(id, "", a.Roots[0]) != nil {
		t.Fatal("wrong authorization")
	}
	if _, e := s.Do(ctx, Request{Op: "rescan", ID: id}); e != nil {
		t.Fatal(e)
	}
	newRoot := t.TempDir()
	if _, e := s.Do(ctx, Request{Op: "enable", ID: id, Paths: []string{newRoot}, Digest: enabled.Digest}); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Do(ctx, start); e != core.Code("CONFIG_CHANGED") {
		t.Fatal("stale default overwrote edit", e)
	}
	if s.Config.Check(id, "", a.Roots[0]) == nil {
		t.Fatal("old directory remained authorized")
	}
	if _, e := s.Do(ctx, Request{Op: "disable", ID: id}); e != nil {
		t.Fatal(e)
	}
	stored, e := s.settings()
	if e != nil || stored.Config.Agents[id].Roots[0].Path != platform.Canonical(newRoot) || stored.DefaultDirs[id] != root {
		t.Fatal("lost custom path")
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "relative")
	if _, e := s.Do(ctx, Request{Op: "enable-default", ID: id}); e != core.Code("NO_DEFAULT_DIR") {
		t.Fatal("unsafe default", e)
	}
	if _, e := s.Do(ctx, Request{Op: "enable-default", ID: id, Paths: []string{root}}); e != core.Invalid {
		t.Fatal("ambiguous roots", e)
	}
}
