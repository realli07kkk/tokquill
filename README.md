# TokQuill

Windows 与 macOS 本地 Agent 用量统计。按 UTC 日聚合，保留最近 30 个 UTC 日期的明细。内置 Codex、Claude Code、iCode、ZCode、DeepSeek Harness 和 Antigravity。所有来源默认停用，应用无配额、远程价格和遥测服务。

[开发与验收](docs/README.md) · [设计](docs/design.md) · [外部插件](docs/plugins.md) · [进度](docs/progress.md)

在桌面应用的 **Agent** 页核对[当前平台的默认目录](docs/compatibility.md#agent-默认目录)，点击 **开始采集** 即可授权所示目录并立即扫描。使用其他目录时，点击 **修改路径**，通过 **更换** 选择目录。启用后可在 **管理目录** 中增加目录或恢复默认值。停用会保留已选路径，重新开始时沿用。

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
