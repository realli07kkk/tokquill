package config

import (
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/platform"
	"os"
	"path/filepath"
	"testing"
)

func TestAuthorization(t *testing.T) {
	s := Store{t.TempDir(), t.TempDir()}
	root := t.TempDir()
	id := "custom.example.toy"
	fp := core.Key("bin")
	if s.Configure(id, fp, []string{root}) != core.Untrusted {
		t.Fatal("self approval")
	}
	if s.Register(id, fp) != nil || s.Configure(id, fp, []string{root}) != nil {
		t.Fatal("grant")
	}
	c, e := s.Load()
	if e != nil {
		t.Fatal(e)
	}
	r := c.Agents[id].Roots[0]
	if e = s.Check(id, fp, r); e != nil {
		t.Fatal(e)
	}
	if s.Configure(id, fp, []string{root, root}) == nil || s.Configure("builtin.test", "", []string{root}) == nil {
		t.Fatal("overlap")
	}
	s2 := Store{t.TempDir(), s.Host}
	b, _ := os.ReadFile(filepath.Join(s.Work, "config.toml"))
	os.WriteFile(filepath.Join(s2.Work, "config.toml"), b, 0600)
	if s2.Check(id, fp, r) != core.Untrusted {
		t.Fatal("copied grant")
	}
	if s.Interval(c.Digest, 25) != nil || s.Interval(c.Digest, 30) == nil {
		t.Fatal("digest")
	}
	if s.Register(id, "") != nil || s.Check(id, fp, r) != core.Untrusted {
		t.Fatal("revoke")
	}
}
func TestInvalidAndLock(t *testing.T) {
	s := Store{t.TempDir(), t.TempDir()}
	p := filepath.Join(s.Work, "config.toml")
	for _, bad := range []string{"config_version=2", "config_version=1\ntrusted=true", "["} {
		os.WriteFile(p, []byte(bad), 0600)
		if s.Configure("builtin.test", "", nil) != core.Config {
			t.Fatal("overwrite")
		}
		b, _ := os.ReadFile(p)
		if string(b) != bad {
			t.Fatal("changed")
		}
	}
	l, e := platform.Lock(s.Work, "scan")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	if _, e = platform.Lock(s.Work, "scan"); e != core.Busy {
		t.Fatal("overlap scan")
	}
}

func TestExplicitSharing(t *testing.T) {
	s := Store{t.TempDir(), t.TempDir()}
	root := t.TempDir()
	if e := s.Configure("builtin.codex", "", []string{root}); e != nil {
		t.Fatal(e)
	}
	cfg, _ := s.Load()
	if e := s.UpdateRoots("builtin.claude-code", "", []string{root}, cfg.Digest, false); e != core.Code("ROOT_OVERLAP") {
		t.Fatal(e)
	}
	if e := s.UpdateRoots("builtin.claude-code", "", []string{root}, cfg.Digest, true); e != nil {
		t.Fatal(e)
	}
	if e := s.UpdateRoots("builtin.codex", "", nil, cfg.Digest, false); e != core.Code("CONFIG_CHANGED") {
		t.Fatal("lost write", e)
	}
	for _, path := range []string{s.Work, s.Host} {
		if s.UpdateRoots("builtin.test", "", []string{path}, "", true) == nil {
			t.Fatal("workspace self scan")
		}
	}
}
