// Package icode 只读取会话轨迹的请求终态，不读取消息、提示或原始网络日志。
package icode

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/ingest"
)

func Adapter() ingest.JSONL {
	return ingest.JSONL{
		Info:      core.Descriptor{ID: "builtin.icode", Version: "0.1.1", Identity: 1, State: 2, CompatibleState: 1},
		New:       func() ingest.Parser { return &parser{} },
		Select:    trajectory,
		SkipLarge: largeMetadata,
	}
}

// 仅在顶层确认 schema_version=1 且 event_type 属于无关轨迹事件时流式跳过超长行。
func largeMetadata(prefix []byte) bool {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(prefix, []byte("\xef\xbb\xbf"))))
	d.UseNumber()
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return false
	}
	versionOK := false
	eventType := ""
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return false
		}
		val, err := d.Token()
		if err != nil {
			return false
		}
		switch key {
		case "schema_version":
			num, ok := val.(json.Number)
			if !ok || num.String() != "1" {
				return false
			}
			versionOK = true
		case "event_type":
			kind, ok := val.(string)
			if !ok || kind == "" {
				return false
			}
			switch kind {
			case "session.started", "turn.started", "model.exchange.finished", "trajectory.gap":
				return false
			}
			eventType = kind
		default:
			if delim, nested := val.(json.Delim); nested {
				depth := 1
				for depth > 0 {
					t, err := d.Token()
					if err != nil {
						return false
					}
					if x, ok := t.(json.Delim); ok {
						switch x {
						case '{', '[':
							depth++
						case '}', ']':
							depth--
						}
					}
				}
				_ = delim
			}
		}
		if versionOK && eventType != "" {
			return true
		}
	}
	return false
}

func trajectory(root *os.Root, path string, dir bool) (bool, error) {
	if strings.HasPrefix(path, ".") {
		return false, nil
	}
	name, rest, nested := strings.Cut(path, "/")
	if !nested && dir {
		// Windows 上仍被占用的已删会话可能留在原处，以删除意图为准。
		_, err := root.Lstat(filepath.Join(".tombstones", name+".intent"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, core.Denied
		}
		return err != nil, nil
	}
	if dir {
		return rest == "trajectory", nil
	}
	return rest == "trajectory/events.jsonl" || path == "trajectory/events.jsonl", nil
}

type record struct {
	Version   *int   `json:"schema_version"`
	Type      string `json:"event_type"`
	ID        string `json:"event_id"`
	Session   string `json:"session_id"`
	Operation string `json:"operation_id"`
	Turn      string `json:"turn_id"`
	At        string `json:"occurred_at"`
	Payload   json.RawMessage
}

type payload struct {
	Workspace string `json:"workspace_fingerprint"`
	Revision  string `json:"workspace_revision"`
	Response  string `json:"response_model"`
	Request   string `json:"request_model"`
	Duration  *int64 `json:"duration_ms"`
	Usage     struct {
		Normalized *struct {
			Version     *int   `json:"adapter_version"`
			Unavailable bool   `json:"normalization_unavailable"`
			Input       *int64 `json:"input_total"`
			Read        *int64 `json:"cache_read"`
			Write       *int64 `json:"cache_creation"`
			Output      *int64 `json:"output_total"`
		}
	}
}

type parser struct {
	latest string
	turns  []string // 交替保存轮次摘要、工作区摘要。并行轮次不能共用最后一个项目。
}

func (p *parser) State() []string {
	if p.latest == "" {
		return nil
	}
	return append([]string{p.latest}, p.turns...)
}

func (p *parser) Restore(state []string, _ func(int64) ([]byte, error)) error {
	if len(state) == 0 {
		return nil
	}
	if len(state)%2 == 0 || len(state) > 63 {
		return core.Protocol
	}
	for _, v := range state {
		if !core.Digest(v) {
			return core.Protocol
		}
	}
	p.latest, p.turns = state[0], state[1:]
	return nil
}

func (p *parser) project(turn string) *string {
	if p.latest == "" {
		return nil
	}
	if turn != "" {
		id := core.Key(turn)
		for i := len(p.turns) - 2; i >= 0; i -= 2 {
			if p.turns[i] == id {
				return core.Ptr(p.turns[i+1])
			}
		}
	}
	return core.Ptr(p.latest)
}

func (p *parser) Line(b []byte, _ int64) (*ingest.Sample, string, error) {
	var r record
	if json.Unmarshal(b, &r) != nil {
		return nil, "MALFORMED_RECORD", nil
	}
	if r.Version != nil && *r.Version > 1 {
		return nil, "", core.Code("UNSUPPORTED_SOURCE")
	}
	if r.Type == "" || r.Version != nil && *r.Version < 1 {
		return nil, "SKIPPED_METADATA", nil
	}
	switch r.Type {
	case "trajectory.gap":
		return nil, "PARTIAL_USAGE", nil
	case "session.started", "turn.started", "model.exchange.finished":
		if len(r.Payload) == 0 {
			return nil, "SKIPPED_METADATA", nil
		}
	default:
		return nil, "", nil
	}
	var x payload
	if json.Unmarshal(r.Payload, &x) != nil {
		return nil, "MALFORMED_RECORD", nil
	}
	switch r.Type {
	case "session.started":
		if x.Workspace != "" {
			p.latest = core.Key("icode-workspace", x.Workspace)
		}
	case "turn.started":
		if x.Revision != "" {
			p.latest = core.Key("icode-workspace", x.Revision)
			if r.Turn != "" {
				// 游标预留一个文件边界和一个最新项目，最多保留 31 对。
				if len(p.turns) == 62 {
					p.turns = p.turns[2:]
				}
				p.turns = append(p.turns, core.Key(r.Turn), p.latest)
			}
		}
	case "model.exchange.finished":
		return p.exchange(r, x)
	}
	return nil, "", nil
}

func (p *parser) exchange(r record, x payload) (*ingest.Sample, string, error) {
	u := x.Usage.Normalized
	// 失败、取消等终态可能没有用量块。只取规范化计数，不从供应商原始字段猜值。
	if u == nil || u.Version != nil && *u.Version < 1 {
		return nil, "SKIPPED_METADATA", nil
	}
	if u.Version != nil && *u.Version > 1 {
		return nil, "", core.Code("UNSUPPORTED_SOURCE")
	}
	if u.Input == nil && u.Output == nil && u.Read == nil && u.Write == nil {
		if u.Unavailable || u.Version == nil {
			return nil, "SKIPPED_METADATA", nil
		}
		return nil, "PARTIAL_USAGE", nil
	}
	if r.Session == "" || r.Operation == "" && r.ID == "" {
		return nil, "AMBIGUOUS_ID", nil
	}
	at, err := time.Parse(time.RFC3339Nano, r.At)
	if err != nil || at.UnixMilli() < 0 {
		return nil, "MALFORMED_RECORD", nil
	}
	key := core.Key("icode-v1", r.Session, "operation", r.Operation)
	if r.Operation == "" {
		key = core.Key("icode-v1", r.Session, "event", r.ID)
	}
	ev := &ingest.Sample{Latency: x.Duration, Event: core.Event{
		Key: key, At: at.UnixMilli(), Project: p.project(r.Turn),
		InputTotal: u.Input, Read: u.Read, Write: u.Write, Output: u.Output,
	}}
	// 三种内置供应商解码器的输入合计已含缓存，输出合计已含推理。
	if u.Input != nil && u.Read != nil && u.Write != nil {
		ev.Input = core.Ptr(*u.Input - *u.Read - *u.Write)
	}
	for _, model := range []string{x.Response, x.Request} {
		if core.Model(model) {
			ev.Model = core.Ptr(model)
			return ev, "", nil
		}
	}
	return ev, "UNKNOWN_MODEL", nil
}
