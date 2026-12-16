package builtin

import (
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/builtin/claude"
	"github.com/realli07kkk/tokquill/internal/builtin/codex"
)

func Registry() agent.Registry {
	var r agent.Registry
	for _, item := range []agent.Registration{
		{Adapter: codex.Adapter(), Name: "Codex", Dirs: agent.Directories{
			Darwin: ".codex/sessions", Windows: ".codex/sessions", BaseEnv: "CODEX_HOME",
		}},
		{Adapter: claude.Adapter(), Name: "Claude Code", Dirs: agent.Directories{
			Darwin: ".claude/projects", Windows: ".claude/projects", BaseEnv: "CLAUDE_CONFIG_DIR",
		}},
	} {
		if e := r.Add(item); e != nil {
			panic("invalid builtin registration")
		}
	}
	return r
}
