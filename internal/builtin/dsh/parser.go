package dsh

import (
	"encoding/json"
	"strconv"

	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/ingest"
)

type usage struct {
	Input     *int64 `json:"inputTokens"`
	Read      *int64 `json:"cacheReadTokens"`
	Write     *int64 `json:"cacheWriteTokens"`
	Output    *int64 `json:"outputTokens"`
	Total     *int64 `json:"totalTokens"`
	Reasoning *int64 `json:"reasoningTokens"`
}

type chunk struct {
	Type  string
	Usage *usage
}

type data struct {
	Turn, Step, Retry     *int64
	RetryID, CompactionID string
	Inherited             bool
	Header                struct{ Config struct{ Model string } }
	Model                 string
	Message               struct{ Source struct{ Model string } }
	Usage                 *usage
	Chunk                 chunk
	Stream                []struct {
		Type  string
		Chunk chunk
	}
}

type result struct {
	sample *ingest.Sample
	issue  string
}

type parser struct {
	version          int
	session          string
	project          *string
	seeded, cut      bool
	seedLength, next int64
	model            string
	step, retry      string
	last             int
	legacy           *usage
	legacyTime       int64
	results          []result
}

func (p *parser) header(b []byte) error {
	var h struct {
		Type, ID, CWD string
		Version       *int
		IsSeeded      *bool
		SeedLength    *int64
	}
	if json.Unmarshal(b, &h) != nil || h.Type != "session" || h.ID == "" || h.Version == nil || *h.Version != p.version {
		return core.Code("BAD_FORMAT")
	}
	if p.version >= 2 {
		if h.IsSeeded == nil || h.SeedLength != nil {
			return core.Code("AMBIGUOUS_ID")
		}
		p.seeded = *h.IsSeeded
	} else if h.SeedLength != nil {
		if *h.SeedLength < 0 || *h.SeedLength > core.Max {
			return core.Code("BAD_FORMAT")
		}
		p.seedLength = *h.SeedLength
	}
	p.session = core.Key(h.ID)
	if h.CWD != "" {
		p.project = core.Ptr(core.Key(h.CWD))
	}
	p.last = -1
	return nil
}

func (p *parser) line(b []byte) error {
	if p.session == "" {
		return p.header(b)
	}
	if len(p.results) >= 100000 {
		return core.Code("RESOURCE_LIMIT")
	}
	var r struct {
		Type      string
		Seq, Time *int64
		Data      json.RawMessage
	}
	if json.Unmarshal(b, &r) != nil || r.Type == "" || r.Type == "session" {
		return core.Code("BAD_FORMAT")
	}
	if p.version < 2 && (r.Type == "text-chunks" || r.Type == "reasoning-chunks" || r.Type == "tool-call-chunks") {
		// 旧版的连续文本增量不含用量，继承范围由逻辑 seq 判定。
		return nil
	}
	if r.Seq == nil || *r.Seq < 0 || *r.Seq > core.Max || r.Time == nil || *r.Time < 0 || *r.Time > 253402300799999 {
		return core.Code("BAD_FORMAT")
	}
	if p.version >= 2 && *r.Seq != p.next || *r.Seq < p.next {
		return core.Code("BAD_FORMAT")
	}
	p.next = *r.Seq + 1
	switch r.Type {
	case "session/end-seed", "request/header", "request/context", "assistant/message", "assistant/attempt", "llm/retry-started", "compaction/summary":
	case "assistant/chunk", "llm/retry", "step/end":
		if p.version >= 2 {
			return nil
		}
	default:
		return nil
	}
	var d data
	if json.Unmarshal(r.Data, &d) != nil {
		return core.Code("BAD_FORMAT")
	}
	switch r.Type {
	case "session/end-seed":
		if d.Inherited {
			if !p.seeded {
				return core.Code("AMBIGUOUS_ID")
			}
			// 嵌套分叉会复制祖先的标记，只有最后一个带 inherited 的边界有效。
			p.cut = true
			p.results = nil
			p.step, p.retry, p.last = "", "", -1
		}
		return nil
	case "request/header":
		p.model = d.Header.Config.Model
		return nil
	case "request/context":
		p.model = d.Model
		return nil
	}
	if *r.Seq < p.seedLength {
		return nil
	}
	if r.Type == "compaction/summary" {
		if d.CompactionID == "" {
			return core.Code("AMBIGUOUS_ID")
		}
		key := core.Key("dsh-v1", p.session, "compaction", d.CompactionID)
		p.results = append(p.results, p.request(key, *r.Time, d.Model, d.Usage))
		return nil
	}
	if d.Turn == nil || d.Step == nil || *d.Turn < 0 || *d.Step < 0 || *d.Turn > core.Max || *d.Step > core.Max {
		return core.Code("AMBIGUOUS_ID")
	}
	step := core.Key(strconv.FormatInt(*d.Turn, 10), strconv.FormatInt(*d.Step, 10))
	if step != p.step {
		p.step, p.retry, p.last, p.legacy = step, "", -1, nil
	}
	switch r.Type {
	case "llm/retry-started":
		if d.RetryID == "" || d.Retry == nil || *d.Retry < 1 || *d.Retry > core.Max {
			return core.Code("AMBIGUOUS_ID")
		}
		// 同一条重试链复用 retryId，每次真正发起的重试另有递增序号。
		p.retry, p.last, p.legacy = core.Key(d.RetryID, strconv.FormatInt(*d.Retry, 10)), -1, nil
		return nil
	case "assistant/chunk":
		if d.Chunk.Type == "usage" {
			p.legacy, p.legacyTime = d.Chunk.Usage, *r.Time
		}
		return nil
	case "llm/retry", "step/end":
		if p.legacy != nil {
			p.settle(p.legacyTime, p.model, p.legacy)
		}
		return nil
	}
	model, u := p.model, p.legacy
	if r.Type == "assistant/message" && d.Message.Source.Model != "" {
		model = d.Message.Source.Model
	}
	// 消息的直接用量优先，否则只取流内最后一次 usage，不累计流式快照。
	if r.Type == "assistant/message" && d.Usage != nil {
		u = d.Usage
	} else {
		for _, v := range d.Stream {
			if v.Type == "chunk" && v.Chunk.Type == "usage" {
				u = v.Chunk.Usage
			}
		}
	}
	p.settle(*r.Time, model, u)
	return nil
}

func (p *parser) settle(at int64, model string, u *usage) {
	p.legacy = nil
	key := core.Key("dsh-v1", p.session, "step", p.step, p.retry)
	item := p.request(key, at, model, u)
	if p.last >= 0 {
		// 同一轮次、步骤和尝试只保留一次结算。重试开始时才打开新位置。
		if u != nil {
			p.results[p.last] = item
		}
		return
	}
	p.last = len(p.results)
	p.results = append(p.results, item)
}

func (p *parser) request(key string, at int64, model string, u *usage) result {
	if u == nil {
		return result{issue: "PARTIAL_USAGE"}
	}
	if u.Reasoning != nil && (*u.Reasoning < 0 || *u.Reasoning > core.Max || u.Output != nil && *u.Reasoning > *u.Output) {
		return result{issue: "MALFORMED_RECORD"}
	}
	ev := &ingest.Sample{Event: core.Event{Key: key, At: at, Model: core.Ptr(model), Project: p.project, Input: u.Input, Read: u.Read, Write: u.Write, Output: u.Output}}
	// Harness 的普通输入与两种缓存互斥。明确的总量减去输出可得到输入合计，
	// 但不能据此把未报告的缓存分项补成零。
	if u.Total != nil {
		if *u.Total < 0 || *u.Total > core.Max {
			return result{issue: "MALFORMED_RECORD"}
		}
		if u.Output != nil {
			ev.InputTotal = core.Ptr(*u.Total - *u.Output)
		}
	}
	if !core.Model(model) {
		ev.Model = nil
		return result{ev, "UNKNOWN_MODEL"}
	}
	return result{sample: ev}
}

func (p *parser) finish(emit ingest.Emit) error {
	if p.session == "" {
		return core.Code("BAD_FORMAT")
	}
	if p.seeded && !p.cut || p.next < p.seedLength {
		return core.Code("AMBIGUOUS_ID")
	}
	for _, r := range p.results {
		if err := emit(r.sample, r.issue); err != nil {
			return err
		}
	}
	return nil
}
