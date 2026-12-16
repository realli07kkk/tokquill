// Package codex 从 rollout 读取逐响应记录或经校验的计数增量。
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
		ID            string
		Fork          *string   `json:"forked_from_id"`
		ForkBoundary  *uint64   `json:"forked_from_ordinal_exclusive"`
		HistoryBase   *struct{} `json:"history_base"`
		SubagentStart *uint64   `json:"subagent_history_start_ordinal"`
		CWD           string
		Model         string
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
	responsesOnly      bool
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
	if p.responsesOnly {
		a = append(a, "1")
	}
	return a
}
func (p *parser) Restore(v []string, read func(int64) ([]byte, error)) error {
	if len(v) == 0 {
		*p = parser{}
		return nil
	}
	p.responsesOnly = len(v) == 8 && v[7] == "1"
	if p.responsesOnly {
		v = v[:7]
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
		if x.ID == "" {
			return nil, "SKIPPED_METADATA", nil
		}
		id := core.Key(x.ID)
		if p.id != "" {
			// 上游以第一条会话头为准。重复的本线程头不重置基线，父线程头不覆盖项目。
			if id == p.id {
				return nil, "SKIPPED_METADATA", nil
			}
			p.responsesOnly = true
			return nil, "INHERITED_PREFIX", nil
		}
		if x.Fork != nil && *x.Fork == x.ID {
			return nil, "", core.Code("AMBIGUOUS_ID")
		}
		p.id = id
		inherited := x.HistoryBase != nil || x.ForkBoundary != nil || x.SubagentStart != nil
		p.responsesOnly = inherited || x.Fork != nil
		p.project = "0"
		if x.CWD != "" {
			p.project = core.Key(x.CWD)
		}
		// 旧分叉没有可靠的快照切点。保留线程身份，等待明确属于本线程的逐响应记录。
		if x.Fork != nil && !inherited {
			return nil, "INHERITED_PREFIX", nil
		}
	case "token_usage_record":
		return p.response(b)
	case "event_msg":
		if p.responsesOnly {
			return nil, "", nil
		}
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
		"inter_agent_communication", "inter_agent_communication_metadata", "dynamic_tools_updated",
		"retained_context", "security_risk_score", "realtime_item":
	default:
		return nil, "SKIPPED_METADATA", nil
	}
	return nil, "", nil
}

func (p *parser) response(b []byte) (*ingest.Sample, string, error) {
	var r struct {
		Timestamp string
		Payload   struct {
			Thread   string `json:"thread_id"`
			Response string `json:"response_id"`
			Model    string
			Usage    usage
		}
	}
	if json.Unmarshal(b, &r) != nil {
		return nil, "MALFORMED_RECORD", nil
	}
	x := r.Payload
	if x.Thread == "" || x.Response == "" {
		return nil, "SKIPPED_METADATA", nil
	}
	if core.Key(x.Thread) != p.id {
		return nil, "INHERITED_PREFIX", nil
	}
	// 写入端先持久化逐响应记录，再发布累计快照。后者可能跨批次、跨扫描到达。
	// 只取 usage，忽略 turn_token_usage、thread_token_usage 及随后的 token_count。
	p.responsesOnly = true
	model := x.Model
	if model == "" {
		model = p.model
	}
	return p.sample(core.Key("codex-response-v1", p.id, x.Response), r.Timestamp, model, x.Usage)
}

func (p *parser) count(timestamp string, info *tokenInfo) (*ingest.Sample, string, error) {
	// 旧快照若缺少完整的累计维度，不能拿它当成新格式的起点。
	if info.Total.Input == nil || info.Total.Read == nil || info.Total.Output == nil {
		return nil, "SKIPPED_METADATA", nil
	}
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
	key := core.Key("codex-v1", p.id, strconv.FormatInt(cur[0], 10), strconv.FormatInt(cur[3], 10))
	return p.sample(key, timestamp, p.model, info.Last)
}

func (p *parser) sample(key, timestamp, model string, u usage) (*ingest.Sample, string, error) {
	at, e := time.Parse(time.RFC3339Nano, timestamp)
	if e != nil || at.UnixMilli() < 0 {
		return nil, "MALFORMED_RECORD", nil
	}
	ev := &ingest.Sample{Event: core.Event{Key: key, At: at.UnixMilli(), InputTotal: u.Input, Read: u.Read, Write: u.Write, Output: u.Output}}
	if u.Input != nil && u.Read != nil && u.Write != nil {
		ev.Input = core.Ptr(*u.Input - *u.Read - *u.Write)
	}
	if p.project != "0" {
		ev.Project = core.Ptr(p.project)
	}
	if !core.Model(model) {
		return ev, "UNKNOWN_MODEL", nil
	}
	ev.Model = core.Ptr(model)
	return ev, "", nil
}
