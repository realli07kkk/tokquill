package builtin

import (
	"database/sql"
	"reflect"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/realli07kkk/tokquill/internal/core"
)

const agSchema = `
CREATE TABLE steps(idx INTEGER PRIMARY KEY, step_type INTEGER, metadata BLOB, step_payload BLOB);
CREATE TABLE gen_metadata(idx INTEGER PRIMARY KEY,data BLOB);
CREATE TABLE trajectory_metadata_blob(data BLOB);`

const agFile = "00000000-0000-4000-8000-000000000001.db"

func wire(parts ...[]byte) []byte {
	var b []byte
	for _, part := range parts {
		b = append(b, part...)
	}
	return b
}

func fieldBytes(n protowire.Number, b []byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(nil, n, protowire.BytesType), b)
}

func fieldNumber(n protowire.Number, value uint64) []byte {
	return protowire.AppendVarint(protowire.AppendTag(nil, n, protowire.VarintType), value)
}

func agTime(ms int) []byte {
	return wire(fieldNumber(1, 1767225600+uint64(ms/1000)), fieldNumber(2, uint64(ms%1000)*1_000_000))
}

func agUsage(id string, counts ...[]byte) []byte {
	return wire(fieldBytes(11, []byte(id)), wire(counts...))
}

func generation(stats []byte, model string, start []byte) []byte {
	chat := wire(fieldBytes(4, stats), fieldBytes(19, []byte(model)), fieldBytes(40, []byte("SYNTHETIC_PRIVATE_text")))
	if start != nil {
		chat = append(chat, fieldBytes(9, fieldBytes(4, start))...)
	}
	return fieldBytes(1, chat)
}

func agStep(t *testing.T, db *sql.DB, index int, id string, ms int) {
	t.Helper()
	step := wire(fieldBytes(1, agTime(ms)), fieldBytes(32, agTime(ms+1)), fieldBytes(7, agTime(ms+88)), fieldBytes(9, agUsage(id, fieldNumber(2, 999))))
	execSQL(t, db, "INSERT INTO steps VALUES(?,15,?,?)", index, step, []byte("SYNTHETIC_PRIVATE_prompt"))
}

func TestAntigravityGenerations(t *testing.T) {
	f := newFixture(t, "antigravity")
	f.write("conversation_summaries.db", []byte("ignored"))
	f.write("backup/"+agFile, []byte("ignored"))
	f.write("not-a-conversation.db", []byte("ignored"))
	first := agUsage("SYNTHETIC_PRIVATE_A", fieldNumber(2, 10), fieldNumber(3, 12), fieldNumber(4, 20), fieldNumber(5, 70), fieldNumber(9, 7), fieldNumber(10, 5))
	second := agUsage("SYNTHETIC_PRIVATE_B", fieldNumber(2, 14), fieldNumber(3, 5), fieldNumber(9, 7), fieldNumber(10, 5))
	for i, name := range []string{agFile, "00000000-0000-4000-8000-000000000002.db"} {
		db := sourceDB(f, name, "PRAGMA journal_mode=WAL;"+agSchema)
		execSQL(t, db, "INSERT INTO trajectory_metadata_blob VALUES(?)", fieldBytes(18, []byte("SYNTHETIC_PRIVATE_project")))
		agStep(t, db, 34, "SYNTHETIC_PRIVATE_A", 50)
		agStep(t, db, 36, "SYNTHETIC_PRIVATE_A", 60)
		execSQL(t, db, "INSERT INTO gen_metadata VALUES(?,?)", i+1, generation(first, "ag-model", nil))
		if i == 0 {
			agStep(t, db, 1, "SYNTHETIC_PRIVATE_B", 12)
			execSQL(t, db, "INSERT INTO gen_metadata VALUES(22,?)", generation(second, "ag-model", agTime(456)))
			execSQL(t, db, "INSERT INTO gen_metadata VALUES(23,?)", generation(agUsage("zero", fieldNumber(2, 0), fieldNumber(3, 0)), "ag-model", agTime(999)))
		} else {
			db.Close()
		}
	}
	before := fingerprints(f)
	if c := f.scan(false, nil); c.Inserted != 3 || c.Duplicates != 1 || c.Skipped != 0 {
		t.Fatal(c)
	}
	if c := f.scan(false, nil); c.Inserted != 0 || c.Duplicates != 0 {
		t.Fatal(c)
	}
	if c := f.scan(true, nil); c.Inserted != 0 || c.Duplicates != 4 {
		t.Fatal(c)
	}
	if !reflect.DeepEqual(before, fingerprints(f)) {
		t.Fatal("source changed")
	}
	rows := f.rows()
	if len(rows) != 3 || *rows[0].Total != 0 || rows[0].Latency != nil {
		t.Fatal("incorrect known zero or missing latency")
	}
	a, b := rows[2], rows[1]
	if a.At != 1767225600050 || *a.Project != core.Key("antigravity-project", core.Hash([]byte("SYNTHETIC_PRIVATE_project"))) || *a.Model != "ag-model" || *a.Input != 10 || *a.Read != 70 || *a.Write != 20 || *a.Output != 12 || *a.Total != 112 || *a.Latency != 87 {
		t.Fatal("usage attributed to wrong step or double counted")
	}
	if b.At != 1767225600456 || *b.Output != 12 || *b.Total != 26 || *b.Read != 0 || *b.Write != 0 {
		t.Fatal("timestamp precedence, output split or protobuf default")
	}
	f.assertPrivate()
}

func TestAntigravityRejectsAmbiguousFacts(t *testing.T) {
	f := newFixture(t, "antigravity")
	db := sourceDB(f, agFile, agSchema)
	for i, data := range [][]byte{
		{0x0a, 0xff}, generation(nil, "m", agTime(0)),
		generation(agUsage("", fieldNumber(2, 0)), "m", agTime(0)),
		generation(agUsage("no-time", fieldNumber(2, 12)), "m", nil),
		generation(agUsage("bad-nanos", fieldNumber(2, 11)), "m", wire(fieldNumber(1, 4), fieldNumber(2, 1e9))),
		generation(agUsage("overflow", fieldNumber(3, uint64(core.Max)+1)), "m", agTime(0)),
		generation(agUsage("duplicate", fieldNumber(2, 1), fieldNumber(2, 2)), "m", agTime(0)),
		generation(agUsage("bad-wire", fieldBytes(3, []byte("x"))), "m", agTime(0)),
		generation(agUsage("only-output", fieldNumber(3, 7)), "sk-SYNTHETIC_PRIVATE_secret", agTime(7)),
	} {
		execSQL(t, db, "INSERT INTO gen_metadata VALUES(?,?)", i, data)
	}
	if c := f.scan(false, nil); c.Inserted != 1 || c.Skipped != 9 || c.Issue == "" {
		t.Fatal(c)
	}
	if v := f.rows()[0]; v.Total != nil || v.Input != nil || *v.Output != 7 || v.Model != nil || v.Project != nil {
		t.Fatal("invalid fallback")
	}
	f.assertPrivate()
}

func TestAntigravityCoverage(t *testing.T) {
	f := newFixture(t, "antigravity")
	f.write("00000000-0000-4000-8000-000000000003.pb", []byte("SYNTHETIC_PRIVATE_binary"))
	f.scan(false, core.Code("UNSUPPORTED_SOURCE"))
	db := sourceDB(f, agFile, agSchema)
	execSQL(t, db, "INSERT INTO gen_metadata VALUES(0,?)", generation(agUsage("r", fieldNumber(2, 8), fieldNumber(3, 1)), "model", agTime(0)))
	if c := f.scan(false, core.Partial); c.Inserted != 1 {
		t.Fatal(c)
	}
	if c := f.scan(false, core.Partial); c.Inserted != 0 {
		t.Fatal(c)
	}
}

func TestAntigravityLateTiming(t *testing.T) {
	f := newFixture(t, "antigravity")
	db := sourceDB(f, agFile, agSchema)
	execSQL(t, db, "INSERT INTO gen_metadata VALUES(0,?)", generation(agUsage("r", fieldNumber(2, 8), fieldNumber(3, 1)), "model", agTime(0)))
	if c := f.scan(false, nil); c.Inserted != 1 || f.rows()[0].Latency != nil {
		t.Fatal(c)
	}
	agStep(t, db, 0, "r", 48)
	if c := f.scan(false, nil); c.Inserted != 0 || c.Bindings != 1 || *f.rows()[0].Latency != 87 {
		t.Fatal(c)
	}
}
