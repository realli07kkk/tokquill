package builtin

import (
	"strings"
	"testing"

	"github.com/realli07kkk/tokquill/internal/core"
)

const rollout = `{"type":"session_meta","payload":{"id":"SYNTHETIC_PRIVATE_thread","cwd":"SYNTHETIC_PRIVATE_work"}}
{"type":"turn_context","payload":{"model":"gpt-test"}}
{"type":"world_state","payload":{"full":true,"state":{"text":"SYNTHETIC_PRIVATE_content"}}}
{"type":"event_msg","timestamp":"2026-01-01T00:00:00Z","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10,"cached_input_tokens":3,"cache_write_input_tokens":2,"output_tokens":2},"last_token_usage":{"input_tokens":10,"cached_input_tokens":3,"cache_write_input_tokens":2,"output_tokens":2}}}}
`

func TestCodexMixedGenerations(t *testing.T) {
	f := newFixture(t, "codex")
	const name = "year/month/day/rollout-test.jsonl"
	const prefix = `{"type":"old","payload":{"id":123}}` + "\n"
	f.write(name, []byte(prefix))
	if c := f.scan(false, nil); c.Issue != "" || c.Inserted != 0 || c.Skipped != 1 {
		t.Fatal(c)
	}
	f.write(name, []byte(prefix+rollout+prefix))
	if c := f.scan(false, nil); c.Issue != "" || c.Inserted != 1 || c.Skipped != 1 {
		t.Fatal(c)
	}
	if c := f.scan(false, nil); c.Issue != "" || c.Inserted+c.Duplicates+c.Skipped != 0 {
		t.Fatal(c)
	}
	if c := f.scan(true, nil); c.Issue != "" || c.Duplicates != 1 || c.Skipped != 2 {
		t.Fatal(c)
	}
	rows := f.rows()
	if len(rows) != 1 || *rows[0].Total != 12 || *rows[0].Input != 5 || *rows[0].Model != "gpt-test" {
		t.Fatal("unexpected token split or model")
	}
	f.assertPrivate()
}

func TestCodexCompressedRollout(t *testing.T) {
	f := newFixture(t, "codex")
	const name = "day/rollout-cold.jsonl"
	f.write(name+".zst", frames(t, rollout))
	if c := f.scan(false, nil); c.Issue != "" || c.Inserted != 1 || c.Skipped != 0 {
		t.Fatal(c)
	}
	if c := f.scan(false, nil); c.Issue != "" || c.Inserted+c.Duplicates+c.Skipped != 0 {
		t.Fatal(c)
	}
	f.write(name, []byte(rollout))
	f.write(name+".zst", []byte("invalid"))
	if c := f.scan(false, nil); c.Issue != "" || c.Inserted != 0 || c.Duplicates != 1 {
		t.Fatal("plain file should win", c)
	}
	bad := frames(t, strings.ReplaceAll(rollout, "thread", "other"))
	bad[len(bad)-1] ^= 1
	f.write("day/rollout-broken.jsonl.zst", bad)
	if c := f.scan(false, core.Code("BAD_FORMAT")); c.Inserted != 0 || len(f.rows()) != 1 {
		t.Fatal("bad checksum should not publish a request", c)
	}
	f.assertPrivate()
}
