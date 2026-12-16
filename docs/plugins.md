# 自定义插件 v1

一个平台一个目录，仅含 [plugin.json](../internal/protocol/manifest.schema.json) 和入口程序。入口不得为脚本、参数串或链接。宿主检查 SHA256(清单原字节 + 单个零字节 + 入口 SHA256 的 32 个原始字节)。用户显式确认后才可安装，还须另行授权目录。更新换指纹需重新信任。只允许当前用户信任的程序，进程隔离不能强制禁止第三方联网或越权读取。

使用 [消息 Schema](../internal/protocol/message.schema.json)。UTF-8 无 BOM，按 LF 分帧，单帧含换行最多 1 MiB。严格区分大小写，拒绝重复键、未知字段、浮点、指数和超过 16 层嵌套。协议禁止递送 prompt、响应、密钥、正文、命令与自由错误文本。stderr 只排空计量。

1. 一次启动只处理一个授权根。宿主发 start，插件回 ready，四项身份须匹配清单。
2. 每个逻辑来源发 source，等 resume。新来源从 rev 0、cursor null 开始。代际在替换或截断后改变，追加不变。每轮最多十万来源。
3. 发 batch 并等待 commit，禁止预发。rev 使用上次确认值。position 为严格递增的规范非负 int64 十进制串，文件按完整记录的下一字节计。state 只能存计数与必要摘要。每组事件或绑定最多 256 条，诊断最多 16 项。latency 来源禁止发事件。
4. 无完整记录时直接 end_source。所有来源结束后 finish，关闭输出并退出 0。失败可用 error 枚举并非零退出。失联后以新 resume 为准。

[样例交互](../testdata/success.ndjson) 应按方向逐帧执行。[拒绝样本](../testdata/reject.ndjson) 每行独立。用 `go test ./internal/protocol` 验证。字段语义见[统计口径](design.md)。身份使用稳定请求级元数据的长度明确编码与 SHA-256，不能只依赖位置、时间、用量、版本。身份版本变化需切换命名空间或另行迁移。状态版本变化需显式重放。

控制字符范围由 JSON 解码为字符后再编译正则，避免 Go 正则不支持双重转义的 Unicode 模式。协议字段约束保持一致。

[独立 Go 示例](../examples/toy) 只读取固定的两个合成追加文件。签名结果 intact 在 macOS 仅表示 codesign 严格校验通过，可包含临时签名，Windows 使用离线缓存 WinVerifyTrust。不能据此确认发布者。未验证签名也需要用户逐个指纹明确批准。

## 本机试跑

需要 Python 3.10+ 和 Go 1.27。以下命令从仓库根执行，假定已将构建出的 tokquill 加入 PATH。建议使用单独工作区。示例只读 testdata/input，安装和信任仍属于当前操作系统用户。

```sh
python3 scripts/package-toy.py bin/example-package
tokquill plugins inspect bin/example-package
```

检查两次显示的复合摘要与预期一致，确认程序来源可信后，将 FINGERPRINT 替换为该摘要。

```sh
tokquill plugins trust bin/example-package --fingerprint FINGERPRINT
tokquill --workspace bin/example-data agents enable custom.example.toy --root testdata/input
tokquill --workspace bin/example-data rescan
tokquill --workspace bin/example-data overview --from 2025-01-01 --to 2025-01-02
tokquill --workspace bin/example-data agents disable custom.example.toy
tokquill plugins revoke custom.example.toy
```

预期只有一条事件，输出 7、缓存读 0，总量未知。超过保留期后时延不会保留。包生成工具只创建尚不存在的目标目录。可用 --target 显式指定 darwin-arm64、darwin-amd64、windows-arm64 或 windows-amd64。

## 更新与撤销

新程序放入独立目录后重新生成清单，先检查、再确认指纹、再授权。宿主使用受控副本。二进制或清单字节改变都会使旧指纹失效。撤销作用于当前用户的所有工作区，取消注册和授权，保留原始包、安装副本及既有数据。原地改名或覆盖已安装的文件可能造成拒绝执行。

## 限制

握手 5 秒，空闲 30 秒，单次进程预算 15 分钟，结束宽限 2 秒。遵循每次提交等待确认的顺序。出现未知结构、身份冲突、状态不兼容或崩溃时，先根据受控错误码修正插件。禁止在状态数组、model 或诊断中编码原始内容。宿主检查格式和已知敏感模式，无法识别所有伪装在合法字段中的内容。

## 默认目录声明

新注册的插件须在每个目标平台的 `plugin.json` 中声明 `default_dir`，例如[示例清单](../testdata/manifest.example.json)中的 `.toy/logs`。这是相对当前用户主目录的单个日志子目录。按目标平台分别打包，macOS 可用 `Library/Application Support/Example/logs`，Windows 可用 `AppData/Local/Example/logs`，清单内统一用 `/`。禁止绝对路径、盘符、空段、点段、反斜杠、环境变量和用户主目录本身。不要填写真实用户名。

声明属于清单指纹，不进入 ready 握手。仅信任插件不会授权或扫描。已安装的旧清单可以继续使用原有授权或手动选目录。重新导入前须补齐声明，重新计算指纹并确认信任。
