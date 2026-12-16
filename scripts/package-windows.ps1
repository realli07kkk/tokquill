param([ValidateSet('amd64','arm64')][string]$Arch = 'amd64')
$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..')
$env:CGO_ENABLED = '0'
$env:GOARCH = $Arch
$Resource = "cmd/tokquill/icon_windows_$Arch.syso"
wails3 generate syso -arch $Arch -icon build/icon.ico -manifest build/windows.manifest -info build/info.json -out $Resource
if ($LASTEXITCODE -ne 0) { throw "生成 Windows 资源失败" }
New-Item -ItemType Directory -Path "bin/windows-$Arch" -Force | Out-Null
go build -trimpath -tags production -ldflags="-s -w -H windowsgui" -o "bin/windows-$Arch/tokquill.exe" ./cmd/tokquill
if ($LASTEXITCODE -ne 0) { throw "编译失败" }
