#!/bin/sh
# 只验证本地签名模式的前置条件。临时副本不含应用源码，不依赖个人证书。
set -eu
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/scripts" "$work/out" "$work/used"
cp "$(dirname "$0")/package-macos.sh" "$work/scripts/"
cd "$work"
printf 'keep\n' > used/.existing
unset MAC_SIGN_IDENTITY OUT_DIR
reject() {
  expected=$1
  shift
  if "$@" >output 2>&1; then
    echo '应拒绝无效的本地签名请求' >&2
    exit 1
  fi
  grep -Fq "$expected" output
  test ! -e bin && test -z "$(ls -A out)"
}

package=./scripts/package-macos.sh
reject '用法' "$package" --unknown
reject 'OUT_DIR' "$package" --local
reject '必须为空' env OUT_DIR="$work/used" "$package" --local
test "$(cat used/.existing)" = keep
export OUT_DIR="$work/out"
reject '请指定参考应用' "$package" --local
reject '40 位' env MAC_SIGN_IDENTITY=- "$package" --local
reject '40 位' env MAC_SIGN_IDENTITY=invalid "$package" --local
reject '参考应用无效' "$package" --local ./absent.app
reject '只能指定一项' env MAC_SIGN_IDENTITY=invalid "$package" --local ./absent.app
echo '本地签名参数和输出目录保护通过'
