"""从独立模块为一个目标平台组装本地合成插件包，不安装、不授信。"""
from pathlib import Path
import argparse
import hashlib
import json
import os
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]


def assemble(output: Path, target: str):
    system, arch = target.split("-")
    entry = "toy.exe" if system == "windows" else "toy"
    manifest = json.loads((ROOT / "testdata/manifest.example.json").read_text(encoding="utf-8"))
    env = dict(os.environ, GOWORK="off", GOPROXY="off", GOTOOLCHAIN="local",
               CGO_ENABLED="0", GOOS=system, GOARCH=arch)
    output.parent.mkdir(parents=True, exist_ok=True)
    if output.exists():
        raise SystemExit("输出位置已存在，请指定新目录。")
    with tempfile.TemporaryDirectory(dir=output.parent) as temp:
        stage = Path(temp) / "package"
        stage.mkdir(mode=0o700)
        exe = stage / entry
        subprocess.run(["go", "build", "-trimpath", "-o", str(exe), "."],
                       cwd=ROOT / "examples/toy", check=True, env=env)
        digest = hashlib.sha256(exe.read_bytes()).digest()
        manifest.update(platform=target, entry=entry, entry_sha256=digest.hex())
        raw = (json.dumps(manifest, indent=2) + "\n").encode("utf-8")
        (stage / "plugin.json").write_bytes(raw)
        stage.rename(output)
    print(hashlib.sha256(raw + bytes(1) + digest).hexdigest())


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("output", type=Path)
    parser.add_argument("--target", choices=["darwin-arm64", "darwin-amd64",
                                             "windows-amd64", "windows-arm64"])
    opts = parser.parse_args()
    platform = opts.target or "-".join(subprocess.check_output(
        ["go", "env", "GOOS", "GOARCH"], text=True).split())
    if platform not in ("darwin-arm64", "darwin-amd64", "windows-amd64", "windows-arm64"):
        parser.error("请通过 --target 指定 Windows 或 macOS 平台")
    assemble(opts.output.resolve(), platform)
