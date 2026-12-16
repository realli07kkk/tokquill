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
	if _, _, e = (&parser{}).Line([]byte(`{"type":"session_meta","payload":{"id":"b","forked_from_id":"a"}}`), 0); e == nil {
		t.Fatal("fork")
	}
}
