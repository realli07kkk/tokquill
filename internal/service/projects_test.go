package service

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/realli07kkk/tokquill/internal/builtin"
	"github.com/realli07kkk/tokquill/internal/config"
	"github.com/realli07kkk/tokquill/internal/core"
	"google.golang.org/protobuf/encoding/protowire"
	_ "modernc.org/sqlite"
)

func TestProjectsMapping(t *testing.T) {
	ctx := t.Context()
	work := t.TempDir()
	host := t.TempDir()
	s := Service{Config: config.Store{Work: work, Host: host}, Registry: builtin.Registry(), Now: time.Now}

	codexRoot := t.TempDir()
	claudeRoot := t.TempDir()
	dshRoot := t.TempDir()
	zcodeRoot := t.TempDir()
	icodeRoot := t.TempDir()
	agRoot := t.TempDir()
	disabledRoot := t.TempDir()

	// Codex 明文与压缩文件
	writeText(t, filepath.Join(codexRoot, "2026", "a.jsonl"), `{"type":"session_meta","payload":{"id":"t1","cwd":"/tmp/work/codex-plain"}}`+"\n")
	writeZstd(t, filepath.Join(codexRoot, "rollout-1.jsonl.zst"), `{"type":"session_meta","payload":{"id":"t2","cwd":"/tmp/work/codex-zst"}}`+"\n")

	// Claude Code
	writeText(t, filepath.Join(claudeRoot, "proj", "s.jsonl"), `{"type":"user","cwd":"/tmp/work/claude-app"}`+"\n")

	// DeepSeek Harness
	writeText(t, filepath.Join(dshRoot, "s1", "session.v4.jsonl"), `{"type":"session","version":4,"id":"d1","cwd":"/tmp/work/dsh-app"}`+"\n")

	// iCode
	writeText(t, filepath.Join(icodeRoot, "s1", "trajectory", "events.jsonl"),
		`{"schema_version":1,"event_type":"session.started","payload":{"workspace_fingerprint":"fp1","workspace_path":"/tmp/work/icode-app"}}`+"\n")

	// ZCode SQLite (带 WAL)
	zdb, err := sql.Open("sqlite", filepath.Join(zcodeRoot, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`PRAGMA journal_mode=WAL`,
		`PRAGMA wal_autocheckpoint=0`,
		`CREATE TABLE project(id TEXT PRIMARY KEY, worktree TEXT)`,
		`CREATE TABLE session(id TEXT PRIMARY KEY, project_id TEXT)`,
		`INSERT INTO project VALUES('zp1', '/tmp/work/zcode-app')`,
		`INSERT INTO session VALUES('zs1', 'zp1')`,
	} {
		if _, err := zdb.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { zdb.Close() })

	// Antigravity SQLite (field 18 为 file:// URI)
	agdb, err := sql.Open("sqlite", filepath.Join(agRoot, "00000000-0000-4000-8000-000000000001.db"))
	if err != nil {
		t.Fatal(err)
	}
	var blob []byte
	blob = protowire.AppendTag(blob, 18, protowire.BytesType)
	blob = protowire.AppendBytes(blob, []byte("file:///tmp/work/ag%20app"))
	if _, err := agdb.ExecContext(ctx, `CREATE TABLE trajectory_metadata_blob(data BLOB)`); err != nil {
		t.Fatal(err)
	}
	if _, err := agdb.ExecContext(ctx, `INSERT INTO trajectory_metadata_blob VALUES(?)`, blob); err != nil {
		t.Fatal(err)
	}
	agdb.Close()

	// 未授权/停用目录不会被读取
	writeText(t, filepath.Join(disabledRoot, "x.jsonl"), `{"type":"user","cwd":"/tmp/work/should-not-appear"}`+"\n")

	enable := func(id, root string) {
		st, err := s.Do(ctx, Request{Op: "settings"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Do(ctx, Request{Op: "enable", ID: id, Paths: []string{root}, Digest: st.(Settings).Config.Digest}); err != nil {
			t.Fatal(id, err)
		}
	}
	enable("builtin.codex", codexRoot)
	enable("builtin.claude-code", claudeRoot)
	enable("builtin.deepseek-harness", dshRoot)
	enable("builtin.zcode", zcodeRoot)
	enable("builtin.icode", icodeRoot)
	enable("builtin.antigravity", agRoot)

	res, err := s.Do(ctx, Request{Op: "projects"})
	if err != nil {
		t.Fatal(err)
	}
	got := res.(map[string]string)
	want := map[string]string{
		core.Key("/tmp/work/codex-plain"):  "/tmp/work/codex-plain",
		core.Key("/tmp/work/codex-zst"):    "/tmp/work/codex-zst",
		core.Key("/tmp/work/claude-app"):   "/tmp/work/claude-app",
		core.Key("/tmp/work/dsh-app"):      "/tmp/work/dsh-app",
		core.Key("icode-workspace", "fp1"): "/tmp/work/icode-app",
		core.Key("zcode-project", "zp1"):   "/tmp/work/zcode-app",
		core.Key("antigravity-project", core.Hash([]byte("file:///tmp/work/ag%20app"))): "/tmp/work/ag app",
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("key %s: got %q, want %q", k, got[k], v)
		}
	}
	if _, leaked := got[core.Key("/tmp/work/should-not-appear")]; leaked {
		t.Fatal("read unauthorized directory")
	}
	// 确认 projects 请求不会创建 usage.db
	if _, err := os.Stat(filepath.Join(work, "usage.db")); !os.IsNotExist(err) {
		t.Fatal("projects unexpectedly created usage.db")
	}
}

func writeText(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func writeZstd(t *testing.T, p, content string) {
	t.Helper()
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, enc.EncodeAll([]byte(content), nil), 0600); err != nil {
		t.Fatal(err)
	}
}
