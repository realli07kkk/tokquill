package builtin

import (
	"fmt"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/realli07kkk/tokquill/internal/core"
)

const dshHeader = `{"type":"session","version":4,"id":"SYNTHETIC_PRIVATE_id","isSeeded":false,"createdAt":1767225600000,"delegationDepth":0,"cwd":"/SYNTHETIC_PRIVATE_path"}` + "\n"
const dshMessage = `{"turn":1,"step":1,"message":{"source":{"model":"served","provider":"test"},"content":"SYNTHETIC_PRIVATE_message"},"usage":{"inputTokens":10,"cacheReadTokens":70,"cacheWriteTokens":20,"outputTokens":12,"reasoningTokens":7,"totalTokens":112},"stream":[{"type":"chunk","chunk":{"type":"usage","usage":{"inputTokens":4,"outputTokens":3}}}]}`
const dshAttempt = `{"turn":1,"step":1,"stream":[{"type":"chunk","chunk":{"type":"usage","usage":{"inputTokens":1,"outputTokens":1}}},{"type":"text-chunks","texts":["SYNTHETIC_PRIVATE_content"]},{"type":"chunk","chunk":{"type":"usage","usage":{"inputTokens":8,"cacheReadTokens":4,"outputTokens":5,"totalTokens":17}}}]}`

func dshLine(seq int, kind, data string) string {
	return fmt.Sprintf(`{"type":%q,"seq":%d,"time":%d,"data":%s}`+"\n", kind, seq, 1767225600000+seq, data)
}

func frames(t *testing.T, parts ...string) []byte {
	t.Helper()
	w, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithEncoderCRC(true))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	var out []byte
	for _, s := range parts {
		out = w.EncodeAll([]byte(s), out)
	}
	return out
}

func TestHarnessCompressedRetry(t *testing.T) {
	f := newFixture(t, "deepseek-harness")
	const file = "--project--/agent/session.v4.jsonl.zstd"
	f.write("--project--/agent/session.v3.jsonl.zstd", []byte("obsolete"))
	f.write("--project--/agent/session.v04.jsonl", []byte("noncanonical"))
	f.write("--project--/agent/session.v4.jsonl.pending", []byte("temp"))
	first := dshLine(0, "step/start", `{"turn":1,"step":1}`) + dshLine(1, "request/context", `{"model":"initial","provider":"test"}`) + dshLine(2, "assistant/attempt", dshAttempt)
	second := dshLine(3, "llm/retry-started", `{"turn":1,"step":1,"retryId":"chain","retry":1}`) + dshLine(4, "assistant/attempt", dshAttempt) +
		dshLine(5, "llm/retry-started", `{"turn":1,"step":1,"retryId":"chain","retry":2}`) + dshLine(6, "assistant/message", dshMessage) + dshLine(7, "step/end", `{"turn":1,"step":1}`)
	last := dshLine(8, "compaction/summary", `{"compactionId":"summary","model":"summary-model","shadowedTokenCount":999,"usage":{"inputTokens":2,"outputTokens":3,"totalTokens":5}}`)
	f.write(file, frames(t, dshHeader, first, second))
	if c := f.scan(false, nil); c.Inserted != 3 || c.Issue != "" {
		t.Fatal(c)
	}
	if c := f.scan(false, nil); c.Inserted != 0 || c.Duplicates != 0 {
		t.Fatal(c)
	}
	f.write(file, frames(t, dshHeader, first, second, last))
	if c := f.scan(false, nil); c.Inserted != 1 || c.Duplicates != 0 || c.Issue != "" {
		t.Fatal(c)
	}
	if c := f.scan(true, nil); c.Inserted != 0 || c.Duplicates != 4 {
		t.Fatal(c)
	}
	rows := f.rows()
	if len(rows) != 4 || *rows[0].Model != "summary-model" || *rows[0].Total != 5 {
		t.Fatal("summary")
	}
	v := rows[1]
	if *v.Model != "served" || *v.Input != 10 || *v.Read != 70 || *v.Write != 20 || *v.Output != 12 || *v.Total != 112 || *v.Project != core.Key("/SYNTHETIC_PRIVATE_path") {
		t.Fatal("message usage must win over stream")
	}
	for _, r := range rows[2:] {
		if *r.Model != "initial" || *r.Input != 8 || *r.Read != 4 || r.Write != nil || *r.InputTotal != 12 || *r.Total != 17 {
			t.Fatal("last attempted usage or missing bucket")
		}
	}
	f.assertPrivate()
}

func TestHarnessInheritAndMigrate(t *testing.T) {
	f := newFixture(t, "deepseek-harness")
	fork := strings.Replace(dshHeader, `"isSeeded":false`, `"isSeeded":true,"parentSession":"parent"`, 1) +
		dshLine(0, "assistant/message", dshMessage) + dshLine(1, "session/end-seed", `{"inherited":true}`) +
		dshLine(2, "assistant/message", dshMessage) + dshLine(3, "session/end-seed", `{"inherited":true}`) +
		dshLine(4, "request/header", `{"header":{"config":{"model":"requested"}}}`) + dshLine(5, "assistant/attempt", dshAttempt) + dshLine(6, "assistant/message", dshMessage) + dshLine(7, "session/end-seed", "{}")
	previous := strings.Replace(fork, `"version":4`, `"version":3`, 1)
	f.write("p/a/session.v3.jsonl", []byte(previous))
	if c := f.scan(false, nil); c.Inserted != 1 || c.Duplicates != 0 || c.Skipped != 0 {
		t.Fatal(c)
	}
	if *f.rows()[0].Total != 112 {
		t.Fatal("attempt not replaced by final message")
	}
	next := dshLine(8, "assistant/attempt", strings.Replace(dshAttempt, `"step":1`, `"step":2`, 1))
	f.write("p/a/session.v4.jsonl", []byte(fork+strings.TrimSpace(next)))
	if c := f.scan(false, nil); c.Inserted != 0 || c.Duplicates != 1 {
		t.Fatal(c)
	}
	f.write("p/a/session.v4.jsonl", []byte(fork+next))
	if c := f.scan(false, nil); c.Inserted != 1 || c.Duplicates != 0 {
		t.Fatal(c)
	}
	if *f.rows()[0].Model != "requested" {
		t.Fatal("missing request header")
	}
}

func TestHarnessProtectsBoundaries(t *testing.T) {
	full := dshHeader + dshLine(0, "assistant/message", dshMessage)
	badCRC := frames(t, full)
	badCRC[len(badCRC)-1] ^= 1
	for _, tc := range []struct {
		name, path string
		b          []byte
		want       core.Code
	}{
		{"checksum", "session.v4.jsonl.zstd", badCRC, "BAD_FORMAT"},
		{"sequence", "session.v4.jsonl", []byte(dshHeader + dshLine(2, "assistant/message", dshMessage)), "BAD_FORMAT"},
		{"identity", "session.v4.jsonl", []byte(strings.Replace(full, `"step":1`, `"step":null`, 1)), "AMBIGUOUS_ID"},
		{"missing cut", "session.v4.jsonl", []byte(strings.Replace(full, "false", "true", 1)), "AMBIGUOUS_ID"},
		{"extra cut", "session.v4.jsonl", []byte(full + dshLine(1, "session/end-seed", `{"inherited":true}`)), "AMBIGUOUS_ID"},
		{"version", "session.v2.jsonl", []byte(full), "BAD_FORMAT"},
		{"future", "session.v10.jsonl", []byte(full), "UNSUPPORTED_SOURCE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "deepseek-harness")
			f.write(tc.path, tc.b)
			if c := f.scan(false, tc.want); c.Inserted != 0 {
				t.Fatal(c)
			}
		})
	}
}

func TestHarnessGenerationAndUnknown(t *testing.T) {
	f := newFixture(t, "deepseek-harness")
	v0 := `{"type":"session","version":0,"id":"old","seedLength":1}` + "\n" + dshLine(0, "assistant/message", dshMessage) + dshLine(1, "request/context", `{"model":"m"}`) + dshLine(2, "assistant/chunk", `{"turn":2,"step":1,"chunk":{"type":"usage","usage":{"inputTokens":0,"outputTokens":0}}}`) + dshLine(3, "step/end", `{"turn":2,"step":1}`)
	f.write("legacy/session.jsonl", []byte(v0))
	if c := f.scan(false, nil); c.Inserted != 1 || c.Issue != "" {
		t.Fatal(c)
	}
	if row := f.rows()[0]; *row.Input != 0 || *row.Output != 0 || row.Total != nil || row.Read != nil {
		t.Fatal("zero/unknown")
	}
	f.write("new/session.v4.jsonl", []byte(dshHeader+dshLine(0, "assistant/message", strings.Replace(dshMessage, `"totalTokens":112`, `"totalTokens":115`, 1))))
	if c := f.scan(false, nil); c.Inserted != 0 || c.Issue != "MALFORMED_RECORD" {
		t.Fatal(c)
	}
	f.write("new/session.v4.jsonl.zstd", frames(t, dshHeader))
	f.scan(false, core.Code("AMBIGUOUS_ID"))
}

func TestHarnessTornFinalFrame(t *testing.T) {
	f := newFixture(t, "deepseek-harness")
	first := dshLine(0, "assistant/message", dshMessage)
	next := dshLine(1, "assistant/message", strings.Replace(dshMessage, `"step":1`, `"step":2`, 1))
	data := frames(t, dshHeader, first, next)
	const name = "--p--/child/session.v4.jsonl.zstd"
	f.write(name, frames(t, dshHeader, first))
	if c := f.scan(false, nil); c.Inserted != 1 {
		t.Fatal(c)
	}
	f.write(name, data[:len(data)-3])
	if c := f.scan(false, core.Code("BAD_FORMAT")); c.Inserted != 0 || len(f.rows()) != 1 {
		t.Fatal(c)
	}
	f.write(name, data)
	if c := f.scan(false, nil); c.Inserted != 1 || c.Duplicates != 0 || len(f.rows()) != 2 {
		t.Fatal(c)
	}
}
