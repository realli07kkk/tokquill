# 实现和验证

## M0 契约

macOS arm64，Go 1.27.4，Node 26，Xcode clang 21。`go test ./...` 覆盖计数、空值、冲突、注册表、13 帧合法交互与 12 条结构反例。CI 配置未在线运行。所有日志测试只使用合成数据。

## M1 存储

本机 go test ./internal/storage 实际使用临时 SQLite，覆盖强制失败回滚、并发旧游标、确认丢失、时延先到、冲突、UTC 边界、墓碑和拒写外库。
