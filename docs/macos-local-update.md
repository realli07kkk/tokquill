# macOS 本地证书签名、安装与回退

本文适用于维护者在自己的 Mac 上安装 TokQuill。示例从仓库根目录执行。使用系统钥匙串里的有效代码签名身份，私钥留在钥匙串中。文档、脚本和提交记录中不要填写证书名称、指纹、Team ID、个人路径或签名工具的原始输出。

## 每次变更后的本机更新

按[开发规范](../AGENTS.md)，每次任务的所有变更完成验证后（无需先执行 `git commit`），直接从当前工作区重建前端和 macOS 通用包，按下文流程签名、备份、替换并验证 `/Applications/TokQuill.app`。一次任务有多个模块时，在全部变更验证完成后统一更新一次。交付前若又有变更，重新打包更新到最终工作区状态。

只生成构建目录里的应用包仍未完成安装。构建或签名失败时保留原安装，替换后验收失败时按回退流程恢复并说明实际安装版本。

## 选择打包方式

| 用途 | 入口 | 结果 |
| --- | --- | --- |
| 日常编译检查 | `./scripts/package-macos.sh` | `bin/TokQuill.app`，始终使用 ad hoc |
| 首次安装时复用已有应用的证书 | `./scripts/package-macos.sh --local "$reference"` | 从可信参考应用确定签名身份 |
| 更新已有开发版 | `./scripts/package-macos.sh --local /Applications/TokQuill.app` | 沿用已安装版本的签名证书 |
| 手动选择本机身份 | 设置 `MAC_SIGN_IDENTITY` 后执行 `./scripts/package-macos.sh --local` | 按完整证书指纹选择身份 |

本地模式要求 `OUT_DIR` 指向空目录，生成 `$OUT_DIR/TokQuill.app`。脚本只构建和校验，不自动替换已安装的应用。证书模式使用 `--timestamp=none`，不执行公证。用于公开分发时另行走[发布验收](build.md#发布门禁)。

## 1. 检查并准备前端

先确认[性能回归](performance-regression.md)的变更前基线、最终对照和受影响场景均已核验。按[构建说明](build.md)准备好本机依赖和绑定。打包使用当前 `frontend/dist`，每次更新前先重建。在同一个终端中依次执行，任何步骤失败都先停止安装。

```sh
npm test --prefix frontend &&
  npm run build --prefix frontend &&
  ./scripts/test-macos-signing.sh &&
  go vet ./... && go test ./... && go test -race ./...
```

## 2. 生成候选包

**优先复用现有证书。** 更新时直接使用下面的默认值。首次安装时，将 `reference` 改成另一款由自己签名且可信的本机应用路径。不要选择临时签名包或未知来源的应用。

```sh
installed=/Applications/TokQuill.app
reference="$installed"
build_dir=$(mktemp -d)
candidate="$build_dir/TokQuill.app"
unset MAC_SIGN_IDENTITY
OUT_DIR="$build_dir" ./scripts/package-macos.sh --local "$reference"
```

脚本校验参考包，读取公开叶证书，确认所有架构的证书一致，并在钥匙串中按指纹精确匹配有效身份。TokQuill 使用自己的 Bundle ID 和权限，不继承参考应用的授权。证书缺失、私钥不可用或校验失败时，不会回落到临时签名。

**也可以手动指定指纹。** 仅在本机查看 `security find-identity -v -p codesigning`，选择能用于本地开发的证书。将以下命令作为上面构建步骤的替代，按提示输入 40 位十六进制指纹，不把真实值写入命令历史。

```sh
installed=/Applications/TokQuill.app
build_dir=$(mktemp -d)
candidate="$build_dir/TokQuill.app"
(
  printf '输入本机开发证书指纹并回车\n'
  IFS= read -r identity &&
    MAC_SIGN_IDENTITY="$identity" OUT_DIR="$build_dir" ./scripts/package-macos.sh --local
)
```

两种方式只选一种。钥匙串中有多个同名身份时，不按名称或列表顺序猜测。使用新证书或从 ad hoc 版本切换前，需要单独核对签名要求和既有授权。

## 3. 校验并备份

以下信息仅在本机查看。分别对候选包和已安装的 **TokQuill** 做校验。首次安装没有旧包时只检查候选包。

```sh
verify_tokquill() {
  codesign --verify --all-architectures --deep --strict "$1" || return 1
  codesign --verify --all-architectures --strict \
    -R='identifier "io.github.realli07kkk.tokquill"' "$1" || return 1
  for arch in arm64 x86_64; do
    lipo "$1/Contents/MacOS/tokquill" -verify_arch "$arch" || return 1
    codesign -dvv --arch "$arch" -r- "$1" || return 1
    codesign -d --arch "$arch" --entitlements - "$1" || return 1
  done
}
verify_tokquill "$candidate"
if [ -d "$installed" ]; then verify_tokquill "$installed"; fi
```

逐架构检查 Identifier、签名身份、Team ID、designated requirement 和 entitlements。当前本地构建没有附加 entitlements。不同应用的 Identifier 和签名要求应分别判断。更新同一个应用时若有非预期差异，保留旧包并查明原因。

更新前退出旧进程，确认下面的 `pgrep` 没有输出，再备份旧包。首次安装跳过备份。备份目录请选择本机可长期保留、不会入库的位置。

```sh
pgrep -f '^/Applications/TokQuill[.]app/Contents/MacOS/tokquill([[:space:]]|$)'
if [ -d "$installed" ]; then
  backup_dir="$HOME/Library/Application Support/TokQuill Backups"
  backup="$backup_dir/TokQuill-$(date +%Y%m%d-%H%M%S).app.zip"
  mkdir -p "$backup_dir" && test ! -e "$backup" &&
    ditto -c -k --sequesterRsrc --keepParent "$installed" "$backup" &&
    unzip -tq "$backup"
fi
```

备份 ZIP 只含应用包。若升级涉及不兼容的数据迁移，先停写并单独保全迁移前工作区及信任配置。不要用旧版程序直接写入迁移后的数据库。

## 4. 安装并验收

首次安装可使用下面的命令。若目标已经存在，包括符号链接，停止并按更新流程处理。

```sh
test ! -e "$installed" && test ! -L "$installed" &&
  ditto "$candidate" "$installed"
```

更新已有版本时，在 Finder 中打开 `$build_dir`，复制完整的 `TokQuill.app` 到“应用程序”并选择“替换”。不要只复制可执行文件或将新旧目录合并。

安装完成后重新校验，与本次候选包逐字节比对，并核对两个架构内嵌的基线 Git 提交号及工作区修改标记（打包更新不要求先提交；工作区有未提交改动时为 `vcs.modified=true`，干净提交时为 `vcs.modified=false`）。以下命令只在临时工作区验收，不自动启用来源。需要测试扫描时，仅授权临时目录内的合成样本。

```sh
verify_installed_revision() (
  revision=$(git rev-parse HEAD) || exit 1
  if [ -n "$(git status --porcelain)" ]; then
    expected_modified=true
  else
    expected_modified=false
  fi
  for arch in arm64 x86_64; do
    slice="$build_dir/installed-$arch"
    lipo "$installed/Contents/MacOS/tokquill" -thin "$arch" -output "$slice" || exit 1
    go version -m "$slice" | grep -Fq "vcs.revision=$revision" || exit 1
    go version -m "$slice" | grep -Fq "vcs.modified=$expected_modified" || exit 1
  done
)

verify_tokquill "$installed" &&
  cmp "$candidate/Contents/MacOS/tokquill" "$installed/Contents/MacOS/tokquill" &&
  cmp "$candidate/Contents/_CodeSignature/CodeResources" "$installed/Contents/_CodeSignature/CodeResources" &&
  verify_installed_revision &&
  sandbox=$(mktemp -d) &&
  HOME="$sandbox" CFFIXED_USER_HOME="$sandbox" TOKQUILL_DATA_DIR="$sandbox/work" \
    "$installed/Contents/MacOS/tokquill"
```

窗口打开期间在另一终端运行上面的 `pgrep`，核对进程从安装目录启动。确认首次打开显示未启用来源，进入 Agent 页后所有内置来源均停用。退出测试实例，再从“应用程序”正常打开。验收后清理临时构建和测试目录，保留升级备份。

## 5. 回退

退出新版。将备份解压到新的空目录，以解压出的包作为候选包，重新校验、整包替换和比对。

```sh
restore_dir=$(mktemp -d)
candidate="$restore_dir/TokQuill.app"
ditto -x -k "$backup" "$restore_dir" && verify_tokquill "$candidate"
```

若涉及不兼容的数据迁移，先保全现状并恢复对应的迁移前快照。首次安装没有旧包时，退出并移除本次安装的应用包即可。工作区、信任库和源日志均独立保留。
