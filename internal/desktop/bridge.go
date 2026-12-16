// Package desktop 管理窗口期内的后台命令和精确数值转换。
package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/realli07kkk/tokquill/internal/cli"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/service"
	"sync"
	"sync/atomic"
)

type task struct {
	req  service.Request
	done chan struct{}
	out  cli.Envelope
}
type Bridge struct {
	s           *service.Service
	ctx         context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	mu          sync.Mutex
	pending     map[string]*task
	read, write chan *task
	pick        func() string
	stopScan    context.CancelFunc
	inserted    atomic.Int64
}

func New(s *service.Service, pick func() string) (*Bridge, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	b := &Bridge{s: s, ctx: ctx, cancel: cancel, pending: map[string]*task{}, read: make(chan *task, 32), write: make(chan *task, 32), pick: pick}
	for _, queue := range []chan *task{b.read, b.write} {
		b.wg.Go(func() { b.worker(queue) })
	}
	return b, func() { cancel(); b.wg.Wait() }
}
func (b *Bridge) worker(q chan *task) {
	defer func() {
		if recover() != nil {
			b.cancel()
		}
	}()
	for {
		select {
		case <-b.ctx.Done():
			return
		case t := <-q:
			if b.ctx.Err() != nil {
				return
			}
			if t.req.Op == "rescan" {
				t.out = b.scan(t.req)
			} else if t.req.Op == "settings" {
				c, e := b.s.Config.Load()
				t.out = cli.Wrap(map[string]any{"workspace": b.s.Config.Work, "config": c}, e)
			} else {
				t.out = cli.Wrap(b.s.Do(b.ctx, t.req))
				if t.out.OK && (t.req.Op == "disable" || t.req.Op == "revoke") {
					b.stopCurrent()
				}
			}
			b.mu.Lock()
			for key, p := range b.pending {
				if p == t {
					delete(b.pending, key)
					break
				}
			}
			close(t.done)
			b.mu.Unlock()
		}
	}
}
func (b *Bridge) scan(req service.Request) cli.Envelope {
	ctx, stop := context.WithCancel(b.ctx)
	b.mu.Lock()
	b.stopScan = stop
	b.inserted.Store(0)
	b.mu.Unlock()
	defer func() { stop(); b.mu.Lock(); b.stopScan = nil; b.mu.Unlock() }()
	s := *b.s
	s.OnInsert = func(n int64) { b.inserted.Add(n) }
	return cli.Wrap(s.Do(ctx, req))
}
func (b *Bridge) stopCurrent() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopScan != nil {
		b.stopScan()
	}
}
func (b *Bridge) enqueue(req service.Request) (*task, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ctx.Err() != nil {
		return nil, core.Code("WORKER_STOPPED")
	}
	queue := b.read
	key := ""
	switch req.Op {
	case "rescan":
		queue = b.write
	case "overview", "recent", "status", "agents", "settings":
		raw, _ := json.Marshal(req)
		key = string(raw)
		if t := b.pending[key]; t != nil {
			return t, nil
		}
	}
	t := &task{req: req, done: make(chan struct{})}
	select {
	case queue <- t:
		if key != "" {
			b.pending[key] = t
		}
		return t, nil
	default:
		return nil, core.Busy
	}
}
func (b *Bridge) PickDirectory() string { return b.pick() }
func (b *Bridge) Request(ctx context.Context, id string, req service.Request) string {
	// 进度与取消不排在长查询之后，只返回已提交计数。
	switch req.Op {
	case "progress":
		return encode(id, req.Op, cli.Wrap(b.inserted.Load(), nil))
	case "cancel":
		b.stopCurrent()
		return encode(id, req.Op, cli.Wrap(nil, nil))
	}
	t, e := b.enqueue(req)
	out := cli.Wrap(nil, e)
	if e == nil {
		select {
		case <-t.done:
			out = t.out
		case <-ctx.Done():
			out = cli.Wrap(nil, core.Code("CANCELLED"))
		case <-b.ctx.Done():
			out = cli.Wrap(nil, core.Code("WORKER_STOPPED"))
		}
	}
	return encode(id, req.Op, out)
}
func encode(id, op string, e cli.Envelope) string {
	raw, _ := json.Marshal(e)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var obj map[string]any
	dec.Decode(&obj)
	obj["request_id"] = id
	obj["operation"] = op
	obj["workspace_generation"] = "1"
	b, _ := json.Marshal(stringsOnly(obj))
	return string(b)
}

// JS Number 不能无损表示 int64，直到前端使用 BigInt 前保持十进制。
func stringsOnly(v any) any {
	switch x := v.(type) {
	case json.Number:
		return x.String()
	case []any:
		for i, y := range x {
			x[i] = stringsOnly(y)
		}
	case map[string]any:
		for k, y := range x {
			x[k] = stringsOnly(y)
		}
	}
	return v
}
