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
	req     service.Request
	key     string
	ctx     context.Context
	cancel  context.CancelFunc
	waiters int
	done    chan struct{}
	out     cli.Envelope
}
type Bridge struct {
	s                             *service.Service
	ctx                           context.Context
	cancel                        context.CancelFunc
	wg                            sync.WaitGroup
	mu                            sync.Mutex
	pending                       map[string]*task
	read, write, projs, aggregate chan *task
	pick                          func() string
	stopScan                      context.CancelFunc
	inserted                      atomic.Int64
}

func New(s *service.Service, pick func() string) (*Bridge, func()) {
	if s != nil {
		s.EnableCache()
	}
	ctx, cancel := context.WithCancel(context.Background())
	b := &Bridge{
		s:         s,
		ctx:       ctx,
		cancel:    cancel,
		pending:   map[string]*task{},
		read:      make(chan *task, 32),
		write:     make(chan *task, 32),
		projs:     make(chan *task, 8),
		aggregate: make(chan *task, 32),
		pick:      pick,
	}
	// 统计最多占用两个读工作协程，为状态、明细和配置保留独立执行位置。
	for range 2 {
		b.wg.Go(func() { b.worker(b.aggregate) })
		b.wg.Go(func() { b.worker(b.read) })
	}
	b.wg.Go(func() { b.worker(b.write) })
	b.wg.Go(func() { b.worker(b.projs) })
	return b, func() {
		cancel()
		b.wg.Wait()
		if s != nil {
			s.Close()
		}
	}
}
func (b *Bridge) runTask(t *task) (out cli.Envelope) {
	defer func() {
		if recover() != nil {
			out = cli.Wrap(nil, core.Internal)
		}
	}()
	if t.ctx.Err() != nil {
		return cli.Wrap(nil, core.Code("CANCELLED"))
	}
	if t.req.Op == "rescan" {
		return b.scan(t.req)
	}
	out = cli.Wrap(b.s.Do(t.ctx, t.req))
	if out.OK && (t.req.Op == "disable" || t.req.Op == "revoke") {
		b.stopCurrent()
	}
	return out
}
func (b *Bridge) worker(q chan *task) {
	for {
		select {
		case <-b.ctx.Done():
			return
		case t := <-q:
			if b.ctx.Err() != nil {
				return
			}
			t.out = b.runTask(t)
			b.finish(t)
		}
	}
}

func (b *Bridge) finish(t *task) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch t.req.Op {
	case "rescan", "enable", "enable-default", "disable", "trust", "revoke", "interval":
		// 扫描即使中止，也可能已有提交。新请求不能接手写入前的在途快照。
		clear(b.pending)
	default:
		if t.key != "" && b.pending[t.key] == t {
			delete(b.pending, t.key)
		}
	}
	if t.cancel != nil {
		t.cancel()
	}
	close(t.done)
}

func (b *Bridge) scan(req service.Request) cli.Envelope {
	ctx, stop := context.WithCancel(b.ctx)
	b.mu.Lock()
	b.stopScan = stop
	b.inserted.Store(0)
	b.mu.Unlock()
	defer func() { stop(); b.mu.Lock(); b.stopScan = nil; b.mu.Unlock() }()
	ctx = service.WithOnInsert(ctx, func(n int64) { b.inserted.Add(n) })
	data, err := b.s.Do(ctx, req)
	if report, ok := data.(service.Report); ok {
		return cli.Wrap(struct {
			service.Report
			External bool `json:"external_change"`
		}{report, report.ExternalChange}, err)
	}
	return cli.Wrap(data, err)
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
	case "projects", "overview", "dashboard", "recent", "status", "agents", "settings":
		if req.Op == "projects" && b.projs != nil {
			queue = b.projs
		}
		if (req.Op == "overview" || req.Op == "dashboard") && b.aggregate != nil {
			queue = b.aggregate
		}
		if req.Op == "overview" || req.Op == "dashboard" {
			req.Filter.Cursor = ""
			req.Filter.Limit = 0
		}
		raw, _ := json.Marshal(req)
		key = string(raw)
		if t := b.pending[key]; t != nil {
			t.waiters++
			return t, nil
		}
	}
	tctx, tcancel := context.WithCancel(b.ctx)
	t := &task{req: req, key: key, ctx: tctx, cancel: tcancel, waiters: 1, done: make(chan struct{})}
	select {
	case queue <- t:
		if key != "" {
			b.pending[key] = t
		}
		return t, nil
	default:
		tcancel()
		return nil, core.Busy
	}
}
func (b *Bridge) release(t *task) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t.waiters--
	if t.waiters <= 0 && t.key != "" {
		if b.pending[t.key] == t {
			delete(b.pending, t.key)
		}
		if t.cancel != nil {
			t.cancel()
		}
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
			b.release(t)
			out = cli.Wrap(nil, core.Code("CANCELLED"))
		case <-b.ctx.Done():
			out = cli.Wrap(nil, core.Code("WORKER_STOPPED"))
		}
	}
	return encode(id, req.Op, out)
}

// JS Number 不能无损表示 int64，单遍扫描 JSON 将所有数字字面量转为字符串并注入顶层字段，避免 map 反射和二次编码。
func encode(id, op string, e cli.Envelope) string {
	raw, _ := json.Marshal(e)
	var buf bytes.Buffer
	buf.Grow(len(raw) + len(id) + len(op) + 80)
	// 顶层必为 JSON 对象 {...}，先写入新增元字段再紧跟其余内容。
	buf.WriteString(`{"operation":`)
	opJSON, _ := json.Marshal(op)
	buf.Write(opJSON)
	buf.WriteString(`,"request_id":`)
	idJSON, _ := json.Marshal(id)
	buf.Write(idJSON)
	buf.WriteString(`,"workspace_generation":"1"`)
	if len(raw) >= 2 && raw[0] == '{' {
		inner := raw[1 : len(raw)-1]
		if len(inner) > 0 {
			buf.WriteByte(',')
			quoteNumbers(&buf, inner)
		}
	}
	buf.WriteByte('}')
	return buf.String()
}

func quoteNumbers(dst *bytes.Buffer, src []byte) {
	i := 0
	n := len(src)
	for i < n {
		c := src[i]
		if c == '"' {
			start := i
			i++
			for i < n {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == '"' {
					i++
					break
				}
				i++
			}
			dst.Write(src[start:i])
			continue
		}
		if c == '-' || (c >= '0' && c <= '9') {
			start := i
			i++
			for i < n {
				ch := src[i]
				if (ch >= '0' && ch <= '9') || ch == '.' || ch == 'e' || ch == 'E' || ch == '+' || ch == '-' {
					i++
					continue
				}
				break
			}
			dst.WriteByte('"')
			dst.Write(src[start:i])
			dst.WriteByte('"')
			continue
		}
		dst.WriteByte(c)
		i++
	}
}
