# 内置来源兼容性

只授权会话日志或会话库所在的目录。原始记录只在解析时短暂使用。内置来源默认停用。experimental 表示合成用例通过，尚未与实际客户端完整对账。上游提交、闭源核对日期、逐字段映射及变更追踪见[数据接入契约](agent-contracts.md)。

Codex、Claude Code 和 iCode 的明文游标从 v1 升到 v2。首次扫描时，无需复核的目录继续使用原位置，带历史记录告警的目录重读一次。保留已确认的事实和归档，真实缺口仍会提示。若回退到只认 v1 的构建，可对相应来源执行“重建进度”。其他来源和外部插件不自动迁移。

## Codex · experimental

`builtin.codex` 处理桌面版与 CLI 在授权目录落盘的会话，支持明文和 Zstandard 冷文件。逐响应记录与对应快照只算一次。旧分叉中无法归属的快照可能整段跳过。非计量大消息不会阻塞后面的用量，无法识别的超长行仍会提示。未对账实际账单、远程线程和未落盘会话。见[线程、分叉和快照契约](agent-contracts.md#codex)。

## Claude Code · experimental

`builtin.claude-code` 覆盖主会话和子目录。只统计身份与用量齐备的终态响应，无身份的老消息和流式片段跳过。已识别的用量对象全未知、计数非法或时间损坏仍提示。公开 API 不保证本地日志结构。见[响应终态契约](agent-contracts.md#claude-code)。

## iCode · experimental

`builtin.icode` 只计会话轨迹中的规范化用量，包括有计数的失败、子 Agent 与辅助调用。跳过不兼容的旧结构及明确未上报的空终态。轨迹缺口、无法解释的空计数和未来版本仍提示。用量按 UTC 日归属并含缓存，与 iCode 按本地日期展示的新增 Token 不同。见[轨迹契约](agent-contracts.md#icode)。

## ZCode · experimental

`builtin.zcode` 只统计模型请求。支持活动 WAL、关库、请求原地完成与重放。跳过运行中的记录，保留有用量的失败和取消请求。与 ZCode 按任务计算的上下文增量口径不同。自定义数据库需选择含 `db.sqlite` 的目录，不读取客户端配置或备份。见[请求表与默认零值契约](agent-contracts.md#zcode)。

## DeepSeek Harness · experimental

`builtin.deepseek-harness` 读取默认 JSONL 后端及多帧 Zstandard 文件，当前最高为 v4。可读 v0–v3 中使用相同用量字段的记录，迁移并存时只取最高代。压缩尾帧未写完时保留原进度，补齐后复扫。未覆盖可选的独立 SQLite 后端及所有旧迁移变体。见[重试、继承与压缩契约](agent-contracts.md#deepseek-harness)。

## Antigravity · experimental

`builtin.antigravity` 默认读取桌面版会话库，按响应去重并支持延后补充耗时。无需运行客户端，不读配额或对话正文。IDE 和 CLI 使用同类会话库时，可另行添加各自的 `~/.gemini/antigravity-ide/conversations` 和 `~/.gemini/antigravity-cli/conversations`。仅含旧版 `.pb` 时报告不支持。混合目录保留可读数据并提示部分覆盖。未验证不同版本、配置迁移或在线账单。见[生成记录与步骤关联契约](agent-contracts.md#antigravity)。

## 桌面显示与操作

项目路径取自[会话启动信息](agent-contracts.md#桌面项目路径)。历史、总览与明细共用同一份本机映射，不从工具读写的文件、临时工作目录或消息正文猜项目。启动目录本身位于临时目录下时仍照常显示。iCode 切换工作区后，优先采用明确的启动目录，其次采用工作区指纹一致的会话主目录。仅有较弱依据的目录不会覆盖它们。来源停用、元数据不足或同等依据仍冲突时，已有统计保留并可按摘要查看。升级后重新打开应用即可刷新路径，无需重建采集进度。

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
