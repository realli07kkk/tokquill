package builtin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPlatformDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	r := Registry()
	for _, tc := range []struct{ id, env, base, sub string }{
		{"builtin.codex", "CODEX_HOME", ".codex", "sessions"},
		{"builtin.claude-code", "CLAUDE_CONFIG_DIR", ".claude", "projects"},
	} {
		t.Setenv(tc.env, "")
		entry := r.Get(tc.id)
		if entry.Dirs.Resolve() != filepath.Join(home, tc.base, tc.sub) {
			t.Fatal("unexpected default", tc.id)
		}
		custom := filepath.Join(home, "配置 目录")
		t.Setenv(tc.env, custom)
		if entry.Dirs.Resolve() != filepath.Join(custom, tc.sub) {
			t.Fatal("override ignored", tc.id)
		}
		for _, unsafe := range []string{"relative", "//remote/share"} {
			t.Setenv(tc.env, unsafe)
			if entry.Dirs.Resolve() != "" {
				t.Fatal("unsafe override")
			}
		}
	}
	if items, err := os.ReadDir(home); err != nil || len(items) != 0 {
		t.Fatal("resolving defaults wrote to home")
	}
}
