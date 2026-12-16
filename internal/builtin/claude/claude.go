// Package claude 仅对有明确终态和响应身份的 assistant 消息计数。
package claude

import (
	"encoding/json"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/ingest"
	"time"
)

func Adapter() ingest.JSONL {
	return ingest.JSONL{Info: core.Descriptor{ID: "builtin.claude-code", Version: "0.1.0", Identity: 1, State: 1}, New: func() ingest.Parser { return parser{} }}
}

type parser struct{}

func (parser) Restore(s []string, _ func(int64) ([]byte, error)) error {
	if len(s) != 0 {
		return core.Protocol
	}
	return nil
}
func (parser) State() []string { return nil }

type record struct {
	Type      string
	Timestamp string
	CWD       string
	Request   string `json:"requestId"`
	Message   struct {
		ID    string
		Model string
		Role  string
		Stop  string `json:"stop_reason"`
		Usage *struct {
			Input  *int64 `json:"input_tokens"`
			Read   *int64 `json:"cache_read_input_tokens"`
			Write  *int64 `json:"cache_creation_input_tokens"`
			Output *int64 `json:"output_tokens"`
		}
	}
}

func (parser) Line(b []byte, _ int64) (*ingest.Sample, string, error) {
	var header struct{ Type string }
	if json.Unmarshal(b, &header) != nil {
		return nil, "MALFORMED_RECORD", nil
	}
	switch header.Type {
	case "assistant":
	case "user", "summary", "progress", "system", "queue-operation", "file-history-snapshot", "last-prompt", "permission-mode", "custom-title", "agent-name", "agent-color", "pr-link", "attachment", "attribution-snapshot", "mode", "ai-title", "worktree-state", "tag":
		return nil, "", nil
	default:
		return nil, "", core.Code("UNSUPPORTED_SOURCE")
	}
	var r record
	if json.Unmarshal(b, &r) != nil {
		return nil, "MALFORMED_RECORD", nil
	}
	m := r.Message
	u := m.Usage
	if u == nil {
		return nil, "PARTIAL_USAGE", nil
	}
	if m.Role != "assistant" || m.ID == "" || r.Request == "" {
		return nil, "AMBIGUOUS_ID", nil
	}
	switch m.Stop {
	case "end_turn", "max_tokens", "stop_sequence", "tool_use", "pause_turn", "refusal", "model_context_window_exceeded":
	case "":
		return nil, "PARTIAL_USAGE", nil
	default:
		return nil, "", core.Code("UNSUPPORTED_SOURCE")
	}
	at, e := time.Parse(time.RFC3339Nano, r.Timestamp)
	if e != nil || at.UnixMilli() < 0 {
		return nil, "MALFORMED_RECORD", nil
	}
	ev := &ingest.Sample{Event: core.Event{Key: core.Key("claude-v1", r.Request, m.ID), At: at.UnixMilli(), Input: u.Input, Read: u.Read, Write: u.Write, Output: u.Output}}
	if r.CWD != "" {
		ev.Project = core.Ptr(core.Key(r.CWD))
	}
	if !core.Model(m.Model) {
		return ev, "UNKNOWN_MODEL", nil
	}
	ev.Model = &m.Model
	return ev, "", nil
}
