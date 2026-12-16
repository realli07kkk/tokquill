package builtin

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/realli07kkk/tokquill/internal/core"
)

func sourceDB(f *fixture, name, schema string) *sql.DB {
	f.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.root.Path, name))
	if err != nil {
		f.t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	f.t.Cleanup(func() { db.Close() })
	execSQL(f.t, db, schema)
	return db
}

func execSQL(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func fingerprints(f *fixture) map[string]string {
	f.t.Helper()
	out := map[string]string{}
	entries, err := os.ReadDir(f.root.Path)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		buf, err := os.ReadFile(filepath.Join(f.root.Path, e.Name()))
		if err != nil {
			f.t.Fatal(err)
		}
		out[e.Name()] = core.Hash(buf)
	}
	return out
}

const zSchema = `
PRAGMA journal_mode=WAL;
PRAGMA wal_autocheckpoint=0;
CREATE TABLE session(id TEXT PRIMARY KEY,project_id TEXT,title TEXT);
INSERT INTO session VALUES ('SYNTHETIC_PRIVATE_s','SYNTHETIC_PRIVATE_p','SYNTHETIC_PRIVATE_title');
CREATE TABLE model_usage(id TEXT PRIMARY KEY,session_id TEXT DEFAULT 'SYNTHETIC_PRIVATE_s',model_id TEXT DEFAULT 'z-model',
status TEXT DEFAULT 'completed',started_at INTEGER DEFAULT 1767225600000,duration_ms INTEGER DEFAULT 0,
input_tokens INTEGER DEFAULT 0,output_tokens INTEGER DEFAULT 0,cache_read_input_tokens INTEGER DEFAULT 0,
cache_creation_input_tokens INTEGER DEFAULT 0,provider_total_tokens INTEGER, computed_total_tokens INTEGER DEFAULT 0,
raw_usage_json TEXT, error_message TEXT DEFAULT 'SYNTHETIC_PRIVATE_error');
CREATE TABLE turn_usage(computed_total_tokens INTEGER);
INSERT INTO turn_usage VALUES(999);
`

func TestZCodeWAL(t *testing.T) {
	f := newFixture(t, "zcode")
	db := sourceDB(f, "db.sqlite", zSchema)
	f.write("backup/db.sqlite", []byte("ignored"))
	f.write("previous.sqlite", []byte("ignored"))
	execSQL(t, db, `INSERT INTO model_usage(id,status) VALUES ('early','running');
INSERT INTO model_usage(id,input_tokens,output_tokens,cache_read_input_tokens,cache_creation_input_tokens,computed_total_tokens,raw_usage_json)
VALUES ('SYNTHETIC_PRIVATE_request',100,12,70,15,112,'{"inputTokens":100,"outputTokens":12,"cacheWriteTokens":15,"cacheReadTokens":70,"reasoningTokens":5}');
INSERT INTO model_usage(id,status,started_at,input_tokens,raw_usage_json)
VALUES ('retry','error',1767225600001,9,'{"inputTokens":9,"cacheReadTokens":0,"outputTokens":0}');`)
	before := fingerprints(f)
	if before["db.sqlite-wal"] == "" {
		t.Fatal("expected WAL")
	}
	if c := f.scan(false, nil); c.Inserted != 2 || c.Issue != "" {
		t.Fatal(c)
	}
	if c := f.scan(false, nil); c.Inserted != 0 || c.Duplicates != 0 {
		t.Fatal(c)
	}
	if !reflect.DeepEqual(before, fingerprints(f)) {
		t.Fatal("source or sidecar changed")
	}
	rows := f.rows()
	if len(rows) != 2 {
		t.Fatal(len(rows))
	}
	v := rows[1]
	if *v.Model != "z-model" || *v.Project != core.Key("zcode-project", "SYNTHETIC_PRIVATE_p") || *v.Input != 15 || *v.Read != 70 || *v.Write != 15 || *v.Total != 112 || *v.Latency != 0 {
		t.Fatal("cache counted twice or duration/project missing")
	}
	if v = rows[0]; v.Input != nil || v.Write != nil || *v.Read != 0 || *v.Output != 0 || *v.Total != 9 {
		t.Fatal("absent write and reported zero were conflated")
	}
	execSQL(t, db, `INSERT INTO model_usage(id,started_at,raw_usage_json) VALUES ('zero',1767225600002,'{"inputTokens":0,"outputTokens":0,"cacheReadTokens":0,"cacheWriteTokens":0}');`)
	if c := f.scan(false, nil); c.Inserted != 1 || c.Duplicates != 0 || c.Issue != "" {
		t.Fatal(c)
	}
	if *f.rows()[0].Total != 0 {
		t.Fatal("missing zero")
	}
	execSQL(t, db, `UPDATE model_usage SET status='cancelled',started_at=1767225600003,input_tokens=100,cache_read_input_tokens=70,cache_creation_input_tokens=15,output_tokens=12,provider_total_tokens=197,computed_total_tokens=112 WHERE id='early'`)
	if c := f.scan(false, nil); c.Inserted != 1 || c.Issue != "" {
		t.Fatal(c)
	}
	if z := f.rows()[0]; *z.Input != 15 || *z.InputTotal != 100 || *z.Total != 112 {
		t.Fatal("provider total overrode normalized counters")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before = fingerprints(f)
	if c := f.scan(false, nil); c.Inserted != 0 || c.Duplicates != 0 {
		t.Fatal(c)
	}
	if c := f.scan(true, nil); c.Inserted != 0 || c.Duplicates != 4 {
		t.Fatal(c)
	}
	if !reflect.DeepEqual(before, fingerprints(f)) {
		t.Fatal("read created sidecar")
	}
	f.assertPrivate()
}

func TestZCodeBadRowsAndConflict(t *testing.T) {
	f := newFixture(t, "zcode")
	db := sourceDB(f, "db.sqlite", zSchema)
	execSQL(t, db, `INSERT INTO model_usage(id,input_tokens,raw_usage_json) VALUES ('invalid',2,'{'), ('negative',-2,NULL),('absent',0,NULL),('mismatch',123,'{"inputTokens":4}'),('valid',4,'{"inputTokens":4}');`)
	if c := f.scan(false, nil); c.Inserted != 1 || c.Skipped != 4 || c.Issue == "" {
		t.Fatal(c)
	}
	if r := f.rows()[0]; r.Total != nil || *r.InputTotal != 4 || r.Output != nil {
		t.Fatal("unknown output became zero")
	}
	execSQL(t, db, `UPDATE model_usage SET input_tokens=7, raw_usage_json='{"inputTokens":7}' WHERE id='valid'`)
	f.scan(false, core.Conflict)
	if *f.rows()[0].InputTotal != 4 {
		t.Fatal("conflicting fact replaced original")
	}
}

func TestZCodeRejectsOtherSources(t *testing.T) {
	f := newFixture(t, "zcode")
	f.scan(false, core.Code("UNSUPPORTED_SOURCE"))
	db := sourceDB(f, "db.sqlite", "CREATE TABLE unrelated(message text)")
	db.Close()
	f.scan(false, core.Code("UNSUPPORTED_SOURCE"))
	if os.Symlink(filepath.Join(f.root.Path, "db.sqlite"), filepath.Join(f.root.Path, "db.sqlite-wal")) == nil {
		f.scan(false, core.Denied)
	}
}

func TestZCodeCacheOnlyAndMissingUsage(t *testing.T) {
	f := newFixture(t, "zcode")
	db := sourceDB(f, "db.sqlite", zSchema)
	execSQL(t, db, `INSERT INTO model_usage(id,input_tokens,output_tokens,cache_read_input_tokens,cache_creation_input_tokens,raw_usage_json)
VALUES ('cache',0,2,7,3,'{"inputTokens":0,"outputTokens":2,"cacheReadTokens":7,"cacheWriteTokens":3}'),
('unreported',0,0,0,0,NULL),
('incomplete',0,3,7,0,'{"outputTokens":3,"cacheReadTokens":7}');`)
	if c := f.scan(false, nil); c.Inserted != 2 || c.Skipped != 1 || c.Issue != "PARTIAL_USAGE" {
		t.Fatal(c)
	}
	rows := f.rows()
	if len(rows) != 2 {
		t.Fatalf("rows %d", len(rows))
	}
	for _, r := range rows {
		switch *r.Output {
		case 2:
			if *r.Total != 12 || *r.Input != 0 || *r.InputTotal != 10 {
				t.Fatal("wrong cache-only sum")
			}
		case 3:
			if r.Total != nil || r.InputTotal != nil || r.Write != nil || *r.Read != 7 {
				t.Fatal("inferred an unreported input")
			}
		default:
			t.Fatal("unreported usage counted")
		}
	}
}
