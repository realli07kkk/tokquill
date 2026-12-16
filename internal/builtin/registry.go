package builtin

import (
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/builtin/claude"
	"github.com/realli07kkk/tokquill/internal/builtin/codex"
)

func Registry() agent.Registry {
	r := agent.Registry{}
	for _, a := range []agent.Adapter{codex.Adapter(), claude.Adapter()} {
		if e := r.Add(a); e != nil {
			panic("duplicate builtin")
		}
	}
	return r
}
