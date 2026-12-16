package builtin

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPlatformDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "Roaming"))
	r := Registry()
	for _, tc := range []struct{ id, env, base, sub string }{
		{"builtin.codex", "CODEX_HOME", ".codex", "sessions"},
		{"builtin.claude-code", "CLAUDE_CONFIG_DIR", ".claude", "projects"},
		{"builtin.icode", "CHRYS_SESSION_ROOT_DIR", ".chrys", "sessions"},
		{"builtin.deepseek-harness", "DSH_HOME", ".dsh", "sessions"},
		{"builtin.antigravity", "GEMINI_CLI_HOME", ".gemini", "antigravity/conversations"},
	} {
		t.Setenv(tc.env, "")
		entry := r.Get(tc.id)
		want := filepath.Join(home, tc.base, tc.sub)
		if runtime.GOOS == "windows" && tc.id == "builtin.icode" {
			want = filepath.Join(home, "Roaming", "chrys", "sessions")
		}
		if entry.Dirs.Resolve() != want {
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
	if r.Get("builtin.zcode").Dirs.Resolve() != filepath.Join(home, ".zcode", "cli", "db") {
		t.Fatal("unexpected ZCode directory")
	}
	if items, err := os.ReadDir(home); err != nil || len(items) != 0 {
		t.Fatal("resolving defaults wrote to home")
	}
}
