package agent

import (
	"context"
	"github.com/realli07kkk/tokquill/internal/core"
	"iter"
	"maps"
)

type Sink interface {
	Open(core.Source) (core.Checkpoint, error)
	Commit(core.Batch) (core.Checkpoint, error)
	End() error
}
type Adapter interface {
	Descriptor() core.Descriptor
	Scan(context.Context, core.Root, Sink) error
}

// 注册信息只供宿主使用，不参与事件身份、游标版本或插件握手。
type Registration struct {
	Adapter Adapter
	Name    string
	Dirs    Directories
}

type Registry struct{ items map[string]Registration }

func (r Registry) Get(id string) Registration { return r.items[id] }
func (r Registry) IDs() iter.Seq[string]      { return maps.Keys(r.items) }

func (r *Registry) Add(item Registration) error {
	if item.Adapter == nil || item.Name == "" || !item.Dirs.valid() {
		return core.Invalid
	}
	d := item.Adapter.Descriptor()
	if !core.AgentID(d.ID) || d.Origin() != "builtin" || d.Identity < 1 || d.State < 1 || d.Version == "" || r.items[d.ID].Adapter != nil {
		return core.Invalid
	}
	if r.items == nil {
		r.items = make(map[string]Registration)
	}
	r.items[d.ID] = item
	return nil
}
