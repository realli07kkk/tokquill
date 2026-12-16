package desktop

import (
	"context"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/config"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/service"
	"strings"
	"testing"
	"time"
)

type slow struct{ ready chan struct{} }

func (s slow) Descriptor() core.Descriptor {
	return core.Descriptor{ID: "builtin.slow", Version: "1", Identity: 1, State: 1}
}
func (s slow) Scan(ctx context.Context, r core.Root, sink agent.Sink) error {
	if _, e := sink.Open(core.Source{Key: core.Key("source"), Generation: core.Key("id"), Role: "usage"}); e != nil {
		return e
	}
	if _, e := sink.Commit(core.Batch{Checkpoint: core.Checkpoint{Cursor: &core.Cursor{Position: "1", State: []string{}}}, Events: []core.Event{{At: time.Now().UnixMilli(), Key: core.Key("event"), Output: core.Ptr(int64(1))}}}); e != nil {
		return e
	}
	close(s.ready)
	<-ctx.Done()
	return ctx.Err()
}
func TestProgressCancel(t *testing.T) {
	a := slow{make(chan struct{})}
	var registry agent.Registry
	if err := registry.Add(agent.Registration{Adapter: a, Name: "Test", Dirs: agent.Directories{Darwin: ".test/logs", Windows: ".test/logs"}}); err != nil {
		t.Fatal(err)
	}
	s := &service.Service{Config: config.Store{Work: t.TempDir(), Host: t.TempDir()}, Now: time.Now, Registry: registry}
	if e := s.Config.Configure("builtin.slow", "", []string{t.TempDir()}); e != nil {
		t.Fatal(e)
	}
	b, stop := New(s, nil)
	defer stop()
	call := func(op string) string { return b.Request(t.Context(), "request", service.Request{Op: op}) }
	done := make(chan string, 1)
	go func() { done <- call("rescan") }()
	select {
	case <-a.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("never ready")
	}
	if !strings.Contains(call("progress"), `"data":"1"`) {
		t.Fatal("progress")
	}
	if !strings.Contains(call("overview"), `"event_count":"1"`) {
		t.Fatal("read during scan")
	}
	call("cancel")
	select {
	case msg := <-done:
		if !strings.Contains(msg, "CANCELLED") {
			t.Fatal(msg)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel failed")
	}
	if !strings.Contains(call("overview"), `"event_count":"1"`) {
		t.Fatal("lost prior commit")
	}
}
