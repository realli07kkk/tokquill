# 构建、安装与验收

每次变更先按[性能回归与交付判定](performance-regression.md)采集基线，在更新安装版或进入发布验收前完成最终对照。

依赖准备阶段可使用网络，应用运行不需要开发服务器。使用 Go 1.27.4、Node 26、npm 11 和 Wails CLI v3.1.0。编译 macOS 应安装 Xcode 和命令行工具。依赖由 go.sum 与 frontend/package-lock.json 锁定。

## 两个平台的准备

```sh
go mod download
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
wails3 generate bindings -f "-tags bindings" -ts -i -noevents -noindex ./cmd/tokquill
npm ci --prefix frontend --no-audit --no-fund
npm test --prefix frontend
npm run build --prefix frontend
go test ./...
go vet ./...
```

将 Go bin 目录加入 PATH。只开发 CLI 可以跳过 Node 和 Wails CLI，直接运行 `go run ./cmd/tokquill --help`。默认开发编译不含窗口，双入口应用使用 production 标签。

## macOS

```sh
go test -race ./...
./scripts/package-macos.sh
bin/TokQuill.app/Contents/MacOS/tokquill --json status
```

生成通用 bin/TokQuill.app。可复制到“应用程序”后打开。无参数构建使用 ad hoc 签名。需要复用钥匙串中的开发证书时，按[本地签名、安装与回退](macos-local-update.md)使用空输出目录和 `--local`。公开分发前另需 Developer ID 签名、公证、票据与新机器验证。不要覆盖现有安装而未备份。

macOS 使用内嵌窗口按钮。Wails 3.1.0 需要通过 WebKit 私有属性关闭 WebView 背景，侧栏才能透出系统材质。仅 `--local` 开发包添加 `private_mac_apis` 构建标签。常规 `production` 和无参数脚本保留不透明回退。公开分发应从常规构建重新打包。

## Windows PowerShell

安装 Microsoft WebView2 Evergreen Runtime。隔离环境由管理员提供[离线安装包](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution)。应用只预检，不自动下载。用 `./scripts/package-windows.ps1 -Arch amd64` 或 `-Arch arm64` 生成图标、清单和 bin 下对应的 exe。开发编译也可在资源准备后直接执行以下命令。

```powershell
$env:CGO_ENABLED = "0"
go build -tags production -ldflags="-H windowsgui" -o .\tokquill.exe ./cmd/tokquill
$p = Start-Process .\tokquill.exe -ArgumentList '--json','status' -Wait -PassThru -RedirectStandardOutput result.json
$p.ExitCode
```

使用 [AttachConsole](https://learn.microsoft.com/en-us/windows/console/attachconsole) 连接父控制台，保留现有输出管道。需实机核验 PowerShell 与 cmd 的等待、中文路径、重定向和错误码。Windows 构建未做发行签名。

## 卸载与保留

退出窗口与扫描进程后删除应用包或 exe。用户工作区默认在 macOS 的 ~/Library/Application Support/TokQuill 或 Windows 的 %LOCALAPPDATA%\TokQuill。信任库 TokQuillHost 与工作区同级。更换工作区不迁移授权。删除应用不会移除统计、授权或插件副本。需要停止插件执行时先撤销信任。不要清理源日志。

## 更新应用图标

欢迎页直接引用 `build/icon.svg`。更新矢量稿后，将它按原始尺寸离线渲染为 1024 × 1024 透明 PNG，保留遮罩和阴影。把临时 PNG 路径传给 Wails 3.1.0，提交 SVG 和两种平台资源。日常打包直接读取已生成的资源。

```sh
wails3 generate icons -input "$png" -macfilename build/icon.icns -windowsfilename build/icon.ico
```

## 发布门禁

- 逐平台实测原生窗口、空工作区、拒绝目录、改授权、会话真实版本、插件超时和休眠恢复。
- 断网启动、联网时按应用进程、WebView、外部插件分别抓包。运行时的自有网络活动须单独归因。
- 检查可执行文件架构、图标、系统下限、签名和安装卸载。旧库不得直接写入，迁移需额外脱敏证据和对账。
- 使用独立合成工作区运行 `python3 scripts/benchmark.py <二进制>`，指标只对相应硬件、版本及数据分布有效。
