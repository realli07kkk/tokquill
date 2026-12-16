package codex

import (
	"fmt"
	"github.com/realli07kkk/tokquill/internal/core"
	"testing"
)

const meta = `{"type":"session_meta","payload":{"id":"a","cwd":"hidden","instructions":"SECRET"}}`
const turn = `{"type":"turn_context","payload":{"model":"gpt-test"}}`

func count(n, l int) []byte {
	return []byte(fmt.Sprintf(`{"timestamp":"2025-01-01T00:00:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"cached_input_tokens":%d,"output_tokens":%d},"last_token_usage":{"input_tokens":%d,"cached_input_tokens":%d,"output_tokens":%d,"reasoning_output_tokens":1}}}}`, 10*n, 3*n, 2*n, 10*l, 3*l, 2*l))
}
func TestRollout(t *testing.T) {
	p := &parser{}
	p.Line([]byte(meta), 0)
	p.Line([]byte(turn), 100)
	v, _, e := p.Line(count(1, 1), 200)
	if e != nil || v == nil || v.Write != nil || v.Input != nil || *v.InputTotal != 10 || *v.Read != 3 || *v.Output != 2 || *v.Project != core.Key("hidden") {
		t.Fatal(e, v)
	}
	fresh := &parser{}
	if e = fresh.Restore(p.State(), func(i int64) ([]byte, error) {
		if i != 100 {
			t.Fatal(i)
		}
		return []byte(turn), nil
	}); e != nil {
		t.Fatal(e)
	}
	if x, _, _ := fresh.Line(count(1, 1), 300); x != nil {
		t.Fatal("repeat")
	}
	x, _, _ := fresh.Line(count(2, 1), 400)
	if x == nil || *x.Model != "gpt-test" || x.Key == v.Key {
		t.Fatal(x)
	}
	for _, n := range []int{5, 1} {
		if x, d, _ := fresh.Line(count(n, 1), 500); x != nil || d != "RESET_BASELINE" {
			t.Fatal(n)
		}
	}
	fork := &parser{}
	if v, code, err := fork.Line([]byte(`{"type":"session_meta","payload":{"id":"b","forked_from_id":"a"}}`), 0); err != nil || v != nil || code != "INHERITED_PREFIX" {
		t.Fatal("fork without an ordinal", code, err)
	}
	if v, _, err := fork.Line(count(1, 1), 100); err != nil || v != nil {
		t.Fatal("counted unverifiable fork snapshot", err)
	}
	after := &parser{}
	if err := after.Restore(fork.State(), nil); err != nil {
		t.Fatal(err)
	}
	if v, _, err := after.Line(count(1, 1), 200); err != nil || v != nil {
		t.Fatal("counted unverifiable fork snapshot after resume", err)
	}
}

func TestSkipUnrelatedRecords(t *testing.T) {
	p := &parser{}
	for _, line := range []string{`{"type":"legacy","payload":"ignored"}`, string(count(1, 1)), `{"type":"session_meta","payload":{}}`} {
		if v, code, err := p.Line([]byte(line), 0); err != nil || v != nil || code != "SKIPPED_METADATA" {
			t.Fatal("record before header", code, err)
		}
	}
	resumed := &parser{}
	if err := resumed.Restore(p.State(), nil); err != nil {
		t.Fatal("checkpoint without a header", err)
	}
	for _, line := range []string{meta, turn, `{"type":"world_state","payload":{"full":true,"state":{}}}`,
		`{"type":"inter_agent_communication","payload":{}}`, `{"type":"inter_agent_communication_metadata","payload":{}}`,
		`{"type":"response_item","payload":{"id":7}}`, `{"type":"event_msg","payload":{"type":"other","info":"other"}}`} {
		if v, code, err := resumed.Line([]byte(line), 0); err != nil || v != nil || code != "" {
			t.Fatal("unexpected metadata diagnostic", code, err)
		}
	}
	if v, code, err := resumed.Line(count(1, 1), 0); err != nil || v == nil || code != "" || *v.InputTotal != 10 {
		t.Fatal("prefix contaminated the first increment", code, err)
	}
	if v, code, err := resumed.Line([]byte(`{"type":"other","payload":[1]}`), 0); err != nil || v != nil || code != "SKIPPED_METADATA" {
		t.Fatal("unrelated record", code, err)
	}
	if v, code, err := resumed.Line([]byte(`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":100}}}}`), 0); err != nil || v != nil || code != "SKIPPED_METADATA" {
		t.Fatal("legacy totals", code, err)
	}
	if v, code, err := resumed.Line(count(2, 1), 0); err != nil || v == nil || code != "" || *v.Output != 2 {
		t.Fatal("metadata interrupted the next increment", code, err)
	}
}

func TestStillRejectsUnsafeCounts(t *testing.T) {
	p := &parser{}
	if _, _, err := p.Line([]byte("{"), 0); err != core.Code("BAD_FORMAT") {
		t.Fatal("broken file header", err)
	}
	p.Line([]byte(meta), 0)
	if _, code, err := p.Line([]byte("{"), 0); err != nil || code != "MALFORMED_RECORD" {
		t.Fatal("broken record", code, err)
	}
	if _, _, err := (&parser{}).Line([]byte(`{"type":"session_meta","payload":{"id":"a","forked_from_id":"a"}}`), 0); err != core.Code("AMBIGUOUS_ID") {
		t.Fatal("self-referencing fork", err)
	}
	if _, _, err := p.Line([]byte(`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":-1,"cached_input_tokens":0,"output_tokens":1}}}}`), 0); err != core.Code("BAD_FORMAT") {
		t.Fatal("invalid counter", err)
	}
}

func TestRepeatedHeaderRetainsBaseline(t *testing.T) {
	p := &parser{}
	p.Line([]byte(meta), 0)
	p.Line([]byte(turn), 100)
	if v, code, err := p.Line(count(1, 1), 200); v == nil || err != nil || code != "" {
		t.Fatal(code, err)
	}
	if v, code, err := p.Line([]byte(meta), 300); err != nil || code != "SKIPPED_METADATA" || v != nil {
		t.Fatal(code, err)
	}
	if v, code, err := p.Line(count(1, 1), 400); err != nil || code != "" || v != nil {
		t.Fatal("duplicate", code, err)
	}
	if v, code, err := p.Line(count(2, 1), 500); err != nil || code != "" || v == nil || *v.Project != core.Key("hidden") {
		t.Fatal("lost baseline", code, err)
	}
}

func TestLargeMetadataPrefix(t *testing.T) {
	for _, line := range []string{meta, turn, string(count(1, 1)), `{"type":"token_usage_record","payload":{"type":"response_item"}}`,
		`{"type":"event_msg","payload":{"text":"response_item"}}`, `{"payload":{"type":"response_item"},"type":"event_msg"}`, `{"type":"unknown"}`} {
		if largeMetadata([]byte(line)) {
			t.Fatal("unverified or state-bearing prefix")
		}
	}
	for _, line := range []string{`{"type":"response_item",`, `{"timestamp":"t","ordinal":8,"type":"event_msg","payload":{"type":"item_completed",`} {
		if !largeMetadata([]byte(line)) {
			t.Fatal("known unrelated prefix")
		}
	}
}
