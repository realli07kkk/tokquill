package service

import (
	"database/sql"
	"github.com/realli07kkk/tokquill/internal/builtin"
	"github.com/realli07kkk/tokquill/internal/config"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/platform"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func setup(t *testing.T) (*Service, string) {
	t.Helper()
	s := &Service{Config: config.Store{Work: t.TempDir(), Host: t.TempDir()}, Registry: builtin.Registry(), Now: time.Now}
	root := t.TempDir()
	if _, e := s.Do(t.Context(), Request{Op: "enable", ID: "builtin.claude-code", Paths: []string{root}}); e != nil {
		t.Fatal(e)
	}
	return s, root
}
func state(t *testing.T, s *Service) Status {
	t.Helper()
	v, e := s.Do(t.Context(), Request{Op: "status"})
	if e != nil {
		t.Fatal(e)
	}
	return v.(Status)
}
func TestCoverageSurvivesNoop(t *testing.T) {
	s, root := setup(t)
	file := filepath.Join(root, "example.jsonl")
	if e := os.WriteFile(file, []byte("{bad}\n"), 0600); e != nil {
		t.Fatal(e)
	}
	for i := range 2 {
		_, e := s.Do(t.Context(), Request{Op: "rescan"})
		if e != core.Partial || state(t, s).Coverage != "partial" {
			t.Fatalf("scan %d lost coverage warning (%v)", i, e)
		}
	}
	if e := os.WriteFile(file, []byte("{\"type\":\"user\"}\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Do(t.Context(), Request{Op: "rescan", ID: "builtin.claude-code", Replay: true}); e != nil || state(t, s).Coverage != "complete" {
		t.Fatal("replay", e)
	}
}

func TestRecheckLegacyCoverage(t *testing.T) {
	const response = `{"type":"assistant","requestId":"r","timestamp":"2026-01-01T00:00:00Z","message":{"id":"m","model":"test","role":"assistant","stop_reason":"end_turn","usage":{"output_tokens":7}}}` + "\n"
	const call = `{"schema_version":1,"event_type":"model.exchange.finished","session_id":"s","operation_id":"op","occurred_at":"2026-01-01T00:00:00Z","payload":{"request_model":"test","usage":{"normalized":{"adapter_version":1,"output_total":7}}}}` + "\n"
	for _, tc := range []struct{ name, id, line, previous, want string }{
		{"identity", "builtin.claude-code", `{"type":"assistant","message":{"usage":{"output_tokens":99}}}` + "\n" + response, "AMBIGUOUS_ID", ""},
		{"stream", "builtin.claude-code", `{"type":"assistant","message":{"stop_reason":null}}` + "\n" + response, "PARTIAL_USAGE", ""},
		{"cancelled", "builtin.icode", `{"event_type":"model.exchange.finished","payload":{"outcome":"cancelled"}}` + "\n" + call, "PARTIAL_USAGE", ""},
		{"gap", "builtin.icode", `{"schema_version":1,"event_type":"trajectory.gap"}` + "\n" + call, "PARTIAL_USAGE", "PARTIAL_USAGE"},
		{"healthy", "builtin.claude-code", response, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			s := &Service{Config: config.Store{Work: t.TempDir(), Host: t.TempDir()}, Registry: builtin.Registry(), Now: time.Now}
			root := t.TempDir()
			if _, err := s.Do(ctx, Request{Op: "enable", ID: tc.id, Paths: []string{root}}); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(root, "trajectory"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "trajectory", "events.jsonl"), []byte(tc.line), 0600); err != nil {
				t.Fatal(err)
			}
			rescan := Request{Op: "rescan", ID: tc.id}
			if _, err := s.Do(ctx, rescan); err != nil && err != core.Partial {
				t.Fatal(err)
			}
			// 沿用真实游标和已归档的事实，模拟上一版留在同一目录的告警。
			db, err := sql.Open("sqlite", filepath.Join(s.Config.Work, "usage.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err = db.Exec("UPDATE source_checkpoints SET state_version=1"); err != nil {
				t.Fatal(err)
			}
			if tc.previous != "" {
				if _, err = db.Exec("UPDATE scan_status SET result='partial',issue_code=?", tc.previous); err != nil {
					t.Fatal(err)
				}
			}
			for i := range 2 {
				v, err := s.Do(ctx, rescan)
				if tc.want == "" && err != nil || tc.want != "" && err != core.Partial {
					t.Fatalf("scan %d: %v", i, err)
				}
				r := v.(Report).Results[0]
				var duplicates int64
				if i == 0 && tc.previous != "" {
					duplicates = 1
				}
				st := state(t, s)
				if r.Issue != tc.want || r.Inserted != 0 || r.Duplicates != duplicates || st.Scans[0].Issue != tc.want || (st.Coverage == "complete") != (tc.want == "") {
					t.Fatalf("scan %d: counts=%+v coverage=%s", i, r.Counts, st.Coverage)
				}
			}
		})
	}
}

func TestCodexRetryBeforeFirstCheckpoint(t *testing.T) {
	ctx := t.Context()
	s := &Service{Config: config.Store{Work: t.TempDir(), Host: t.TempDir()}, Registry: builtin.Registry(), Now: time.Now}
	root := t.TempDir()
	const id = "builtin.codex"
	if _, err := s.Do(ctx, Request{Op: "enable", ID: id, Paths: []string{root}}); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(root, "rollout-child.jsonl")
	write := func(line string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(line+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"type":"session_meta","payload":{"id":"child","forked_from_id":"child"}}`)
	if _, err := s.Do(ctx, Request{Op: "rescan"}); err != core.Partial || state(t, s).Scans[0].Result != "failed" || state(t, s).Scans[0].Issue != "AMBIGUOUS_ID" {
		t.Fatal("self-referencing fork", err)
	}
	write(`{"type":"session_meta","payload":{"id":"child","forked_from_id":"parent"}}`)
	if _, err := s.Do(ctx, Request{Op: "rescan"}); err != nil || state(t, s).Coverage != "complete" {
		t.Fatal("resolved fork retained a fatal error", err)
	}
}
func TestUnavailablePreviouslySuccessful(t *testing.T) {
	s, root := setup(t)
	if _, e := s.Do(t.Context(), Request{Op: "rescan"}); e != nil {
		t.Fatal(e)
	}
	before := state(t, s)
	if before.Coverage != "complete" {
		t.Fatal(before)
	}
	if e := os.Rename(root, filepath.Join(t.TempDir(), "moved")); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Do(t.Context(), Request{Op: "rescan"}); e != core.Partial {
		t.Fatal(e)
	}
	st := state(t, s)
	if st.Coverage != "partial" || st.Scans[0].Issue != "SOURCE_DENIED" || *st.Scans[0].Success != *before.Scans[0].Success {
		t.Fatal("old success masked failure")
	}
}
func TestScanLockDoesNotBlockReads(t *testing.T) {
	s, _ := setup(t)
	l, e := platform.Lock(s.Config.Work, "scan")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	if _, e = s.Do(t.Context(), Request{Op: "rescan"}); e != core.Busy {
		t.Fatal(e)
	}
	if _, e = s.Do(t.Context(), Request{Op: "overview"}); e != nil {
		t.Fatal(e)
	}
}

func TestMixedConversationCoverage(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	const id = "builtin.antigravity"
	s := &Service{Config: config.Store{Work: t.TempDir(), Host: t.TempDir()}, Registry: builtin.Registry(), Now: time.Now}
	if _, err := s.Do(ctx, Request{Op: "enable", ID: id, Paths: []string{root}}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(root, "00000000-0000-4000-8000-000000000001.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, "CREATE TABLE steps(idx INTEGER,step_type INTEGER,metadata BLOB); CREATE TABLE gen_metadata(idx INTEGER,data BLOB);")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	legacy := filepath.Join(root, "00000000-0000-4000-8000-000000000002.pb")
	if err := os.WriteFile(legacy, []byte("ignored"), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		v, err := s.Do(ctx, Request{Op: "rescan", ID: id})
		if err != core.Partial || v.(Report).Results[0].Result != "partial" || state(t, s).Coverage != "partial" {
			t.Fatal("mixed sources should report partial coverage", err)
		}
	}
	if err := os.Remove(legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Do(ctx, Request{Op: "rescan", ID: id}); err != nil || state(t, s).Coverage != "complete" {
		t.Fatal("file scan did not update coverage", err)
	}
}
