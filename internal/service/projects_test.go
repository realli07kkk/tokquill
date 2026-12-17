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

	// iCode：验证 turn.started 的 workspace_revision 继承会话目录，且缺失目录字段时可从同会话元数据 JSON 补全。
	writeText(t, filepath.Join(icodeRoot, "s1", "trajectory", "events.jsonl"),
		`{"schema_version":1,"event_type":"session.started","payload":{"workspace_fingerprint":"fp1","workspace_path":"/tmp/work/icode-app"}}`+"\n"+
			`{"schema_version":1,"event_type":"turn.started","payload":{"workspace_revision":"rev1"}}`+"\n")
	writeText(t, filepath.Join(icodeRoot, "s2", "session.json"), `{"workspace_dir":"/tmp/work/icode-sibling"}`)
	writeText(t, filepath.Join(icodeRoot, "s2", "trajectory", "events.jsonl"),
		`{"schema_version":1,"event_type":"session.started","payload":{"workspace_fingerprint":"fp2"}}`+"\n"+
			`{"schema_version":1,"event_type":"turn.started","payload":{"workspace_revision":"rev2"}}`+"\n")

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

	// Antigravity SQLite (1: field 18 直接为 file:// URI；2: field 18 为 UUID，目录在嵌套工作区子消息中)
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

	agdb2, err := sql.Open("sqlite", filepath.Join(agRoot, "00000000-0000-4000-8000-000000000002.db"))
	if err != nil {
		t.Fatal(err)
	}
	var wsSub, blob2 []byte
	wsSub = protowire.AppendTag(wsSub, 1, protowire.BytesType)
	wsSub = protowire.AppendBytes(wsSub, []byte("file:///tmp/work/ag%20nested"))
	blob2 = protowire.AppendTag(blob2, 9, protowire.BytesType)
	blob2 = protowire.AppendBytes(blob2, wsSub)
	blob2 = protowire.AppendTag(blob2, 18, protowire.BytesType)
	blob2 = protowire.AppendBytes(blob2, []byte("ff52da06-cc2c-4f28-b227-111122223333"))
	if _, err := agdb2.ExecContext(ctx, `CREATE TABLE trajectory_metadata_blob(data BLOB)`); err != nil {
		t.Fatal(err)
	}
	if _, err := agdb2.ExecContext(ctx, `INSERT INTO trajectory_metadata_blob VALUES(?)`, blob2); err != nil {
		t.Fatal(err)
	}
	agdb2.Close()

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
		core.Key("/tmp/work/codex-plain"):                                                          "/tmp/work/codex-plain",
		core.Key("/tmp/work/codex-zst"):                                                            "/tmp/work/codex-zst",
		core.Key("/tmp/work/claude-app"):                                                           "/tmp/work/claude-app",
		core.Key("/tmp/work/dsh-app"):                                                              "/tmp/work/dsh-app",
		core.Key("icode-workspace", "fp1"):                                                         "/tmp/work/icode-app",
		core.Key("icode-workspace", "rev1"):                                                        "/tmp/work/icode-app",
		core.Key("icode-workspace", "fp2"):                                                         "/tmp/work/icode-sibling",
		core.Key("icode-workspace", "rev2"):                                                        "/tmp/work/icode-sibling",
		core.Key("zcode-project", "zp1"):                                                           "/tmp/work/zcode-app",
		core.Key("antigravity-project", core.Hash([]byte("file:///tmp/work/ag%20app"))):            "/tmp/work/ag app",
		core.Key("antigravity-project", core.Hash([]byte("ff52da06-cc2c-4f28-b227-111122223333"))): "/tmp/work/ag nested",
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

	// 开启桌面常驻缓存后，重复查询应命中缓存并在文件变更/删除时自动更新。
	s.EnableCache()
	defer s.Close()
	if _, err := s.Do(ctx, Request{Op: "projects"}); err != nil {
		t.Fatal(err)
	}
	res2, err := s.Do(ctx, Request{Op: "projects"})
	if err != nil {
		t.Fatal(err)
	}
	if res2.(map[string]string)[core.Key("/tmp/work/claude-app")] != "/tmp/work/claude-app" {
		t.Fatal("cached projects lookup lost entry")
	}
	writeText(t, filepath.Join(claudeRoot, "proj", "s2.jsonl"), `{"type":"user","cwd":"/tmp/work/claude-new"}`+"\n")
	if err := os.Remove(filepath.Join(claudeRoot, "proj", "s.jsonl")); err != nil {
		t.Fatal(err)
	}
	res3, err := s.Do(ctx, Request{Op: "projects"})
	if err != nil {
		t.Fatal(err)
	}
	got3 := res3.(map[string]string)
	if got3[core.Key("/tmp/work/claude-new")] != "/tmp/work/claude-new" {
		t.Fatal("projects cache missed newly added file")
	}
	if _, still := got3[core.Key("/tmp/work/claude-app")]; still {
		t.Fatal("projects cache retained deleted file")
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
