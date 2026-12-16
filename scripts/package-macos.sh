#!/bin/sh
# 使用已构建的前端资源。默认只做本地临时签名。
set -eu
cd "$(dirname "$0")/.."
app=bin/TokQuill.app
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp build/Info.plist "$app/Contents/Info.plist"
cp build/icon.icns "$app/Contents/Resources/icon.icns"
export CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=13.0
export CGO_CFLAGS=-mmacosx-version-min=13.0 CGO_LDFLAGS=-mmacosx-version-min=13.0
for arch in arm64 amd64; do
  case "$arch" in
    arm64) cpu=arm64 ;;
    amd64) cpu=x86_64 ;;
  esac
  GOARCH="$arch" CC="clang -arch $cpu" go build -trimpath -tags production \
    -ldflags="-s -w -extldflags=-mmacosx-version-min=13.0" -o "bin/tokquill-darwin-$arch" ./cmd/tokquill
done
lipo -create bin/tokquill-darwin-arm64 bin/tokquill-darwin-amd64 -output "$app/Contents/MacOS/tokquill"
codesign --force --sign - "$app"
codesign --verify --strict "$app"
lipo -info "$app/Contents/MacOS/tokquill"
