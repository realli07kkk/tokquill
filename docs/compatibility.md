# 内置来源兼容性

只授权会话日志或会话库所在的目录。原始记录只在解析时短暂使用。内置来源默认停用。experimental 表示合成用例通过，尚未与实际客户端完整对账。上游提交、闭源核对日期、逐字段映射及变更追踪见[数据接入契约](agent-contracts.md)。

Codex、Claude Code 和 iCode 的明文游标从 v1 升到 v2。首次扫描时，无需复核的目录继续使用原位置，带历史记录告警的目录重读一次。保留已确认的事实和归档，真实缺口仍会提示。若回退到只认 v1 的构建，可对相应来源执行“重建进度”。其他来源和外部插件不自动迁移。

## Codex · experimental

候选目录为 CODEX_HOME 下的 sessions 和 archived_sessions，默认根 ~/.codex。参考 [初始协议](https://github.com/openai/codex/blob/8272f9a71ee7364d8de992418103628f8a17eb6f/codex-rs/protocol/src/protocol.rs) 和 [持久化记录类型](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/history/src/rollout_payload.rs)。按格式筛选，明文 JSONL 和冷存储 `rollout-*.jsonl.zst` 同名时优先明文。跳过有效会话头之前的旧记录、无 ID 的旧头和未识别的元数据，继续寻找可用记录。world_state 与 Agent 间通信不参与计数。损坏的 JSON、非法计数和继承歧义仍会提示。

本地持久化线程优先读取 `token_usage_record` 的 `payload.usage`，以线程和响应 ID 去重。从首条本线程响应开始不再累加 `event_msg.token_count`，跨扫描保留选择。以第一个有效会话头为准，分叉、继承或内嵌父线程头之后只接受本线程响应，无法归属的旧快照跳过。普通线程此前的累计快照按 session_meta.id 和累计输入、输出去重，逐项验证差量与最近用量。回退或缺口会重建基线并提示。推理不重复计，缺写缓存时普通输入和缓存写为未知。明文和压缩流均可略过已识别的超长非用量消息，计量记录仍限 16 MiB。已核对开源 app-server 本地存储路径，未对账个人桌面会话或云端线程。

## Claude Code · experimental

建议 ~/.claude/projects，递归覆盖主会话和子目录。参考 [会话存储](https://code.claude.com/docs/en/how-claude-code-works) 和 [缓存语义](https://platform.claude.com/docs/en/build-with-claude/prompt-caching)。只计带 requestId、message.id、用量对象和已知终态的 assistant 响应。身份不全、流式片段和不兼容记录跳过，不降低当前格式的覆盖。合法终态的计数全未知、计数非法或时间损坏仍提示。输入、缓存读、缓存创建分别累计。同一身份不同事实拒绝覆盖。未对账真实客户端会话，公开 API 不保证 JSONL 结构。

## iCode · experimental

`builtin.icode` 参照 iCode-TUI 0.40.0 的轨迹写入器和用量报表。读取各会话的 `trajectory/events.jsonl`，跳过隐藏目录、待删除会话和其他日志。只计 `model.exchange.finished` 的规范化用量，包含子 Agent、辅助调用和已发生用量的失败尝试。按会话和操作去重，无操作号时使用事件号。时点取请求结束时间。用量按 UTC 日归属，含读缓存，与 iCode 按本地日期展示的新增 Token 不同。

输入合计已含缓存，读写两项齐备时才拆出普通输入。输出已含推理。使用响应模型或请求模型、请求耗时及已有工作区指纹的摘要，不读取项目路径或指纹密钥。保留最近 31 个带项目的轮次映射，未匹配时沿用最近工作区。跳过旧结构、无规范化用量块或明确未上报且无计数的终态。有用量的失败调用照计。轨迹缺口、v1 用量块无计数且未标明不可用、非法计数仍降级覆盖。未来版本停止当前文件。仅合成验证，未使用个人会话对账。

## ZCode · experimental

`builtin.zcode` 以本地最新公开源码 ZCode 4.2.0（CLI 0.18.4）的模型用量写入器为准。授权含 `db.sqlite` 的目录，只查该文件的 `model_usage` 和关联项目标识。按会话和请求行 ID 去重，取请求开始时间、模型及总耗时。包含报告用量的失败和取消请求，跳过运行中记录。轮次、工具、推理和重试次数字段不重复累计。

输入列为含缓存合计，显式零输入且读写缓存齐备时采用缓存和。用量 JSON 区分未上报和明确为零，缺字段且数据库默认填零时仍为未知。与 ZCode 按任务计算的上下文增量口径不同。支持活动 WAL、关库、原地完成与重放。自定义数据库需手动选择同名文件所在目录，不读取客户端配置或备份。仅合成验证。

## DeepSeek Harness · experimental

`builtin.deepseek-harness` 参照 0.3.0-rc.2 的默认 JSONL 后端。每个会话只取最高规范版本的 `session[.vN].jsonl[.zstd]`。当前版本为 v4，支持多帧 Zstandard 和明文，能读取 v0–v3 中使用相同用量字段的记录。拒绝未来版本、同代编码冲突、损坏压缩帧和无法确定继承边界的分叉。压缩尾帧未写完时保留原进度，补齐后复扫。限制单行 16 MiB、单会话解压后小于 1 GiB、至多 10 万条结算。

按会话、轮次、步骤及重试链和序号识别请求。消息用量优先，否则取流中最后一个用量样本，结算和流片段不累加。另计有用量的摘要请求。分叉按最后一个带继承标记的边界切分，早期格式按逻辑事件序号跳过继承前缀。普通输入不含缓存，明确的请求总量和输出可确定输入合计。推理不再另加。未对账个人会话，不覆盖独立可选的 SQLite 后端及所有旧版迁移变体。

## Antigravity · experimental

`builtin.antigravity` 默认使用桌面版会话目录。只读当前目录中以会话 UUID 命名的 SQLite 库，按响应 ID 关联生成用量与步骤时间，并跨库去重。优先使用请求时间，无请求时间时取同一响应的步骤创建时间。不以文件修改时间补齐。项目标识只保存摘要，时延使用同一步骤开始到生成完成的时间，支持延后绑定。未读取配额，不需要运行客户端。

参考 [Token Monitor 的本地会话解析](https://github.com/Javis603/token-monitor/blob/72462e8199f4abaa0c79dc36223ee59a9868a38b/src/shared/providers/antigravity/sessionDetail.js)，结合 macOS 桌面版 2.41.1 的本地元数据结构核对。输入与缓存分列，输出合计和可见输出加思考取较大值。已有用量记录中省略的普通 protobuf 缓存标量按零值处理。缺少全部计数、响应 ID 或可核验时间时跳过并降低覆盖。每条元数据限 16 MiB，不读对话正文列。

IDE 和 CLI 使用同类会话库时，可添加各自的 `~/.gemini/antigravity-ide/conversations` 和 `~/.gemini/antigravity-cli/conversations`。旧版 `.pb` 文件不在离线解析范围内。混合目录保留可读库的统计并提示部分覆盖，只有旧版文件时报告不支持。未验证不同版本、配置迁移或在线账单。

## 桌面显示与操作

| 范围 | 合成验证 | 限制 |
| --- | --- | --- |
| 通用外框 | Chromium 浅深色、滑动单选组、拖动区边界、键盘导航、扫描提示和减少动态效果。Apple Silicon 实测内嵌标题栏中的日期与重扫按钮 | macOS 本地开发包支持半透明侧栏，常规包回退。Windows 保留原生标题栏，模拟视口不代表 WebView2 真机 |
| 总览 | 合成完整、未知分项、已知小计、只有输出、全零、部分覆盖、30 日趋势、81 日键盘定位与分组下钻。构成和整数轴覆盖 int64 边界 | 今日视图配最近 7 天趋势，超过 90 日按有记录的日期显示。构成只展示已采集且分项完整、合计相符的非零用量 |
| 历史 | 合成表格校验 38 px 虚拟行、固定时间列横滚阴影、归档提示、翻页及选区。Apple Silicon 上复测 50 + 14 条分页及重选来源回到首页 | 小窗口或超大数值保留水平滚动，系统复制菜单需在对应平台确认 |
| 筛选和首次使用 | Chromium 验证键盘、名称前缀、长菜单、取消、外部点击及欢迎页。Apple Silicon 上实测菜单点击与键盘确认 | 浏览器模拟不能代替屏幕阅读器验证。离线与只读说明适用于宿主和内置采集，外部插件仍以当前用户权限运行 |
| 图标 | 同一 SVG 用于首次使用和打包。macOS ICNS 解包验证 8 个资源，两种 Windows PE 逐一比对 ICO 的 6 个尺寸 | Windows 资源检查不覆盖资源管理器和任务栏的实机显示 |
| 来源、设置与弹窗 | 合成内置与自定义来源、启停与待授权徽章、指纹、共享目录、间隔、取消焦点、深浅主题及减少动态效果 | 测试选取器和插件均为模拟，未执行真实插件 |
| 最终平台复查 | Apple Silicon 上实测 Wails 浅深色、系统 Copy 菜单、授权取消、快捷键、筛选与分页；Chromium 覆盖超宽趋势的键盘定位及慢扫描取消 | Intel Mac 与 Windows 仅编译，未验收系统菜单、输入法及显示缩放 |

## macOS 本地打包

| 入口 | 验证范围 | 边界 |
| --- | --- | --- |
| 无参数 | 保持 ad hoc，环境中已有身份变量时也不改用证书 | 用于日常构建检查 |
| `--local` | 参考应用和显式指纹两种选择方式均通过，逐架构校验证书，拒绝缺失身份、临时身份和非空输出目录 | 仅在本机开发证书上验证，未公证。Intel 切片只做构建与签名校验 |

## Agent 默认目录

| 来源 | macOS | Windows | 可选配置根 |
| --- | --- | --- | --- |
| Codex | `~/.codex/sessions` | `%USERPROFILE%\.codex\sessions` | `CODEX_HOME` 下的 `sessions` |
| Claude Code | `~/.claude/projects` | `%USERPROFILE%\.claude\projects` | `CLAUDE_CONFIG_DIR` 下的 `projects` |
| iCode | `~/.chrys/sessions` | `%APPDATA%\chrys\sessions` | `CHRYS_SESSION_ROOT_DIR` 下的 `sessions` |
| ZCode | `~/.zcode/cli/db` | `%USERPROFILE%\.zcode\cli\db` | 手动选择含 `db.sqlite` 的目录 |
| DeepSeek Harness | `~/.dsh/sessions` | `%USERPROFILE%\.dsh\sessions` | `DSH_HOME` 下的 `sessions` |
| Antigravity | `~/.gemini/antigravity/conversations` | `%USERPROFILE%\.gemini\antigravity\conversations` | `GEMINI_CLI_HOME` 下的 `antigravity/conversations` |
| 自定义插件 | 用户主目录下的 `default_dir` | 用户配置文件目录下的 `default_dir` | 由目标平台清单声明 |

主目录由宿主获取。只有进程可见的绝对本地配置根才有效，设置了相对或远程根时请手动选目录。Codex 的 `archived_sessions` 可另行添加。以上为目录解析约定，真实客户端日志兼容性仍按各来源的实验性范围判断。

Apple Silicon 上已用隔离工作区验证内置来源和示例插件的一键采集，并用 Codex 验证优先复用已保存目录及恢复默认。Windows 路径展示使用合成页面检查，原生运行待验收。详见[安装版验收](progress.md#agent-默认目录安装版验收)。
