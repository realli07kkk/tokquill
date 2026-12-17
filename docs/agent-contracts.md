# 内置 Agent 数据接入契约

本文供更新适配器时逐项比对。先在下表找到上游提交，再检查对应章节中的写入端、字段、计量时机、身份和回归用例。目录选择见[兼容矩阵](compatibility.md)，插件通信见[外部插件协议](plugins.md)。

## 上游基线

核对日期为 2026-12-17，时间使用北京时间。表内 SHA 属于上游项目。版本号可能覆盖多个提交，后续比较以所列完整 SHA 为起点。离线核对的是本地已有版本，不能由此推断远端最新版本。

| 来源 | 本次维护的比较起点 | 证据范围 |
| --- | --- | --- |
| Codex | [openai/codex](https://github.com/openai/codex/commit/93fa3c4db59f6e85703253ce68cd54c8fac4f958) · `93fa3c4db59f6e85703253ce68cd54c8fac4f958` | 开源 app-server、本地线程存储、rollout 和协议。另以 0.174.0 的 app-server 生成隔离样本 |
| Claude Code | 2026-12-16 16:29 首次接入。2026-12-17 复核，CLI 2.1.199 | 闭源。核对安装版本、公开说明、现有读取器和合成响应，未对账真实请求 |
| iCode | [openJiuwen-ai/iCode](https://github.com/openJiuwen-ai/iCode/commit/3a80c76f68774196db16e382382be4445716a30e) · `3a80c76f68774196db16e382382be4445716a30e` | iCode-TUI 0.40.0 的本地检出，核对轨迹、模型调用和报表 |
| ZCode | [zai-org/ZCode](https://github.com/zai-org/ZCode/commit/82a618d43999f50b22115cfba5d602ec2c6b9e8b) · `82a618d43999f50b22115cfba5d602ec2c6b9e8b` | 根包 4.2.0，CLI 0.18.4。核对模型调用表和写入仓储 |
| DeepSeek Harness | [deepseek-ai/deepseek-harness](https://github.com/deepseek-ai/deepseek-harness/commit/3c8592f5417a5cb74e52832ac656260f3a3b58ee) · `3c8592f5417a5cb74e52832ac656260f3a3b58ee` | 对应初次接入版本标签 `dsh-v0.3.0-rc.2`，核对 JSONL 后端与用量投影 |
| Antigravity | 2026-12-16 22:39 首次接入，macOS 桌面 2.41.1。2026-12-17 复核读取器 | 闭源。另有公开参考 [Javis603/token-monitor](https://github.com/Javis603/token-monitor/commit/72462e8199f4abaa0c79dc36223ee59a9868a38b) · `72462e8199f4abaa0c79dc36223ee59a9868a38b`，仅代表该参考实现 |

[首次接入时的证据](#首次接入时的证据)保留初始版本、标签与当时检出的差异。

## 通用读写边界

1. 只从已授权的根目录选取普通文件，跳过链接和同一文件的重复硬链接。文件名筛选先于打开。目录、文件与原始异常不进入扫描诊断。各来源的项目字段只保留摘要。
2. [明文 JSONL](../internal/ingest/reader.go) 按字节续读，接受首行 BOM 和 CRLF，单行解析上限 16 MiB。只有 Codex 明确识别的非计量大消息可以分块略过。只确认换行结束的完整记录。文件轮转或边界摘要变化时重新读取，事件身份负责去重。文件中部的等长改写可能需要手动重建进度。
3. [快照](../internal/ingest/snapshot.go) 适用于压缩流和 [SQLite](../internal/ingest/sqlite.go)。核对来源特征和已确认前缀，变动时重新比对。数据库通过只读虚拟文件系统访问主库和可选 WAL。活动回滚日志或读取中换代会中止本批确认。
4. 适配器只通过 Sink 提交。宿主把事件、诊断、时延和进度一起确认。事件按 Agent 和稳定键去重，事实不一致拒绝整批。重建只重放进度，已归档或已确认的数据不随原日志消失。详见[存储](../internal/storage/write.go)。
5. 输入合计包含普通输入、缓存读、缓存写。总量只加输入合计和输出，推理不再加一次。缺失保留 null，零有效。分项不齐时仅使用上游明确给出的合计，不能凭猜测填零。时间按 UTC 毫秒分日。
6. Codex、Claude Code、iCode 按当前字段结构认定可计量记录，不按文件年龄或客户端版本字符串淘汰。旧文件中能匹配的记录仍计入。不兼容记录可计入“跳过”并推进游标，不据此降低当前格式的覆盖。覆盖完整仅说明支持范围内未发现缺口。明确的损坏、缺口、身份冲突及未来不兼容版本仍按下文处理。

## 桌面项目路径

[项目映射](../internal/service/projects.go)从下列会话信息读取目录。只为已有统计键提供显示名称，不改用量归属，也不访问目录本身。JSONL 只在文件开头的有限行数内查找，超出窗口的键可能仅显示摘要。回归见[项目映射测试](../internal/service/projects_test.go)。

| 来源 | 目录依据与边界 |
| --- | --- |
| Codex、DeepSeek Harness | Codex 取首个有线程 ID 的会话头，DeepSeek Harness 只取首行会话头。缺少 cwd 时不借用后续轮次或父线程的目录。 |
| Claude Code | 取首条带 cwd 的用户或助手记录，忽略进度和工具元数据。窗口内同一会话的终态响应即使切换 cwd，仍按启动目录显示。 |
| iCode | 首个 `session.started` 的显式目录优先。通常[启动事件](https://github.com/openJiuwen-ai/iCode/blob/3a80c76f68774196db16e382382be4445716a30e/src/chrys/service/trajectory/session.py)只有指纹，此时读取同会话 [session.json](https://github.com/openJiuwen-ai/iCode/blob/3a80c76f68774196db16e382382be4445716a30e/src/chrys/service/state/store.py#L1004-L1010) 的 `meta.primary_cwd`，兼容顶层目录字段。该字段是保存时的主目录，工作区发生变更后可能无法还原初值。`workspace_revision` 只提供映射键，工具参数、任意 `path`、其他 JSON 和轮次目录不参与选取。 |
| ZCode | 优先使用 `session.directory` 等会话目录列，缺失时回退到显式项目工作区列。 |
| Antigravity | 与采集共用第一条符合长度限制的会话元数据。只接受字段 18 中的目录或嵌套字段 9 → 1 的工作区路径。这两种形状只经合成测试，不递归搜索其他 URI。 |

**跨会话合并。** 单个项目键可能既是会话的启动指纹，也出现在另一会话切换工作区后的轮次中。iCode 优先采用与该键直接对应的启动目录，其次采用读取范围内只有一个指纹的会话主目录。跨指纹继承的目录只在前两者都缺失时补充。缓存保留每个文件的依据，每次查询重新合并。最高优先级仍有多个不同目录时才按冲突处理，不按出现次数或遍历顺序猜测。见 `TestICodeProjectPrefersConsistentSession`。

## Codex

**写入路径。** [桌面连接](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/app-server/src/request_processors/initialize_processor.rs) 明确识别 Codex Desktop。沿 [MessageProcessor](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/app-server/src/message_processor.rs) → [ThreadStoreBuilder](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/core/src/thread_store_builder.rs) → [本地线程](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/thread-store/src/local/create_thread.rs) → [RolloutRecorder](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/rollout/src/recorder.rs) 检查。只覆盖落到本机授权目录的线程，内存线程、远程线程和未下载的历史不在范围内。无需连接桌面进程。

- **文件。** 默认根为 `sessions`，归档 `archived_sessions` 可另行授权。递归读取明文 `.jsonl` 和 [冷文件](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/rollout/src/compression.rs) `rollout-*.jsonl.zst`。同名明文优先。压缩流校验完成后才提交，解压后小于 1 GiB，最多缓存 10 万个样本或诊断。
- **大消息。** 超过 16 MiB 时，仅使用行首 4 KiB 的 JSON 令牌识别上游写入顺序。回复、环境状态、压缩上下文、通信、保留上下文、实时消息和明确不是 token_count 的事件可分块读至换行。仍检查 UTF-8 和取消信号，不解析超长正文。会话头、轮次、计量记录及不能安全识别的行仍受限，出现 `RESOURCE_LIMIT` 时不越过该行。
- **先找线程。** 读取[持久化类型](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/history/src/rollout_payload.rs)的顶层 `type`、`timestamp` 和 `payload`。有效 `session_meta.payload.id` 是线程 ID，`session_id` 可能是多个线程共用的根会话。项目取 `cwd` 摘要。会话头前的完整旧记录只推进位置。后续 `turn_context.payload.model` 只影响此后的请求。
- **逐响应。** [上游完成顺序](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/core/src/session/turn.rs)中，先[保存响应](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/core/src/session/mod.rs)，再发累计事件。只读取 `token_usage_record.payload` 中与本线程匹配的 `thread_id` 和非空 `response_id`，按两者去重。模型优先用该记录的 `model`，缺省取轮次模型。只加 `usage`，不加 `turn_token_usage`、`thread_token_usage` 或压缩检查点中的历史副本。从首条匹配响应起，当前文件的后续计数快照不再入账。此选择跨扫描保留。
- **累计快照。** 尚未切换到逐响应时，仅处理 `event_msg.payload.type=token_count` 的非空 `info`。对 [TokenUsageInfo](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/protocol/src/protocol.rs) 检查 `total_token_usage − 上次累计 = last_token_usage`，首次从零起算。相同快照忽略。缺基本累计维度的旧结构跳过。差量不符时更新基线、提示 `RESET_BASELINE`，本条不计。键使用线程摘要、累计输入和累计输出。已确认的快照历史不重新归类。
- **计数。** `input_tokens` 是含缓存输入，`cached_input_tokens` 是缓存读，`cache_write_input_tokens` 是缓存写。三项齐备才拆出普通输入。输出用 `output_tokens`。不加 `reasoning_output_tokens`、`total_tokens`、上下文窗口或额度。使用行时间，不估算耗时。
- **继承与噪声。** 依照上游 [RolloutRecorder 的首个会话头规则](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/rollout/src/recorder.rs#L1185-L1191)，重复的同线程头不重置累计基线。遇到[复制来的父线程头](https://github.com/openai/codex/blob/93fa3c4db59f6e85703253ce68cd54c8fac4f958/codex-rs/core/src/agent/history.rs)时保留原线程和项目，后面只取本线程响应。头中有 `forked_from_id`、`history_base`、`forked_from_ordinal_exclusive` 或 `subagent_history_start_ordinal` 时从一开始就只接受本线程响应。没有明确边界的旧分叉可能整段不计，不能拿父线程的累计快照补数。线程指向自己仍报告 `AMBIGUOUS_ID`。环境状态、Agent 间通信、工具变更、回复正文和其他非计量类型不阻断后续记录。

[解析器](../internal/builtin/codex/codex.go) · [文件选择](../internal/builtin/codex/rollout.go) · [累计回归](../internal/builtin/codex/codex_test.go) · [响应、分叉与压缩回归](../internal/builtin/codex_test.go)

## Claude Code

**格式依据。** [会话存储](https://code.claude.com/docs/en/how-claude-code-works)与[缓存语义](https://platform.claude.com/docs/en/build-with-claude/prompt-caching)提供背景。以下约束描述 TokQuill 接受的 JSONL 形状，公开 API 没有为本地日志提供同等保证。

- 在 `projects` 下递归读取 `.jsonl`，含主会话和子目录。只处理顶层 `type=assistant` 且 `message.role=assistant` 的消息。用户、工具进度、标题和其他元数据不计。
- `requestId` 与 `message.id` 都必须存在，按二者组合去重。重复响应只算一次，新的请求 ID 允许重试单独计量。不用行号、文件名或正文猜测缺失的 ID。
- 必须有 `message.usage` 和明确的 `message.stop_reason`。接受 `end_turn`、`max_tokens`、`stop_sequence`、`tool_use`、`pause_turn`、`refusal`、`model_context_window_exceeded`。无终态的片段、身份缺失和未知格式跳过，继续读取后续终态。
- `input_tokens` 为普通输入，`cache_read_input_tokens`、`cache_creation_input_tokens` 分别为缓存读写，三项相加得到输入合计。`output_tokens` 是输出。合法终态的用量对象若完全没有计数，会报 `PARTIAL_USAGE`。
- 时间取顶层 `timestamp`，项目取 `cwd` 摘要，模型取 `message.model`。不从相邻消息推算耗时。JSON、时间或计数非法仍有诊断。

[解析器](../internal/builtin/claude/claude.go) · [终态及不兼容记录回归](../internal/builtin/claude/claude_test.go)

## iCode

**写入路径。** 优先查上游 [事件封装](https://github.com/openJiuwen-ai/iCode/blob/3a80c76f68774196db16e382382be4445716a30e/src/chrys/foundation/trajectory/envelope.py)、[终态写入](https://github.com/openJiuwen-ai/iCode/blob/3a80c76f68774196db16e382382be4445716a30e/src/chrys/foundation/trajectory/context.py)、[模型回调](https://github.com/openJiuwen-ai/iCode/blob/3a80c76f68774196db16e382382be4445716a30e/src/chrys/service/llm/observer.py)、[规范化用量](https://github.com/openJiuwen-ai/iCode/blob/3a80c76f68774196db16e382382be4445716a30e/src/chrys/foundation/trajectory/usage.py)和[报表](https://github.com/openJiuwen-ai/iCode/blob/3a80c76f68774196db16e382382be4445716a30e/src/chrys/service/analytics/usage_report.py)。

- 只读授权目录下的 `<会话>/trajectory/events.jsonl` 或直接授权会话后的 `trajectory/events.jsonl`。跳过隐藏目录和存在删除意图的会话，不读原始网络请求。区分事件层 `schema_version` 和用量层 `adapter_version`。当前均为 1。显式低版本跳过，高版本停止当前文件，未标版本时按字段匹配。
- `session.started.payload.workspace_fingerprint` 和 `turn.started.payload.workspace_revision` 只作项目摘要。记录最近 31 个带工作区的 `turn_id` 映射，并行轮次优先按轮次匹配，否则取最近工作区。
- 只计 `event_type=model.exchange.finished`。请求键用 `session_id + operation_id`，无操作号时用同会话的 `event_id`，两类键分开。时间取 `occurred_at`，模型从 `response_model` 回退到 `request_model`，耗时用 `duration_ms`，零有效。
- 只取 `payload.usage.normalized`。输入合计取 `input_total`，减去已知的 `cache_read` 与 `cache_creation` 才能得到普通输入。输出取 `output_total`，不再加 `reasoning` 或 `output_visible`。不累计 `provider_reported`。有计数的失败、取消和辅助调用仍计入。
- **未上报与缺口。** 缺规范化对象，或没有四项计数且标明 `normalization_unavailable=true`，只跳过。无版本且无计数的旧结构也跳过。即使标记不可用，仍保留实际已有的计数。显式 `trajectory.gap` 或标为 v1 却无任何计数且未说明不可用时保留 `PARTIAL_USAGE`。计数非法、有效用量无身份也保留诊断。

[解析器](../internal/builtin/icode/icode.go) · [轨迹回归](../internal/builtin/icode_test.go) · [历史告警复核](../internal/service/scan_test.go)

## ZCode

**写入路径。** 查上游 [session-store 表迁移](https://github.com/zai-org/ZCode/blob/82a618d43999f50b22115cfba5d602ec2c6b9e8b/apps/zcode-cli/packages/adapters/src/storage/session-store/migrations.ts)与 [recordModelUsage](https://github.com/zai-org/ZCode/blob/82a618d43999f50b22115cfba5d602ec2c6b9e8b/apps/zcode-cli/packages/adapters/src/storage/session-store/repositories/usage.ts)。尤其检查列默认值、冲突更新和 `inputSideTokensFromNormalizedUsage`。

- 只打开根目录下的 `db.sqlite`，不读备份、客户端配置或同目录的其他库。要求主库的 `model_usage` 和 `session` 为真实表，按前者的 `rowid` 顺序读取，以 `session_id = session.id` 左连接取得 `project_id` 摘要。
- 一行对应一次模型请求，键取 `session_id + id`。跳过 `running`，处理 `completed`、`error`、`cancelled`，其他状态提示损坏。使用 `started_at` 毫秒、`duration_ms` 和 `model_id`。不再加轮次、工具、推理、供应商总量或预计算总量。
- 读取以下四组值。上游写入器会把未报告的列填为 0，要与不超过 64 KiB 的 `raw_usage_json` 对照。JSON 明确给出的零保留，JSON 缺项时表中的零为未知、非零可用。两处均存在且不一致则诊断损坏。

| TokQuill 字段 | 数据库列 | 用量 JSON 字段 |
| --- | --- | --- |
| 输入合计 | `input_tokens` | `inputTokens` |
| 缓存读 | `cache_read_input_tokens` | `cacheReadTokens` |
| 缓存写 | `cache_creation_input_tokens` | `cacheWriteTokens` |
| 输出 | `output_tokens` | `outputTokens` |

输入合计、缓存读写齐备时，若明确输入为零，按写入端规则使用两项缓存之和。其余情况用输入合计减两项缓存得到普通输入。所有计数均未知时提示 `PARTIAL_USAGE`。扫描期间 WAL 有变化则停止当前批次确认，后续扫描可读到原地完成的请求。

[适配器及 SQL](../internal/builtin/zcode/zcode.go) · [活动 WAL、缓存、冲突与缺字段回归](../internal/builtin/zcode_test.go)

## DeepSeek Harness

**写入路径。** 查 [文件命名](https://github.com/deepseek-ai/deepseek-harness/blob/3c8592f5417a5cb74e52832ac656260f3a3b58ee/packages/session/session-format/src/filename.ts)、[JSONL 持久化](https://github.com/deepseek-ai/deepseek-harness/blob/3c8592f5417a5cb74e52832ac656260f3a3b58ee/packages/session/session-persistence-jsonl/src/index.ts)、[分叉](https://github.com/deepseek-ai/deepseek-harness/blob/3c8592f5417a5cb74e52832ac656260f3a3b58ee/packages/core/session/src/fork.ts)、[循环写入](https://github.com/deepseek-ai/deepseek-harness/blob/3c8592f5417a5cb74e52832ac656260f3a3b58ee/packages/core/agent-loop/src/agent.ts)和[用量投影](https://github.com/deepseek-ai/deepseek-harness/blob/3c8592f5417a5cb74e52832ac656260f3a3b58ee/packages/llm/token-meter/src/usage-projection.ts)。

- 根目录向下最多进入两层非隐藏子目录。每目录只取最高代的 `session[.vN].jsonl[.zstd]`，无版本后缀为 v0，当前最高 v4。同代两种编码并存或遇未来代不自动猜选。支持多帧 Zstandard，单会话解压后小于 1 GiB，最多 10 万条待结算结果。帧不完整或校验失败不提交本次快照。独立 SQLite 后端不在范围内。
- 首行须为 `type=session` 且 `id` 非空，`version` 与文件名一致。项目取 `cwd` 摘要。v2 起要求 `isSeeded`，事件 `seq` 从 0 连续递增。分叉以最后一条 `session/end-seed` 且 `data.inherited=true` 为切点，清除此前的结算。v0–v1 按逻辑序号和 `seedLength` 排除继承前缀。无法核对边界或事件顺序时拒绝该文件。
- `request/header` 读取 `data.header.config.model`，`request/context` 更新为 `data.model`。最终消息的 `data.message.source.model` 优先。时点取结算事件 `time` 毫秒，无请求耗时。
- 以会话、`turn`、`step` 和尝试为键。`llm/retry-started` 以 `retryId + retry` 打开新尝试。同次尝试的 `assistant/attempt` 和 `assistant/message` 合并一次，有用量的后续结算替换前者。消息直接携带的 `data.usage` 优先，否则取 `data.stream` 中最后一个 usage chunk。兼容 v0–v1 独立片段。另以会话和 `compactionId` 计入 `compaction/summary`。
- `inputTokens` 是普通输入，`cacheReadTokens`、`cacheWriteTokens` 是独立缓存项。`outputTokens` 已含 `reasoningTokens`，推理不能大于已知输出。若明确给出 `totalTokens` 和输出，则两者相减得到输入合计，分项仍保持未知。无用量的结算降低覆盖。

[文件选择](../internal/builtin/dsh/dsh.go) · [结算逻辑](../internal/builtin/dsh/parser.go) · [压缩、重试、继承、迁移回归](../internal/builtin/dsh_test.go)

## Antigravity

**格式依据。** 参考公开 [Token Monitor 会话解析器](https://github.com/Javis603/token-monitor/blob/72462e8199f4abaa0c79dc36223ee59a9868a38b/src/shared/providers/antigravity/sessionDetail.js) 的生成用量和关联思路。下述字段只描述 TokQuill 已实现的只读映射。无需客户端在线，不读提示、回复正文、登录信息或配额。

- 只读根目录下 `<UUID>.db`。主库要求 `gen_metadata` 和 `steps`，项目表 `trajectory_metadata_blob` 可选。每条元数据上限 16 MiB。旧 `.pb` 不可计量，仅有旧文件时报告不支持，混合目录保留可读结果并提示部分覆盖。
- 先按 `idx` 读取 `steps` 中 `step_type=15` 的 `metadata`，按响应 ID 摘要索引时间，最多 10 万个不同响应。再按 `idx` 读取 `gen_metadata.data`。多条步骤不会多计生成量。跨库只按响应 ID 摘要去重，不用行号或文件名。
- 生成记录的 protobuf 从字段 1 进入模型消息，其字段 4 为用量。用量字段 2、3、4、5 依次为普通输入、输出、缓存写、缓存读。输出取字段 3 和“字段 10 可见输出加字段 9 思考”中的较大者。响应 ID 取字段 11。至少有一项计数时，省略的缓存标量按零处理。计数全部缺失则降低覆盖。
- 请求时间优先取模型消息的 9 → 4，模型取 19。步骤元数据通过 9 → 11 匹配响应，创建时间字段 1 可补缺失的请求时间。步骤字段 32 到 7 的非负差值是耗时，独立关联键允许延后补齐。时间戳由秒和纳秒转为 UTC 毫秒，不用文件修改时间。项目只保存可选标识的摘要。
- 缺响应 ID、时间不可核验、元数据损坏或同一响应出现不同事实时不猜测。IDE、CLI 与桌面可分别授权使用同类会话库的目录，未验证所有产品变体。

[适配器及 SQL](../internal/builtin/antigravity/antigravity.go) · [字段解码](../internal/builtin/antigravity/wire.go) · [关联、重放和冲突回归](../internal/builtin/antigravity_test.go)

## 下次升级如何追踪

在对应上游的本地仓库运行以下命令。以下以 Codex 为例，使用 Bash 或 Zsh，替换 `base` 和路径即可检查其他来源。先确认基线对象可用，检查新增和改名文件，再看具体差异。若双方分叉，应比较两个快照并核对各自的新增提交。

```bash
base=93fa3c4db59f6e85703253ce68cd54c8fac4f958
git cat-file -e "$base^{commit}"
git rev-parse HEAD
git merge-base --is-ancestor "$base" HEAD
git log --oneline "$base..HEAD" -- codex-rs/{app-server,core,history,protocol,rollout,thread-store}
git diff --stat "$base" HEAD -- codex-rs/{app-server,core,history,protocol,rollout,thread-store}
git diff "$base" HEAD -- codex-rs/history/src/rollout_payload.rs codex-rs/protocol/src/protocol.rs
```

| 来源 | 优先比较的上游目录或文件 | 重点防止的统计错误 |
| --- | --- | --- |
| Codex | `codex-rs/{app-server,core,history,protocol,rollout,thread-store}` | 逐响应与快照重复、继承重算、压缩漏读 |
| iCode | `src/chrys/foundation/trajectory`、`src/chrys/service/llm/observer.py`、`src/chrys/service/analytics/usage_report.py` | 空终态误报、失败重试漏计、缓存重复 |
| ZCode | `apps/zcode-cli/packages/adapters/src/storage/session-store` | 默认零误算、列迁移、运行中请求提前结算 |
| DeepSeek Harness | `packages/session`、`packages/core/{session,agent-loop}`、`packages/llm/token-meter` | 迁移文件重复、重试覆盖、继承前缀与压缩截断 |
| Claude Code | 记录客户端版本和核对日期，对照公开的输出与缓存语义 | 片段当终态、请求身份不稳定 |
| Antigravity | 记录客户端版本和核对日期，另在 Token Monitor 中比较 `src/shared/providers/antigravity/sessionDetail.js` | 步骤重复计数、延后关联、字段含义变化 |

修改时在临时目录构造能区分改前和改后的最小样本，至少覆盖合法计数、零和未知、旧记录夹在新记录之间、追加、重复、重放、错误和隐私。先跑对应模块，再跑整体检查。若事件身份或游标语义变化，补充升级与回退用例。核对后同步更新本页 SHA 或闭源核对日期、[兼容矩阵](compatibility.md)及[进度](progress.md)，保留旧基线来源。不要提交真实日志、用户路径或私有样本。

## 首次接入时的证据

2026-12-16 接入，2026-12-17 归档。

- Codex 最初引用的 `rust-v0.100.0` 指向 [8272f9a71ee7364d8de992418103628f8a17eb6f](https://github.com/openai/codex/blob/8272f9a71ee7364d8de992418103628f8a17eb6f/codex-rs/protocol/src/protocol.rs)。当时另一处链接指向浮动的 main，无法从链接还原当时的远端提交。接入时本地检出和本次首次复核的 [4ef836f883c38ba6d39e6920f335ce6452b7de33](https://github.com/openai/codex/blob/4ef836f883c38ba6d39e6920f335ce6452b7de33/codex-rs/history/src/rollout_payload.rs) 已有 world_state。本次在更新后的 93fa3c4d 上继续核对逐响应记录。没有把任一本地检出认定为桌面安装包的构建提交。
- iCode 的 `v0.40.0` 标签指向 `3941a5ea858e8bdc17c5d9d1469ef9908836f621`。初次接入时本地 HEAD 已是表中的 3a80c76f。两者在轨迹目录、模型回调和用量报表上没有差异。ZCode 以当时检出的 82a618d4 为准，其最近标签不能代表包内版本。
- DeepSeek Harness 接入时本地 HEAD 为 `5cbf6b8d614020bb10f4c1343b0f26c61a40767f`。和表中发布标签相比，本节列出的写入及计量文件无变化。原记录只固定了版本，后续从该标签提交追踪即可。
- 闭源来源的首次时间取自 TokQuill 的本地接入提交，Claude Code 为 `8a67e4e`，Antigravity 为 `e6c0a39`。时间表示接入记录，不代表客户端发布时间。
