"""在同机采集和比较 TokQuill 回归样本。只在本机离线运行，不修改基线文件。"""
import argparse
import json
import math
import os
from pathlib import Path
import platform
import re
import statistics
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
VERSION = 1
# 每个指标的样本数、相对波动和绝对波动。计数不得增加，波动仅用于筛查噪声。
RULES = {
    "cache_writes": (1, 0, 0),
    "checkpoint_batches": (1, 0, 0),
    "page_lookups": (1, 0, 0),
    "cache_misses": (1, 0, 0),
    "history_ms": (25, .10, .3),
    "group_ms": (25, .10, .3),
    "history_bytes": (25, .03, 0),
    "scan_bytes": (5, .05, 0),
    "projects_bytes": (5, .05, 0),
    "warm_scan_bytes": (5, .05, 0),
    "dom_nodes": (1, .02, 0),
    "js_heap_bytes": (1, .05, 0),
}
TAIL = (.20, 1.0)


def run(*command):
    env = dict(os.environ, GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", npm_config_offline="true")
    result = subprocess.run(command, cwd=ROOT, env=env, capture_output=True, text=True, timeout=300)
    if result.returncode:
        raise ValueError(f"{command[0]} {command[1]} 执行失败，请单独运行对应测试检查环境或断言")
    return result.stdout.strip()


def validate(report):
    if report.get("version") != VERSION or set(report["samples"]) != set(RULES):
        raise ValueError("基线版本不一致或指标不完整")
    env = report.get("environment")
    if not isinstance(env, list) or len(env) != 5 or not all(isinstance(x, str) and x for x in env):
        raise ValueError("缺少可比较的环境信息")
    if not re.fullmatch(r"[a-f0-9]{4,64}", report.get("head", "")) or type(report.get("dirty")) is not bool:
        raise ValueError("缺少工作区基线信息")
    for name, (count, _, _) in RULES.items():
        values = report["samples"][name]
        if not isinstance(values, list) or len(values) != count or any(
            type(v) not in (float, int) or not math.isfinite(v) or v <= 0 for v in values
        ):
            raise ValueError(f"{name} 样本无效或数量不符")


def collect():
    print("执行离线存储、扫描、请求和桌面回归…", flush=True)
    run(sys.executable, "-B", "scripts/test_performance.py")
    go = run("go", "test", "-p", "1", "-count=1", "-tags", "performance", "-v",
             "./internal/storage", "./internal/ingest", "./internal/service", "./internal/desktop")
    run("node", "--test", *sorted(str(f) for f in (ROOT / "frontend/tests").glob("*.test.ts")))
    ui = run("node", "frontend/tests/desktop.mjs", "--perf")
    browser = re.search(r"^PERF_BROWSER (\S+)$", ui, re.M)
    if not browser:
        raise ValueError("未取得浏览器版本")
    samples = {}
    for key, value in re.findall(r"\bPERF (\w+) ([0-9.]+)$", go + "\n" + ui, re.M):
        samples.setdefault(key, []).append(float(value))
    return {
        "version": VERSION,
        "environment": [platform.system(), platform.machine(), run("go", "version"),
                        run("node", "--version"), browser[1]],
        "head": run("git", "rev-parse", "--short", "HEAD"),
        "dirty": bool(run("git", "status", "--porcelain")),
        "samples": samples,
    }


def compare(current, baseline=None):
    validate(current)
    if baseline is not None:
        validate(baseline)
        if current["environment"] != baseline["environment"]:
            raise ValueError("运行环境不同，须在相同环境重测两版")
    failed = []
    for key, (_, tolerance, floor) in RULES.items():
        values = current["samples"][key]
        checks = [(key, statistics.median, tolerance, floor)]
        if key.endswith("_ms"):
            checks.append((key + "_p95", lambda v: sorted(v)[math.ceil(.95 * len(v)) - 1], *TAIL))
        for label, stat, relative, absolute in checks:
            value = stat(values)
            if baseline is None:
                print(f"{label:24} {value:.3f}")
                continue
            before = stat(baseline["samples"][key])
            over = value - before > max(before * relative, absolute)
            if over:
                failed.append(label)
            print(f"{label:24} {before:.3f} → {value:.3f}  {value/before-1:+.1%}" + ("  超限" if over else ""))
    return failed


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, help="本次结果，必须是仓库外的新文件")
    parser.add_argument("--baseline", type=Path, action="append", default=[],
                        help="变更前采集的 JSON，可重复指定以同时核对长期基线")
    args = parser.parse_args()
    if args.output.exists() or args.output.resolve().is_relative_to(ROOT):
        parser.error("请选择仓库外尚不存在的输出文件")
    references = []
    for path in args.baseline:
        reference = json.loads(path.read_text(encoding="utf-8"))
        validate(reference)
        references.append(reference)
    current = collect()
    validate(current)
    with args.output.open("x", encoding="utf-8") as f:
        json.dump(current, f, indent=2)
    failed = []
    if not references:
        compare(current)
        print("已记录样本，尚未比较。")
        return 0
    for i, reference in enumerate(references, 1):
        print(f"基线 {i}  {reference['head']}  dirty={reference['dirty']}")
        failed.extend(compare(current, reference))
    if failed:
        print("性能回归未通过，保留原基线并排查超限指标。", file=sys.stderr)
        return 1
    print("自动比较未发现超限，仍须核对受影响场景。")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, KeyError, TypeError, AttributeError, subprocess.TimeoutExpired) as exc:
        print(str(exc) if type(exc) is ValueError else "性能回归未完成，请检查输入文件与离线测试环境。", file=sys.stderr)
        sys.exit(2)
