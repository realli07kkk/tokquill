package service

import (
	"database/sql"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/realli07kkk/tokquill/internal/builtin"
	"github.com/realli07kkk/tokquill/internal/config"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/storage"
	"google.golang.org/protobuf/encoding/protowire"
	_ "modernc.org/sqlite"
)

func TestICodeProjectHistoryUsesSessionDirectory(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	s := &Service{Config: config.Store{Work: t.TempDir(), Host: t.TempDir()}, Registry: builtin.Registry(),
		Now: func() time.Time { return time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) }}
	s.EnableCache()
	defer s.Close()
	do := func(r Request) any {
		t.Helper()
		v, err := s.Do(ctx, r)
		if err != nil {
			t.Fatal(r.Op, err)
		}
		return v
	}
	do(Request{Op: "enable", ID: "builtin.icode", Paths: []string{root}})
	writeText(t, filepath.Join(root, "one", "trajectory", "events.jsonl"), `{"event_type":"session.started","session_id":"s","payload":{"workspace_fingerprint":"fp"}}
{"event_type":"turn.started","turn_id":"t","payload":{"workspace_revision":"rev"}}
{"event_type":"tool.started","payload":{"arguments":{"path":"/private/tmp/synthetic-report.txt"}}}
{"event_type":"model.exchange.finished","occurred_at":"2026-01-01T00:00:00Z","session_id":"s","operation_id":"o1","turn_id":"t","payload":{"request_model":"test","usage":{"normalized":{"input_total":10,"output_total":2}}}}
{"event_type":"model.exchange.finished","occurred_at":"2026-03-01T00:00:00Z","session_id":"s","operation_id":"o2","turn_id":"t","payload":{"request_model":"test","usage":{"normalized":{"input_total":3,"output_total":1}}}}
`)
	writeText(t, filepath.Join(root, "one", "other.json"), `{"cwd":"/tmp/unrelated"}`)
	do(Request{Op: "rescan"})
	history := Request{Op: "overview", Filter: storage.Filter{From: "2026-01-01", To: "2026-03-02", Group: "project"}}
	key := core.Key("icode-workspace", "rev")
	checkHistory := func() {
		t.Helper()
		o := do(history).(storage.Overview)
		if len(o.Groups) != 1 || *o.Groups[0].Key != key || o.Groups[0].N != 2 || *o.Groups[0].Metrics["total"].Sum != 16 {
			t.Fatal("archived and recent usage must retain their project and totals")
		}
		p := do(Request{Op: "recent", Filter: storage.Filter{Project: key}}).(storage.Page)
		if len(p.Rows) != 1 || *p.Rows[0].Project != key || *p.Rows[0].Total != 4 {
			t.Fatal("project drilldown changed")
		}
	}
	checkHistory()
	checkPaths := func(want string) {
		t.Helper()
		paths := do(Request{Op: "projects"}).(map[string]string)
		if want == "" {
			if len(paths) != 0 {
				t.Error("missing startup directory must leave the display on the digest")
			}
		} else if paths[key] != want || paths[core.Key("icode-workspace", "fp")] != want {
			t.Errorf("got %q, want %q for both session and turn", paths[key], want)
		}
	}
	checkPaths("")
	// 会话记录可能远大于元数据读取上限，且仅 session.json 更新时也应刷新缓存。
	meta := filepath.Join(root, "one", "session.json")
	writeText(t, meta, `{"meta":{"session_id":"s","primary_cwd":"/work/start"},"state":{"content":"`+strings.Repeat("x", 1<<20)+`"}}`)
	checkPaths("/work/start")
	checkPaths("/work/start")
	writeText(t, meta, `{"meta":{"primary_cwd":"file:///C:/work/demo%20app"},"state":{"path":"/tmp/ignored"}}`)
	checkPaths("C:/work/demo app")
	if err := os.Remove(meta); err != nil {
		t.Fatal(err)
	}
	checkPaths("")
	checkHistory()
}

func TestProjectPathsIgnoreNonStartupRecords(t *testing.T) {
	for _, tc := range []struct {
		name, agent, log string
		want             map[string]string
	}{
		{"turn", "icode", `{"event_type":"session.started","payload":{"workspace_fingerprint":"fp","cwd":"/tmp/start.dir"}}
{"event_type":"turn.started","payload":{"workspace_revision":"rev","cwd":"/tmp/later"}}
{"event_type":"session.started","payload":{"workspace_fingerprint":"fp","cwd":"/tmp/reopened"}}`,
			map[string]string{core.Key("icode-workspace", "fp"): "/tmp/start.dir", core.Key("icode-workspace", "rev"): "/tmp/start.dir"}},
		{"untrusted", "icode", `{"event_type":"session.started","payload":{"workspace_fingerprint":"fp","path":"/tmp/file.txt","tools":{"cwd":"/tmp/tool"}}}
{"event_type":"turn.started","payload":{"workspace_revision":"/tmp/opaque","workspace_dir":"/tmp/later"}}`, nil},
		{"codex", "codex", `{"type":"session_meta","payload":{"cwd":"/tmp/invalid"}}
{"type":"session_meta","payload":{"id":"s","cwd":"/work/start"}}
{"type":"turn_context","payload":{"cwd":"/tmp/turn"}}
{"type":"session_meta","payload":{"id":"parent","cwd":"/tmp/parent"}}`,
			map[string]string{core.Key("/work/start"): "/work/start"}},
		{"missing", "codex", `{"type":"session_meta","payload":{"id":"s"}}
{"type":"session_meta","payload":{"id":"parent","cwd":"/tmp/parent"}}`, nil},
		{"claude", "claude-code", `{"type":"progress","cwd":"/tmp/tool"}
{"type":"user","sessionId":"s","cwd":"/work/start"}
{"type":"assistant","sessionId":"s","cwd":"/tmp/later","requestId":"r","timestamp":"2026-03-01T00:00:00Z","message":{"id":"m","model":"test","role":"assistant","stop_reason":"end_turn","usage":{"output_tokens":1}}}
{"type":"progress","cwd":"/tmp/other"}`,
			map[string]string{core.Key("/work/start"): "/work/start", core.Key("/tmp/later"): "/work/start"}},
		{"dsh", "deepseek-harness", `{"type":"session","id":"s","version":0}
{"type":"session","id":"parent","cwd":"/tmp/parent"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{Config: config.Store{Work: t.TempDir(), Host: t.TempDir()}, Registry: builtin.Registry(), Now: time.Now}
			root := t.TempDir()
			name := "session.jsonl"
			if tc.agent == "icode" {
				name = filepath.Join("trajectory", "events.jsonl")
			}
			writeText(t, filepath.Join(root, name), "\ufeff"+tc.log+"\n")
			if _, err := s.Do(t.Context(), Request{Op: "enable", ID: "builtin." + tc.agent, Paths: []string{root}}); err != nil {
				t.Fatal(err)
			}
			got, err := s.projects(t.Context())
			if err != nil || !maps.Equal(got, tc.want) {
				t.Errorf("got %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestICodeProjectRejectsUnrelatedMetadata(t *testing.T) {
	s := &Service{Config: config.Store{Work: t.TempDir(), Host: t.TempDir()}, Registry: builtin.Registry(), Now: time.Now}
	root := t.TempDir()
	if _, err := s.Do(t.Context(), Request{Op: "enable", ID: "builtin.icode", Paths: []string{root}}); err != nil {
		t.Fatal(err)
	}
	const header = `{"event_type":"session.started","session_id":"s","payload":{"workspace_fingerprint":"fp"}}` + "\n"
	for name, meta := range map[string]string{
		"first":  `{"meta":{"session_id":"s","primary_cwd":"/work/first"}}`,
		"second": `{"meta":{"session_id":"s","primary_cwd":"/work/second"}}`,
	} {
		writeText(t, filepath.Join(root, name, "trajectory", "events.jsonl"), header)
		writeText(t, filepath.Join(root, name, "session.json"), meta)
	}
	check := func(want string) {
		t.Helper()
		got, err := s.projects(t.Context())
		if err != nil || got[core.Key("icode-workspace", "fp")] != want {
			t.Errorf("unexpected directory mapping %v, %v", got, err)
		}
	}
	check("")
	s.EnableCache()
	defer s.Close()
	check("")
	check("")
	writeText(t, filepath.Join(root, "second", "session.json"), `{"meta":{"session_id":"other","primary_cwd":"/work/other"}}`)
	check("/work/first")
	writeText(t, filepath.Join(root, "first", "session.json"), `{"state":{"tool":{"cwd":"/tmp/ignored"}}}`)
	check("")
}

func TestICodeProjectPrefersConsistentSession(t *testing.T) {
	s := &Service{Config: config.Store{Work: t.TempDir(), Host: t.TempDir()}, Registry: builtin.Registry(), Now: time.Now}
	root := t.TempDir()
	if _, err := s.Do(t.Context(), Request{Op: "enable", ID: "builtin.icode", Paths: []string{root}}); err != nil {
		t.Fatal(err)
	}
	writeSession := func(name, start, turn, saved, explicit string) {
		t.Helper()
		dir := filepath.Join(root, name)
		writeText(t, filepath.Join(dir, "trajectory", "events.jsonl"), fmt.Sprintf(
			`{"event_type":"session.started","session_id":%q,"payload":{"workspace_fingerprint":%q,"cwd":%q}}
{"event_type":"turn.started","payload":{"workspace_revision":%q,"cwd":"/tmp/tool"}}
`, name, start, explicit, turn))
		writeText(t, filepath.Join(dir, "session.json"), fmt.Sprintf(
			`{"meta":{"session_id":%q,"primary_cwd":%q}}`, name, saved))
	}
	// 工作区切换后，保存时的目录不能覆盖其他会话已确认的启动目录，即使切换的会话更多。
	writeSession("a", "main", "second", "/work/second", "")
	writeSession("b", "main", "third", "/work/third", "")
	writeSession("c", "main", "main", "/work/main", "")
	writeSession("d", "second", "main", "/work/main", "")
	writeSession("e", "second", "second", "/work/second", "")
	check := func(want string) {
		t.Helper()
		got, err := s.projects(t.Context())
		if err != nil || got[core.Key("icode-workspace", "main")] != want ||
			got[core.Key("icode-workspace", "second")] != "/work/second" {
			t.Fatalf("incorrect project after workspace switch: %v, %v", got, err)
		}
	}
	check("/work/main")
	s.EnableCache()
	defer s.Close()
	check("/work/main")
	check("/work/main")
	// 同等证据冲突时保留未知。明确的启动信息可以解除冲突，删除后重新按余下会话判断。
	writeSession("f", "main", "main", "/work/ambiguous", "")
	check("")
	writeSession("g", "main", "third", "/work/third", "/work/original")
	check("/work/original")
	if err := os.Remove(filepath.Join(root, "g", "trajectory", "events.jsonl")); err != nil {
		t.Fatal(err)
	}
	check("")
}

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
		`CREATE TABLE session(id TEXT PRIMARY KEY, project_id TEXT, directory TEXT)`,
		`INSERT INTO project VALUES('zp1', '/tmp/work/zcode-app')`,
		`INSERT INTO session VALUES('zs1', 'zp1', NULL)`,
		`INSERT INTO project VALUES('zp2', '/tmp/work/zcode-root')`,
		`INSERT INTO session VALUES('zs2', 'zp2', '/tmp/work/zcode-root/start')`,
		`INSERT INTO session VALUES('zs3', '/tmp/opaque-id', NULL)`,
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
	blob2 = protowire.AppendTag(blob2, 7, protowire.BytesType)
	blob2 = protowire.AppendBytes(blob2, []byte("file:///private/tmp/synthetic-report.txt"))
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
		core.Key("/tmp/work/codex-plain"):                                               "/tmp/work/codex-plain",
		core.Key("/tmp/work/codex-zst"):                                                 "/tmp/work/codex-zst",
		core.Key("/tmp/work/claude-app"):                                                "/tmp/work/claude-app",
		core.Key("/tmp/work/dsh-app"):                                                   "/tmp/work/dsh-app",
		core.Key("icode-workspace", "fp1"):                                              "/tmp/work/icode-app",
		core.Key("icode-workspace", "rev1"):                                             "/tmp/work/icode-app",
		core.Key("icode-workspace", "fp2"):                                              "/tmp/work/icode-sibling",
		core.Key("icode-workspace", "rev2"):                                             "/tmp/work/icode-sibling",
		core.Key("zcode-project", "zp2"):                                                "/tmp/work/zcode-root/start",
		core.Key("zcode-project", "zp1"):                                                "/tmp/work/zcode-app",
		core.Key("antigravity-project", core.Hash([]byte("file:///tmp/work/ag%20app"))): "/tmp/work/ag app",
		core.Key("antigravity-project", core.Hash([]byte("ff52da06-cc2c-4f28-b227-111122223333"))): "/tmp/work/ag nested",
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("key %s: got %q, want %q", k, got[k], v)
		}
	}
	if _, leaked := got[core.Key("zcode-project", "/tmp/opaque-id")]; leaked {
		t.Fatal("an ID is not a working directory")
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
