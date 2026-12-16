"""在隔离工作区用合成 Claude Code 事件测量发行二进制。"""
import argparse
import datetime
import json
import math
import os
from pathlib import Path
import statistics
import subprocess
import tempfile
import time

parser = argparse.ArgumentParser()
parser.add_argument("executable", type=Path)
parser.add_argument("--events", type=int, default=1_000_000)
parser.add_argument("--samples", type=int, default=20)
args = parser.parse_args()
app = args.executable.resolve(strict=True)
if args.events < 1 or args.samples < 2:
    parser.error("事件数至少 1，采样次数至少 2")


def benchmark(folder):
    work = folder / "workspace"
    source = folder / "synthetic"
    source.mkdir()
    env = dict(os.environ, HOME=str(folder), LOCALAPPDATA=str(folder), XDG_CONFIG_HOME=str(folder))
    sentinel = "PRIVATE_PAYLOAD_SENTINEL_98317"

    def run(*cmd):
        start = time.perf_counter()
        proc = subprocess.run([app, "--workspace", work, "--json", *cmd], env=env,
                              capture_output=True, timeout=1200)
        elapsed = time.perf_counter() - start
        if proc.returncode or proc.stderr or sentinel.encode() in proc.stdout:
            raise RuntimeError(f"CLI failed at {cmd[0]} ({proc.returncode})")
        return json.loads(proc.stdout)["data"], elapsed

    def measure(*cmd):
        timings = [run(*cmd)[1] * 1000 for _ in range(args.samples)]
        p95 = sorted(timings)[math.ceil(.95 * len(timings)) - 1]
        print(f"{cmd[0]} p50={statistics.median(timings):.1f}ms p95={p95:.1f}ms", flush=True)

    day = datetime.datetime.now(datetime.timezone.utc).date()
    print(f"events={args.events} samples={args.samples} cold status={run('status')[1]*1000:.1f}ms", flush=True)
    measure("status")
    with (source / "data.jsonl").open("w", encoding="utf-8", newline="\n") as log:
        for i in range(args.events):
            date = day - datetime.timedelta(days=i % 60)
            log.write(f'{{"timestamp":"{date}T00:00:00Z","type":"assistant","requestId":"r{i}",'
                      f'"cwd":"project-{i%113}","message":{{"id":"m{i}","role":"assistant",'
                      f'"model":"test-{i%7}","stop_reason":"end_turn","content":"{sentinel}",'
                      '"usage":{"input_tokens":10,"output_tokens":12,"cache_read_input_tokens":70,'
                      '"cache_creation_input_tokens":20}}}\n')
    run("agents", "enable", "builtin.claude-code", "--root", source)
    scan, elapsed = run("rescan")
    if scan["results"][0]["inserted"] != args.events:
        raise RuntimeError("insert count mismatch")
    print(f"scan={elapsed:.2f}s rate={args.events/elapsed:.0f}/s size={(work/'usage.db').stat().st_size}", flush=True)
    print(f"unchanged={run('rescan')[1]*1000:.1f}ms", flush=True)
    if os.name == "posix":
        import resource
        print("ru_maxrss", resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss, flush=True)
    overview = ("overview", "--from", str(day - datetime.timedelta(days=59)),
                "--to", str(day + datetime.timedelta(days=1)), "--group-by", "model")
    result, _ = run(*overview)
    if result["metrics"]["total"]["sum"] != 112 * args.events:
        raise RuntimeError("rollup mismatch")
    measure(*overview)
    measure("recent", "events")
    for p in work.rglob("*"):
        if p.is_file():
            with p.open("rb") as data:
                prev = b""
                while block := data.read(1 << 20):
                    if sentinel.encode() in prev + block:
                        raise RuntimeError("private data in workspace")
                    prev = block[-len(sentinel):]
    print("totals and privacy sentinel OK")


with tempfile.TemporaryDirectory() as tmp:
    benchmark(Path(tmp))
