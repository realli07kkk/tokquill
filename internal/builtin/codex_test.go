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

const usageRecord = `{"timestamp":"2026-01-01T00:00:01Z","ordinal":7,"type":"token_usage_record","payload":{"thread_id":"SYNTHETIC_PRIVATE_thread","session_id":"root","turn_id":"turn","root_turn_id":"root-turn","response_id":"SYNTHETIC_PRIVATE_response","model":"served","usage":{"input_tokens":10,"cached_input_tokens":3,"cache_write_input_tokens":2,"output_tokens":2,"reasoning_output_tokens":1,"total_tokens":12},"turn_token_usage":{"input_tokens":300},"thread_token_usage":{"input_tokens":500}}}
`

func TestCodexResponseAndSnapshot(t *testing.T) {
	f := newFixture(t, "codex")
	header, snapshot, _ := strings.Cut(rollout, `{"type":"event_msg"`)
	snapshot = `{"type":"event_msg"` + snapshot
	const name = "day/rollout-desktop.jsonl"
	f.write(name, []byte(header+usageRecord))
	if c := f.scan(false, nil); c.Inserted != 1 || c.Issue != "" {
		t.Fatal("response without a snapshot", c)
	}
	// 计数事件可以晚于响应记录落盘。重启后也只采集一次。
	f.write(name, []byte(header+usageRecord+snapshot))
	if c := f.scan(false, nil); c.Inserted+c.Duplicates != 0 || c.Issue != "" {
		t.Fatal("counted both representations", c)
	}
	next := strings.NewReplacer("PRIVATE_response", "PRIVATE_retry", `"model":"served",`, "", "00:00:01", "00:00:02").Replace(usageRecord)
	data := header + usageRecord + snapshot + next + snapshot
	f.write(name, []byte(data))
	if c := f.scan(false, nil); c.Inserted != 1 || c.Issue != "" {
		t.Fatal("retry with identical counters", c)
	}
	if c := f.scan(true, nil); c.Inserted != 0 || c.Duplicates != 2 || c.Issue != "" {
		t.Fatal(c)
	}
	rows := f.rows()
	if len(rows) != 2 || *rows[0].Model != "gpt-test" || *rows[1].Model != "served" || *rows[1].Input != 5 || *rows[1].Total != 12 || *rows[0].Total != 12 {
		t.Fatal("model fallback or response totals")
	}
	f.assertPrivate()
}

func TestCodexInheritedRecords(t *testing.T) {
	f := newFixture(t, "codex")
	parent := strings.Replace(usageRecord, "PRIVATE_thread", "PRIVATE_parent", 1)
	header := strings.Replace(rollout, `"cwd":`, `"forked_from_id":"parent","forked_from_ordinal_exclusive":4,"cwd":`, 1)
	f.write("rollout-child.jsonl.zst", frames(t, header+parent+usageRecord))
	if c := f.scan(false, nil); c.Inserted != 1 || c.Skipped != 1 || c.Issue != "" || *f.rows()[0].Model != "served" {
		t.Fatal("inherited snapshot or foreign response", c)
	}
}

func TestCodexEmbeddedHeaders(t *testing.T) {
	for _, fork := range []bool{false, true} {
		f := newFixture(t, "codex")
		const file = "rollout-local.jsonl"
		child := `{"type":"session_meta","payload":{"id":"SYNTHETIC_PRIVATE_thread","cwd":"child"}}` + "\n"
		if fork {
			child = strings.Replace(child, `"cwd"`, `"forked_from_id":"parent","cwd"`, 1)
		}
		parent := strings.ReplaceAll(rollout, "SYNTHETIC_PRIVATE_thread", "parent")
		// 旧分叉会把一个或多个父会话头连同快照写入子文件。
		f.write(file, []byte(child+parent))
		if c := f.scan(false, nil); c.Issue != "" || c.Inserted != 0 || c.Skipped == 0 {
			t.Fatal("inherited usage", c)
		}
		other := strings.Replace(usageRecord, "SYNTHETIC_PRIVATE_thread", "parent", 1)
		f.write(file, []byte(child+parent+parent+other+usageRecord))
		if c := f.scan(false, nil); c.Issue != "" || c.Inserted != 1 || c.Duplicates != 0 {
			t.Fatal("canonical thread lost after resume", c)
		}
		rows := f.rows()
		if len(rows) != 1 || *rows[0].Project != core.Key("child") || *rows[0].Model != "served" || *rows[0].Total != 12 {
			t.Fatal("foreign project or duplicated usage")
		}
		if c := f.scan(true, nil); c.Issue != "" || c.Inserted != 0 || c.Duplicates != 1 {
			t.Fatal("replayed inherited usage", c)
		}
	}
}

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

func TestCodexLargeNonUsage(t *testing.T) {
	header, _, _ := strings.Cut(rollout, `{"type":"event_msg"`)
	body := strings.Repeat("字", (16<<20)/3+4096)
	content := `{"timestamp":"2026-01-01T00:00:00Z","ordinal":3,"type":"response_item","payload":{"type":"message","text":"` + body + `"}}`
	f := newFixture(t, "codex")
	f.write("rollout-large.jsonl", []byte(header+content))
	if c := f.scan(false, nil); c.Issue != "" || c.Inserted != 0 {
		t.Fatal("unfinished line", c)
	}
	f.write("rollout-large.jsonl", []byte(header+content+"\n"+usageRecord))
	if c := f.scan(false, nil); c.Issue != "" || c.Inserted != 1 {
		t.Fatal("after message", c)
	}
	if c := f.scan(false, nil); c.Issue != "" || c.Inserted+c.Duplicates != 0 {
		t.Fatal("wrong cursor", c)
	}
	f.assertPrivate()
	z := newFixture(t, "codex")
	z.write("rollout-images.jsonl.zst", frames(t, header, `{"type":"event_msg","payload":{"type":"user_message","image":"`+body+`"}}`+"\n", usageRecord))
	if c := z.scan(false, nil); c.Issue != "" || c.Inserted != 1 {
		t.Fatal("after compressed message", c)
	}
}

func TestCodexLargeUsageStillLimited(t *testing.T) {
	f := newFixture(t, "codex")
	h := `{"type":"event_msg","payload":{"type":"token_count","info":{"item":{"type":"response_item"},"text":"`
	line := h + strings.Repeat("x", 16<<20) + `"}}}` + "\n"
	f.write("rollout-large.jsonl", []byte(rollout+line+usageRecord))
	if c := f.scan(false, core.Code("RESOURCE_LIMIT")); c.Inserted != 1 {
		t.Fatal("lost confirmed prefix", c)
	}
	if c := f.scan(false, core.Code("RESOURCE_LIMIT")); c.Inserted+c.Duplicates != 0 {
		t.Fatal("failed to stop at unsafe line", c)
	}
}
