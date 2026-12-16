package agent

import (
	"github.com/realli07kkk/tokquill/internal/core"
	"path/filepath"
	"testing"
)

type noop struct{ Adapter }

func (noop) Descriptor() core.Descriptor {
	return core.Descriptor{ID: "builtin.test", Version: "1", Identity: 1, State: 1}
}

func TestRoamingDirectory(t *testing.T) {
	home, roaming, custom := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", roaming)
	t.Setenv("SAMPLE_ROOT", "")
	d := Directories{Darwin: ".sample/sessions", Windows: "sample/sessions", WindowsRoaming: true, BaseEnv: "SAMPLE_ROOT"}
	if d.resolve("darwin") != filepath.Join(home, ".sample", "sessions") ||
		d.resolve("windows") != filepath.Join(roaming, "sample", "sessions") {
		t.Fatal("wrong platform base")
	}
	t.Setenv("APPDATA", "")
	if d.resolve("windows") != filepath.Join(home, "AppData", "Roaming", "sample", "sessions") {
		t.Fatal("missing fallback")
	}
	t.Setenv("APPDATA", "//remote/share")
	if d.resolve("windows") != "" {
		t.Fatal("accepted remote base")
	}
	t.Setenv("SAMPLE_ROOT", custom)
	if d.resolve("windows") != filepath.Join(custom, "sessions") {
		t.Fatal("explicit local override ignored")
	}
}

func TestRegistry(t *testing.T) {
	r := Registry{}
	item := Registration{Adapter: noop{}, Name: "test", Dirs: Directories{Darwin: "data/log", Windows: "data/win"}}
	if r.Add(item) != nil || r.Add(item) == nil {
		t.Fatal("id collision")
	}
}

func TestDirectoriesRequired(t *testing.T) {
	for _, dir := range []string{"", ".", "..", "../private", "./root", "a//b", "a/..", "a/./b", "/all", "D:/dir", `a\b`, "~/.a", "$HOME/a", "%USERPROFILE%/a", " a", "x/ ", "x./y", "x\ny"} {
		for _, dirs := range []Directories{{Darwin: dir, Windows: "ok"}, {Darwin: "ok", Windows: dir}} {
			var r Registry
			if r.Add(Registration{Adapter: noop{}, Name: "test", Dirs: dirs}) != core.Invalid || r.Get("builtin.test").Adapter != nil {
				t.Fatal("accepted invalid platform default")
			}
		}
	}
	d := Directories{Darwin: "Library/Logs/Example", Windows: "AppData/Local/Example"}
	if d.relative("darwin") != d.Darwin || d.relative("windows") != d.Windows || d.relative("other") != "" {
		t.Fatal("platform selection")
	}
}
