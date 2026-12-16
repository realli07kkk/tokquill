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
}
