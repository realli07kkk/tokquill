package service

import (
	"github.com/realli07kkk/tokquill/internal/core"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalLogs(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	now := time.Date(2026, 12, 1, 23, 59, 0, 0, time.UTC)
	for i := range 8 {
		appendLog(logs, now.AddDate(0, 0, i), []byte("{}\n"), 4)
	}
	appendLog(logs, now.AddDate(0, 0, 7), []byte("{}\n"), 4)
	files, e := os.ReadDir(logs)
	if e != nil || len(files) != 7 || files[6].Name() != "scan-2026-12-08-000001.jsonl" {
		t.Fatal(files, e)
	}
	record(dir, time.Now(), "scan", core.Partial, Report{Results: []Result{{Root: "PRIVATE_PATH", ID: "PRIVATE_ID"}}})
	files, _ = os.ReadDir(logs)
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(logs, f.Name()))
		if strings.Contains(string(b), "PRIVATE") {
			t.Fatal("leak")
		}
	}
}
func TestLogFailureIsNonFatal(t *testing.T) {
	s, _ := setup(t)
	if e := os.WriteFile(filepath.Join(s.Config.Work, "logs"), []byte("keep"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Do(t.Context(), Request{Op: "rescan"}); e != nil {
		t.Fatal(e)
	}
}
