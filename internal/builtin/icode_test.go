package builtin

import (
	"strings"
	"testing"

	"github.com/realli07kkk/tokquill/internal/core"
)

const start = `{"schema_version":1,"session_id":"SYNTHETIC_PRIVATE_session","event_type":"session.started","payload":{"workspace_fingerprint":"SYNTHETIC_PRIVATE_project"}}
{"event_type":"turn.started","turn_id":"SYNTHETIC_PRIVATE_turn","payload":{"workspace_revision":"SYNTHETIC_PRIVATE_A"}}
{"event_type":"turn.started","turn_id":"turn2","payload":{"workspace_revision":"SYNTHETIC_PRIVATE_B"}}
{"event_type":"model.exchange.started","payload":{"request_model":"ignored"}}
`

const exchange = `{"schema_version":1,"event_type":"model.exchange.finished","session_id":"SYNTHETIC_PRIVATE_session","operation_id":"op1","event_id":"ev1","turn_id":"SYNTHETIC_PRIVATE_turn","occurred_at":"2026-01-01T08:00:00.123456+08:00","payload":{"request_model":"req","response_model":"served","duration_ms":0,"usage":{"normalized":{"adapter_version":1,"input_total":100,"cache_read":70,"cache_creation":15,"output_total":12,"reasoning":7},"provider_reported":{"opaque":"SYNTHETIC_PRIVATE_content"}}}}`

func TestICodeTrajectory(t *testing.T) {
	f := newFixture(t, "icode")
	const path = "session/trajectory/events.jsonl"
	for _, ignored := range []string{"events.jsonl", "session/requests.jsonl", "session/sub_agents/sessions/a.jsonl", ".tombstones/old/trajectory/events.jsonl", "removed/trajectory/events.jsonl", "other/trajectory/ignored.jsonl"} {
		f.write(ignored, []byte("malformed\n"))
	}
	f.write(".tombstones/removed.intent", nil)
	f.write(path, []byte(start+exchange))
	if c := f.scan(false, nil); c.Inserted != 0 || c.Skipped != 0 {
		t.Fatal(c)
	}
	repeat := strings.Replace(exchange, "ev1", "ev2", 1)
	retry := strings.NewReplacer("op1", "op2", "SYNTHETIC_PRIVATE_turn", "turn2", "00.123456", "01.123456", `"response_model":"served"`, `"response_model":""`, `"cache_creation":15,`, "").Replace(exchange)
	f.write(path, []byte(start+exchange+"\n"+repeat+"\n"+retry+"\n"))
	if c := f.scan(false, nil); c.Inserted != 2 || c.Duplicates != 1 || c.Skipped != 0 {
		t.Fatal(c)
	}
	if c := f.scan(false, nil); c.Inserted != 0 || c.Duplicates != 0 {
		t.Fatal(c)
	}
	if c := f.scan(true, nil); c.Inserted != 0 || c.Duplicates != 3 {
		t.Fatal(c)
	}
	rows := f.rows()
	if len(rows) != 2 {
		t.Fatal(len(rows))
	}
	v := rows[1]
	if v.At != 1767225600123 || *v.Model != "served" || *v.Project != core.Key("icode-workspace", "SYNTHETIC_PRIVATE_A") || *v.Input != 15 || *v.Read != 70 || *v.Write != 15 || *v.Output != 12 || *v.InputTotal != 100 || *v.Total != 112 || *v.Latency != 0 {
		t.Fatal("incorrect request, project, duration or cache split")
	}
	v = rows[0]
	if *v.Model != "req" || *v.Project != core.Key("icode-workspace", "SYNTHETIC_PRIVATE_B") || v.Input != nil || v.Write != nil || *v.Total != 112 {
		t.Fatal("unknown cache write became zero or parallel project mixed")
	}
	f.assertPrivate()
}

func TestICodeUsageAndBoundaries(t *testing.T) {
	f := newFixture(t, "icode")
	eventOnly := strings.NewReplacer(`"operation_id":"op1",`, "", `"input_total":100`, `"input_total":0`, `"cache_read":70`, `"cache_read":0`, `"cache_creation":15`, `"cache_creation":0`, `"output_total":12`, `"output_total":0`, `"reasoning":7`, `"reasoning":0`).Replace(exchange)
	bad := []string{"{", `{"event_type":"trajectory.gap"}`, `{"event_type":"model.exchange.finished","session_id":"s","event_id":"e","occurred_at":"2026-01-01T00:00:00Z"}`,
		strings.Replace(exchange, `"input_total":100`, `"input_total":1`, 1),
		strings.Replace(exchange, `"cache_read":70`, `"cache_read":-1`, 1),
		strings.Replace(exchange, "2026-01-01", "bad", 1),
		strings.Replace(eventOnly, "ev1", "", 1)}
	f.write("a/trajectory/events.jsonl", []byte(strings.Join(bad, "\n")+"\n"+eventOnly+"\n"+strings.Replace(exchange, `"adapter_version":1`, `"adapter_version":2`, 1)+"\n"+exchange+"\n"))
	if c := f.scan(false, core.Code("UNSUPPORTED_SOURCE")); c.Inserted != 1 || c.Skipped != int64(len(bad)) || c.Issue == "" {
		t.Fatal(c)
	}
	if c := f.scan(false, core.Code("UNSUPPORTED_SOURCE")); c.Inserted != 0 || c.Duplicates != 0 {
		t.Fatal(c)
	}
	if rows := f.rows(); len(rows) != 1 || *rows[0].Total != 0 {
		t.Fatal("zero is known")
	}
}

func TestICodeSkipsUnreportedAndLegacyExchanges(t *testing.T) {
	f := newFixture(t, "icode")
	const name = "session/trajectory/events.jsonl"
	const end = `{"schema_version":1,"event_type":"model.exchange.finished","session_id":"s","operation_id":"op","occurred_at":"2026-01-01T00:00:00Z","payload":`
	skipped := []string{
		strings.Replace(exchange, `"schema_version":1`, `"schema_version":0`, 1),
		strings.Replace(exchange, `"adapter_version":1`, `"adapter_version":0`, 1),
		`{"event_type":"model.exchange.finished","payload":{"usage":{"provider_reported":{"tokens":999}}}}`,
		end + `{"outcome":"cancelled"}}`,
		end + `{"outcome":"error","usage":null}}`,
		end + `{"outcome":"success","usage":{"normalized":{"adapter_version":1,"normalization_unavailable":true}}}}`,
	}
	rows := strings.Join(skipped, "\n") + "\n"
	f.write(name, []byte(rows))
	if c := f.scan(false, nil); c.Issue != "" || c.Inserted != 0 || c.Skipped != int64(len(skipped)) {
		t.Fatal(c)
	}
	reported := strings.Replace(exchange, `"duration_ms":0`, `"duration_ms":0,"outcome":"error"`, 1)
	f.write(name, []byte(rows+reported+"\n"))
	if c := f.scan(false, nil); c.Issue != "" || c.Inserted != 1 || c.Skipped != 0 || *f.rows()[0].Total != 112 {
		t.Fatal("failed call with usage", c)
	}
	if c := f.scan(true, nil); c.Issue != "" || c.Inserted != 0 || c.Duplicates != 1 || c.Skipped != int64(len(skipped)) {
		t.Fatal(c)
	}
}

func TestICodePreservesCurrentWarnings(t *testing.T) {
	for _, tc := range []struct{ name, line, issue string }{
		{"gap", `{"schema_version":1,"event_type":"trajectory.gap"}`, "PARTIAL_USAGE"},
		{"unknown", `{"schema_version":1,"event_type":"model.exchange.finished","session_id":"s","operation_id":"op","occurred_at":"2026-01-01T00:00:00Z","payload":{"usage":{"normalized":{"adapter_version":1}}}}`, "PARTIAL_USAGE"},
		{"bad count", strings.Replace(exchange, `"input_total":100`, `"input_total":-1`, 1), "MALFORMED_RECORD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "icode")
			f.write("trajectory/events.jsonl", []byte(tc.line+"\n"+exchange+"\n"))
			if c := f.scan(false, nil); c.Issue != tc.issue || c.Skipped != 1 || c.Inserted != 1 {
				t.Fatal(c)
			}
		})
	}
}

func TestICodeSkipsOversizedNonUsageLine(t *testing.T) {
	f := newFixture(t, "icode")
	huge := `{"schema_version":1,"event_type":"tool.output","payload":{"blob":"` + strings.Repeat("a", (16<<20)+1024) + `"}}`
	f.write("s1/trajectory/events.jsonl", []byte(start+huge+"\n"+exchange+"\n"))
	if c := f.scan(false, nil); c.Inserted != 1 || c.Issue != "" {
		t.Fatalf("oversized non-usage event blocked scan: %+v", c)
	}
}
