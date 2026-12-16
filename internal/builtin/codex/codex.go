// Package codex 只识别 rollout 会话元数据、模型和已校验的计数增量。
package codex

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/ingest"
)

type usage struct {
	Input  *int64 `json:"input_tokens"`
	Read   *int64 `json:"cached_input_tokens"`
	Write  *int64 `json:"cache_write_input_tokens"`
	Output *int64 `json:"output_tokens"`
}
type snapshot [4]int64

func (u usage) values() (snapshot, bool) {
	if u.Input == nil || u.Read == nil || u.Output == nil {
		return snapshot{}, false
	}
	a := snapshot{*u.Input, *u.Read, 0, *u.Output}
	if u.Write != nil {
		a[2] = *u.Write
	}
	for _, x := range a {
		if x < 0 || x > core.Max {
			return a, false
		}
	}
	return a, a[1]+a[2] <= a[0]
}

type record struct {
	Type    string
	Payload struct {
		ID    string
		Fork  *string `json:"forked_from_id"`
		CWD   string
		Model string
	}
}
type tokenInfo struct {
	Total usage `json:"total_token_usage"`
	Last  usage `json:"last_token_usage"`
}
type parser struct {
	id, project, model string
	modelPos           int64
	prev               snapshot
}

func (p *parser) State() []string {
	// 文件前缀可能只有旧记录。允许确认前缀，但不为它编造会话或累计基线。
	if p.id == "" {
		return nil
	}
	a := []string{p.id, p.project, strconv.FormatInt(p.modelPos, 10)}
	for _, n := range p.prev {
		a = append(a, strconv.FormatInt(n, 10))
	}
	return a
}
func (p *parser) Restore(v []string, read func(int64) ([]byte, error)) error {
	if len(v) == 0 {
		*p = parser{}
		return nil
	}
	if len(v) != 7 || !core.Digest(v[0]) || !core.Digest(v[1]) && v[1] != "0" {
		return core.Protocol
	}
	p.id, p.project = v[0], v[1]
	for i, s := range v[2:] {
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil || n < 0 {
			return core.Protocol
		}
		if i == 0 {
			p.modelPos = n
		} else {
			p.prev[i-1] = n
		}
	}
	if p.modelPos > 0 {
		b, e := read(p.modelPos - 1)
		var r record
		if e != nil || json.Unmarshal(b, &r) != nil || r.Type != "turn_context" {
			return core.Protocol
		}
		p.model = r.Payload.Model
	}
	return nil
}
func (p *parser) Line(b []byte, pos int64) (*ingest.Sample, string, error) {
	var header struct{ Type string }
	if json.Unmarshal(b, &header) != nil {
		if p.id == "" {
			return nil, "", core.Code("BAD_FORMAT")
		}
		return nil, "MALFORMED_RECORD", nil
	}
	if p.id == "" && header.Type != "session_meta" {
		return nil, "SKIPPED_METADATA", nil
	}
	// 只在对应类型下解码用量字段。快照、通信等记录可以有完全不同的 payload。
	switch header.Type {
	case "session_meta", "turn_context":
		var r record
		if json.Unmarshal(b, &r) != nil {
			return nil, "MALFORMED_RECORD", nil
		}
		x := r.Payload
		if header.Type == "turn_context" {
			p.model = x.Model
			p.modelPos = pos + 1
			return nil, "", nil
		}
		if x.Fork != nil || p.id != "" {
			return nil, "", core.Code("AMBIGUOUS_ID")
		}
		if x.ID == "" {
			return nil, "SKIPPED_METADATA", nil
		}
		p.id = core.Key(x.ID)
		p.project = "0"
		if x.CWD != "" {
			p.project = core.Key(x.CWD)
		}
	case "event_msg":
		var event struct {
			Timestamp string
			Payload   struct {
				Type string
				Info json.RawMessage
			}
		}
		if json.Unmarshal(b, &event) != nil {
			return nil, "MALFORMED_RECORD", nil
		}
		if x := event.Payload; x.Type == "token_count" && len(x.Info) != 0 {
			var info *tokenInfo
			if json.Unmarshal(x.Info, &info) != nil {
				return nil, "MALFORMED_RECORD", nil
			}
			if info != nil {
				return p.count(event.Timestamp, info)
			}
		}
	case "response_item", "compacted", "commentary", "turn_metrics", "world_state",
		"inter_agent_communication", "inter_agent_communication_metadata":
	default:
		return nil, "SKIPPED_METADATA", nil
	}
	return nil, "", nil
}
func (p *parser) count(timestamp string, info *tokenInfo) (*ingest.Sample, string, error) {
	cur, ok := info.Total.values()
	if !ok {
		return nil, "", core.Code("BAD_FORMAT")
	}
	if cur == p.prev {
		return nil, "", nil
	}
	prev := p.prev
	p.prev = cur
	last, ok := info.Last.values()
	if !ok {
		return nil, "RESET_BASELINE", nil
	}
	// 累计与最近增量逐项一致才能排除重复快照、上下文填充和缺失前缀。
	for i, n := range cur {
		if n-prev[i] != last[i] {
			return nil, "RESET_BASELINE", nil
		}
	}
	at, e := time.Parse(time.RFC3339Nano, timestamp)
	if e != nil || at.UnixMilli() < 0 {
		return nil, "MALFORMED_RECORD", nil
	}
	key := core.Key("codex-v1", p.id, strconv.FormatInt(cur[0], 10), strconv.FormatInt(cur[3], 10))
	ev := &ingest.Sample{Event: core.Event{Key: key, At: at.UnixMilli(), InputTotal: info.Last.Input, Read: info.Last.Read, Write: info.Last.Write, Output: info.Last.Output}}
	if ev.Write != nil {
		ev.Input = core.Ptr(last[0] - last[1] - last[2])
	}
	if p.project != "0" {
		ev.Project = core.Ptr(p.project)
	}
	if !core.Model(p.model) {
		return ev, "UNKNOWN_MODEL", nil
	}
	ev.Model = core.Ptr(p.model)
	return ev, "", nil
}
