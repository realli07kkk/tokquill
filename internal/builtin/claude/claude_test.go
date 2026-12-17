package claude

import (
	"encoding/json"
	"github.com/realli07kkk/tokquill/internal/core"
	"strings"
	"testing"
)

const response = `{"type":"assistant","requestId":"r1","timestamp":"2025-01-01T08:00:00+08:00","cwd":"/hidden","message":{"role":"assistant","id":"m1","model":"claude-test","stop_reason":"end_turn","usage":{"input_tokens":10,"cache_read_input_tokens":70,"cache_creation_input_tokens":20,"output_tokens":12},"content":"SECRET"}}`

func TestTerminal(t *testing.T) {
	p := parser{}
	v, _, e := p.Line([]byte(response), 0)
	if e != nil || v == nil {
		t.Fatal(e)
	}
	if ok, e := v.Normalize(); !ok || e != nil || *v.InputTotal != 100 || v.At != 1735689600000 || *v.Project != core.Key("/hidden") {
		t.Fatal(v)
	}
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "SECRET") || strings.Contains(string(b), "hidden") {
		t.Fatal("leak")
	}
	again, _, _ := p.Line([]byte(response), 500)
	if v.Key != again.Key {
		t.Fatal("same response")
	}
	retry, _, _ := p.Line([]byte(strings.Replace(response, "r1", "r2", 1)), 600)
	if v.Key == retry.Key {
		t.Fatal("retry")
	}
	for _, s := range []string{strings.Replace(response, `"end_turn"`, "null", 1), strings.Replace(response, "r1", "", 1), `{"type":"user","message":"ignored"}`} {
		if x, _, _ := p.Line([]byte(s), 0); x != nil {
			t.Fatal("non terminal")
		}
	}
}

func TestSkipIncompatibleResponses(t *testing.T) {
	for _, pair := range [][2]string{
		{`"requestId":"r1",`, ""}, {`"id":"m1",`, ""}, {`"role":"assistant"`, `"role":"user"`},
		{`"end_turn"`, "null"}, {`"end_turn"`, `"old_finish"`}, {`"usage"`, `"old_usage"`},
		{`"type":"assistant"`, `"type":"old_record"`},
	} {
		line := strings.Replace(response, pair[0], pair[1], 1)
		if v, code, err := (parser{}).Line([]byte(line), 0); err != nil || v != nil || code != "SKIPPED_METADATA" {
			t.Errorf("incompatible %s: %q, %v", pair[0], code, err)
		}
	}
	for _, line := range []string{"{", strings.Replace(response, "2025-01-01", "bad", 1), strings.Replace(response, `"input_tokens":10`, `"input_tokens":"invalid"`, 1)} {
		if v, code, err := (parser{}).Line([]byte(line), 0); err != nil || v != nil || code != "MALFORMED_RECORD" {
			t.Fatal("damaged response", code, err)
		}
	}
}

func TestLargeMetadataSkip(t *testing.T) {
	if !largeMetadata([]byte(`{"uuid":"u1","isSidechain":false,"nested":{"a":[1,2]},"type":"user","message":"` + strings.Repeat("x", 3000))) {
		t.Fatal("expected large user record to be skipped")
	}
	if largeMetadata([]byte(`{"uuid":"u1","type":"assistant","message":"` + strings.Repeat("x", 3000))) {
		t.Fatal("must not skip assistant record")
	}
	if largeMetadata([]byte(`{"uuid":"u1","type":"future_type","message":"` + strings.Repeat("x", 3000))) {
		t.Fatal("must not skip unknown record type")
	}
}
