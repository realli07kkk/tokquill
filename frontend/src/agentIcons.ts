import codexIcon from './assets/agents/codex.svg'
import claudeCodeIcon from './assets/agents/claude-code.svg'
import icodeIcon from './assets/agents/icode.svg'
import zcodeIcon from './assets/agents/zcode.svg'
import deepseekHarnessIcon from './assets/agents/deepseek-harness.svg'
import antigravityIcon from './assets/agents/antigravity.svg'

export type AgentIconMeta = {
  src: string
  /** 深色主题下反色提亮的单色图标。 */
  adaptive?: boolean
}

/** 当前内置 Agent 对应的官方 SVG 图标。自定义插件保持本地字母徽章回退。 */
export const BUILTIN_AGENT_ICONS: Record<string, AgentIconMeta> = {
  'builtin.codex': { src: codexIcon },
  'builtin.claude-code': { src: claudeCodeIcon },
  'builtin.icode': { src: icodeIcon },
  'builtin.zcode': { src: zcodeIcon, adaptive: true },
  'builtin.deepseek-harness': { src: deepseekHarnessIcon },
  'builtin.antigravity': { src: antigravityIcon },
}
