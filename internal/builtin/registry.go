package builtin

import (
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/builtin/antigravity"
	"github.com/realli07kkk/tokquill/internal/builtin/claude"
	"github.com/realli07kkk/tokquill/internal/builtin/codex"
	"github.com/realli07kkk/tokquill/internal/builtin/dsh"
	"github.com/realli07kkk/tokquill/internal/builtin/icode"
	"github.com/realli07kkk/tokquill/internal/builtin/zcode"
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
		{Adapter: icode.Adapter(), Name: "iCode", Dirs: agent.Directories{
			Darwin: ".chrys/sessions", Windows: "chrys/sessions", WindowsRoaming: true, BaseEnv: "CHRYS_SESSION_ROOT_DIR",
		}},
		{Adapter: zcode.Adapter{}, Name: "ZCode", Dirs: agent.Directories{
			Darwin: ".zcode/cli/db", Windows: ".zcode/cli/db",
		}},
		{Adapter: dsh.Adapter{}, Name: "DeepSeek Harness", Dirs: agent.Directories{
			Darwin: ".dsh/sessions", Windows: ".dsh/sessions", BaseEnv: "DSH_HOME",
		}},
		{Adapter: antigravity.Adapter{}, Name: "Antigravity", Dirs: agent.Directories{
			Darwin: ".gemini/antigravity/conversations", Windows: ".gemini/antigravity/conversations", BaseEnv: "GEMINI_CLI_HOME",
		}},
	} {
		if e := r.Add(item); e != nil {
			panic("invalid builtin registration")
		}
	}
	return r
}
