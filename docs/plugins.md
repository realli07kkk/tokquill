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
