package desktop

import (
	"context"
	"github.com/realli07kkk/tokquill/internal/cli"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/service"
	"strings"
	"testing"
)

func TestQueue(t *testing.T) {
	b := Bridge{ctx: t.Context(), pending: map[string]*task{}, read: make(chan *task, 1)}
	r := service.Request{Op: "status"}
	a, e := b.enqueue(r)
	if e != nil {
		t.Fatal(e)
	}
	if c, _ := b.enqueue(r); a != c {
		t.Fatal("coalescing")
	}
	if _, e = b.enqueue(service.Request{Op: "overview"}); e != core.Busy {
		t.Fatal(e)
	}
	x, stop := New(&service.Service{}, nil)
	stop()
	if !strings.Contains(x.Request(context.Background(), "1", r), "WORKER_STOPPED") {
		t.Fatal("shutdown")
	}
	if !strings.Contains(encode("1", "status", cli.Wrap(int64(9223372036854775807), nil)), `"data":"9223372036854775807"`) {
		t.Fatal("precision")
	}
	// 验证字符串内数字不被改写，负数、布尔、空值与嵌套数组均保持有效 JSON 且精确字符串化数字。
	encoded := encode("2", "recent", cli.Wrap(map[string]any{
		"label": "v1.2-345 \"quoted: 99\"",
		"neg":   int64(-42),
		"ok":    true,
		"empty": nil,
		"arr":   []any{int64(0), int64(9007199254740993)},
	}, nil))
	if !strings.Contains(encoded, `"label":"v1.2-345 \"quoted: 99\""`) ||
		!strings.Contains(encoded, `"neg":"-42"`) ||
		!strings.Contains(encoded, `"ok":true`) ||
		!strings.Contains(encoded, `"empty":null`) ||
		!strings.Contains(encoded, `"arr":["0","9007199254740993"]`) {
		t.Fatalf("unexpected encoded payload: %s", encoded)
	}
}

func TestProjectsQueueIsolatedFromReads(t *testing.T) {
	b := Bridge{
		ctx:     t.Context(),
		pending: map[string]*task{},
		read:    make(chan *task, 1),
		projs:   make(chan *task, 1),
	}
	if _, err := b.enqueue(service.Request{Op: "projects"}); err != nil {
		t.Fatal(err)
	}
	// projects 队列已满不应阻塞主读队列
	if _, err := b.enqueue(service.Request{Op: "overview"}); err != nil {
		t.Fatalf("projects blocked read queue: %v", err)
	}
}

func TestWorkerPanicIsolation(t *testing.T) {
	// s 为 nil 时调用 Do 会触发空指针 panic，worker 必须捕获并返回 INTERNAL 而非关闭整个 Bridge。
	b, stop := New(nil, nil)
	defer stop()
	first := b.Request(context.Background(), "1", service.Request{Op: "status"})
	if !strings.Contains(first, "INTERNAL") {
		t.Fatalf("expected INTERNAL on panic, got %s", first)
	}
	// Bridge 仍保持存活，progress/cancel 等可继续响应。
	second := b.Request(context.Background(), "2", service.Request{Op: "progress"})
	if !strings.Contains(second, `"ok":true`) {
		t.Fatalf("bridge died after worker panic: %s", second)
	}
}

func TestAggregateWaitersAndReservedReads(t *testing.T) {
	b := Bridge{ctx: t.Context(), pending: map[string]*task{}, read: make(chan *task, 1), aggregate: make(chan *task, 1)}
	req := service.Request{Op: "overview"}
	req.Filter.Group = "model"
	a, e := b.enqueue(req)
	if e != nil {
		t.Fatal(e)
	}
	req.Filter.Cursor = "other-page"
	req.Filter.Limit = 50
	same, e := b.enqueue(req)
	if e != nil || same != a {
		t.Fatal("catalog split across pages", e)
	}
	if _, e := b.enqueue(service.Request{Op: "dashboard"}); e != core.Busy {
		t.Fatal("shared aggregate limit", e)
	}
	recent, e := b.enqueue(service.Request{Op: "recent"})
	if e != nil {
		t.Fatal("starved recent", e)
	}
	defer b.release(recent)
	b.release(a)
	if same.ctx.Err() != nil {
		t.Fatal("cancelled another caller")
	}
	b.release(same)
	if a.ctx.Err() == nil {
		t.Fatal("obsolete query was not cancelled")
	}
}

func TestWriteSeparatesInFlightSnapshots(t *testing.T) {
	b := Bridge{ctx: t.Context(), pending: map[string]*task{}, read: make(chan *task, 2), write: make(chan *task, 1)}
	req := service.Request{Op: "status"}
	old, err := b.enqueue(req)
	if err != nil {
		t.Fatal(err)
	}
	write, err := b.enqueue(service.Request{Op: "rescan"})
	if err != nil {
		t.Fatal(err)
	}
	b.finish(write)
	fresh, err := b.enqueue(req)
	if err != nil || fresh == old || old.ctx.Err() != nil {
		t.Fatal("old snapshot was reused or interrupted", err)
	}
	b.finish(old)
	if b.pending[fresh.key] != fresh {
		t.Fatal("old snapshot displaced a newer one")
	}
	b.finish(fresh)
}
