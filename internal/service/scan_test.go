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
