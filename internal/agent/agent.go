package agent

import (
	"context"
	"github.com/realli07kkk/tokquill/internal/core"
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
type Registry map[string]Adapter

func (r Registry) Add(a Adapter) error {
	d := a.Descriptor()
	if !core.AgentID(d.ID) || d.Identity < 1 || d.State < 1 || d.Version == "" || r[d.ID] != nil {
		return core.Invalid
	}
	r[d.ID] = a
	return nil
}
