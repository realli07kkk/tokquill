#!/bin/sh
# 默认构建仍使用 ad hoc。只有显式指定 --local 才使用钥匙串中的开发证书。
set -eu

fail() {
  printf '%s\n' "$1" >&2
  exit 1
}

out=bin
identity=-
tags=production
if [ "$#" -gt 0 ]; then
  [ "$1" = --local ] && [ "$#" -le 2 ] || fail '用法：package-macos.sh [--local [已签名的参考应用]]'
  # Wails 3.1 的透明 WebView 使用私有属性，仅本机开发包启用。
  tags=production,private_mac_apis
  [ -n "${OUT_DIR:-}" ] && [ -d "$OUT_DIR" ] || fail '本地签名需要指定已创建的空目录 OUT_DIR'
  out=$(cd "$OUT_DIR" && pwd -P)
  contents=$(ls -A "$out")
  [ -z "$contents" ] || fail 'OUT_DIR 必须为空，避免复用旧产物'

  identity=${MAC_SIGN_IDENTITY:-}
  if [ "$#" -eq 2 ]; then
    [ -z "$identity" ] || fail '参考应用和 MAC_SIGN_IDENTITY 只能指定一项'
    [ -d "$2/Contents" ] || fail '参考应用无效'
    codesign --verify --all-architectures --deep --strict "$2"
    # 只取签名叶证书的指纹。参考应用的标识和权限不带入新包。
    certs=$(mktemp -d)
    trap 'rm -f "$certs"/leaf-*; rmdir "$certs"' EXIT
    codesign -d --extract-certificates="$certs/leaf-" "$2" 2>/dev/null
    [ -s "$certs/leaf-0" ] || fail '参考应用没有可用的签名证书'
    identity=$(shasum -a 1 "$certs/leaf-0" | awk '{print toupper($1)}')
  fi
  case "$identity" in
    *[!0-9a-fA-F]*) fail '本地签名需要证书的 40 位十六进制指纹' ;;
  esac
  [ "${#identity}" -eq 40 ] || fail '请指定参考应用或设置 MAC_SIGN_IDENTITY 为证书指纹'
  requirement="certificate leaf = H\"$identity\""
  if [ "$#" -eq 2 ]; then
    codesign --verify --all-architectures --strict -R="$requirement" "$2" 2>/dev/null ||
      fail '参考应用各架构的证书不一致或签名验证失败'
  fi
  security find-identity -v -p codesigning |
    awk -v id="$identity" 'toupper($2) == toupper(id) { found=1 } END { exit !found }' ||
    fail '钥匙串中没有匹配的有效代码签名身份'
fi

cd "$(dirname "$0")/.."
app="$out/TokQuill.app"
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
  GOARCH="$arch" CC="clang -arch $cpu" go build -trimpath -tags "$tags" \
    -ldflags="-s -w -extldflags=-mmacosx-version-min=13.0" -o "$out/tokquill-darwin-$arch" ./cmd/tokquill
done
binary="$app/Contents/MacOS/tokquill"
lipo -create "$out/tokquill-darwin-arm64" "$out/tokquill-darwin-amd64" -output "$binary"
for cpu in arm64 x86_64; do
  lipo "$binary" -verify_arch "$cpu"
done
if [ "$identity" = - ]; then
  codesign --force --sign - "$app"
else
  codesign --force --timestamp=none --sign "$identity" "$app" 2>/dev/null ||
    fail '签名失败，请检查钥匙串中的证书、私钥和访问授权'
  codesign --verify --all-architectures --strict -R="$requirement" "$app" 2>/dev/null ||
    fail '候选包签名证书与指定身份不符'
fi
codesign --verify --all-architectures --deep --strict "$app"
lipo -info "$binary"
