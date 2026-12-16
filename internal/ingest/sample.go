package ingest

import "github.com/realli07kkk/tokquill/internal/core"

// Sample 是内置解析器读到的单次请求。耗时随用量在同一批次交给宿主，
// 不改变外部协议、事件事实或独立时延流的语义。
type Sample struct {
	core.Event
	Latency *int64
}

// Add 隔离损坏的单条记录，避免一条非法计数阻塞后续请求。宿主仍校验完整批次。
func Add(b *core.Batch, sample *Sample, issue string) {
	if sample != nil {
		ev := sample.Event
		if ok, err := ev.Normalize(); err != nil {
			issue = "MALFORMED_RECORD"
		} else if !ok {
			issue = "PARTIAL_USAGE"
		} else {
			if ms := sample.Latency; ms != nil {
				if *ms < 0 || *ms > core.Max {
					issue = "MALFORMED_RECORD"
				} else {
					if ev.Link == nil {
						ev.Link = core.Ptr(core.Key("duration", ev.Key))
					}
					b.Bindings = append(b.Bindings, core.Binding{Link: *ev.Link, MS: *ms})
				}
			}
			b.Events = append(b.Events, ev)
		}
	}
	if issue == "" {
		return
	}
	for i, d := range b.Diagnostics {
		if d.Code == issue {
			b.Diagnostics[i].Count++
			return
		}
	}
	b.Diagnostics = append(b.Diagnostics, core.Diagnostic{Code: issue, Count: 1})
}
