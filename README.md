# TokQuill

Windows 与 macOS 本地 Agent 用量统计。按 UTC 日聚合，保留最近 30 个 UTC 日期的明细。内置 Codex、Claude Code、iCode、ZCode、DeepSeek Harness 和 Antigravity。所有来源默认停用，桌面界面分总览、Agent、历史、明细和设置五页，内置采集与统计离线运行，应用无配额、远程价格和遥测服务。

[开发与验收](docs/README.md) · [设计](docs/design.md) · [外部插件](docs/plugins.md) · [进度](docs/progress.md)

在桌面应用的 **Agent** 页核对[当前平台的默认目录](docs/compatibility.md#agent-默认目录)，点击 **授权并采集** 即可一次确认所示目录并立即扫描；目录无法访问或与已有来源冲突时会回到目录弹窗修改。使用其他目录时，点击 **修改路径**（启用后为 **管理目录**），通过 **更换**、**添加目录**、**移除目录** 或 **恢复默认目录** 调整。**停用** 位于 **更多操作** 菜单，会保留已选路径与历史；重新点击 **授权并采集** 时沿用。自定义插件可在同一菜单 **撤销信任**。

桌面界面支持命令面板和键盘操作：macOS 使用 `⌘K`、`⌘1–5`、`⌘,`、`⌘R`、`⌘B` 与 `⌘[` / `⌘]`，Windows 使用 `Ctrl+K`、`Ctrl+1–5`、`Ctrl+,`、`Ctrl+R`、`Ctrl+B` 与 `Alt+←` / `Alt+→`。总览提供五套可持久化图表样式、构成及期间/同比对比；历史页提供活跃天数、日均、峰值、项目排行、模型/每日统计与热力图；明细页每页 50 条，支持可选列显示与请求详情抽屉。明细仅保留今天及此前 29 个 UTC 日（共 30 个 UTC 日），更早日期下钻到单日 **总览** 汇总。不同项目键即使显示同一路径也独立统计，并以短摘要区分。

首次使用时，按欢迎页的步骤选择来源、核对目录并授权。右上角可查看扫描进度、停止扫描或进入未完成的来源。停止后保留已提交记录。自动扫描没有新增时不弹完成提示。

- 在总览的五种趋势图上按住并横向拖动，松手后固定读数。用左右键微调，按 Esc 解锁。
- 在历史热力图上移动指针，可在图下方查看每日用量。用 Tab 进入网格，上下键切换日期，左右键切换周，按回车打开当天的明细或汇总。
- 在设置中打开 **减少动态效果**，或沿用系统的减少动态效果选项。明细页的 **列显示** 可逐列开关。

ZCode 选择含 `db.sqlite` 的目录，DeepSeek Harness 支持默认的 Zstandard 压缩会话。Antigravity 默认选择桌面版会话库，IDE 和 CLI 的 `conversations` 目录可另行授权，旧版 `.pb` 文件暂不计入。各来源的命令行 ID、统计口径和限制见[内置兼容矩阵](docs/compatibility.md)。维护适配器时查阅[数据接入契约和上游提交](docs/agent-contracts.md)。

运行 `go run ./cmd/tokquill --help` 查看命令。全局参数放子命令前。`--json` 输出单个对象。示例使用已获授权的本地目录。

```sh
tokquill agents enable builtin.codex --root /path/to/sessions
tokquill rescan --agent builtin.codex
tokquill overview --group-by model
tokquill recent events --limit 20
```

`agents enable ID --default` 使用注册的当前平台默认目录，和 `--root` 互斥。CLI 启用后使用 `rescan --agent ID` 立即采集。

`agents enable` 可重复指定 `--root`，每次替换全部目录。`rescan --agent ID --replay` 只重建进度。`plugins inspect DIR` 展示指纹后，在确认可信的前提下使用 `plugins trust DIR --fingerprint SHA256`，再单独授权。`plugins revoke ID` 取消执行并保留历史。

[构建、安装与卸载](docs/build.md) · [内置兼容矩阵](docs/compatibility.md)

[平台验收与已知限制](docs/acceptance.md)
