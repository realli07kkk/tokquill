package agent

import (
	"github.com/realli07kkk/tokquill/internal/core"
	"testing"
)

type noop struct{ Adapter }

func (noop) Descriptor() core.Descriptor {
	return core.Descriptor{ID: "builtin.test", Version: "1", Identity: 1, State: 1}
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
