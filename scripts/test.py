"""本机测试入口。所有运行数据都在仓库中，外部站点和生产配置不参与。"""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import signal
import time
from collections import Counter, defaultdict, deque

sys.dont_write_bytecode = True
from local_qb import local_pair, executable

ROOT = Path(__file__).resolve().parents[1]
WEB = ROOT / "webui"
OUTPUT = ROOT / "tests" / "output"
TOOLS = ROOT / "dist" / "test-tools"
LOCAL = ROOT / "tests" / "config.local.json"


def environment(work):
    env = {k: v for k, v in os.environ.items()
           if not k.upper().startswith(("NEXUSBRIDGE_", "QBT_", "NB_TEST_"))}
    for key in ("GOOS", "GOARCH", "GOFLAGS", "GOTMPDIR", "PLAYWRIGHT_HTML_OUTPUT_DIR",
                "PLAYWRIGHT_JSON_OUTPUT_NAME", "PLAYWRIGHT_JSON_OUTPUT_FILE", "FORCE_COLOR", "NO_COLOR"):
        env.pop(key, None)
    for key in ("TEMP", "TMP", "TMPDIR", "GOTMPDIR"):
        env[key] = str(work)
    env.update(NB_TEST_ROOT=str(work), GOCACHE=str(TOOLS / "go-cache"),
               PYTHONDONTWRITEBYTECODE="1", NO_PROXY="localhost,127.0.0.1,::1",
               no_proxy="localhost,127.0.0.1,::1", GOPROXY="off", GOTOOLCHAIN="local",
               PLAYWRIGHT_BROWSERS_PATH=str(TOOLS / "playwright"), PLAYWRIGHT_HTML_OPEN="never")
    return env


def require(binary):
    found = shutil.which(binary)
    if not found and binary == "go" and LOCAL.is_file():
        configured = json.loads(LOCAL.read_text(encoding="utf-8-sig")).get("go")
        if configured:
            found = shutil.which(configured)
    if not found:
        raise RuntimeError(f"缺少 {binary}，请先加入 PATH")
    return found


def go_suite(env, *args):
    command = [require("go"), "test", "-json", "-count=1", *args]
    counts = Counter()
    messages = defaultdict(lambda: deque(maxlen=80))
    with subprocess.Popen(command, cwd=ROOT, env=env, stdout=subprocess.PIPE,
                          text=True, encoding="utf-8", errors="replace") as proc:
        for line in proc.stdout:
            event = json.loads(line)
            test = event.get("Test", "")
            action = event["Action"]
            if test and action in ("pass", "fail", "skip"):
                if "/" not in test:
                    counts[action] += 1
                elif action == "skip":
                    counts["skipped_subtests"] += 1
                print(f"  {action:4} {test}", flush=True)
                if action != "pass":
                    print("".join(messages[test]), end="", flush=True)
                messages.pop(test, None)
            if action in ("output", "build-output"):
                output = event.get("Output", "")
                if test:
                    messages[test].append(output)
                elif not output.startswith(("ok  ", "? ", "PASS", "FAIL")):
                    print(output, end="", flush=True)
        code = proc.wait()
    if code:
        for test, output in messages.items():
            if output:
                print(f"未正常结束：{test}\n{''.join(output)}", file=sys.stderr)
    print(f"Go 顶层用例：通过 {counts['pass']}，失败 {counts['fail']}，跳过 {counts['skip']}")
    if code or not counts["pass"] or counts["skip"] or counts["skipped_subtests"]:
        raise RuntimeError(f"必需的 Go 用例未全部通过，进程退出码 {code}")


def web_build(env):
    node = require("node")
    for exe, args in (("vue-tsc/bin/vue-tsc.js", ["--noEmit"]), ("vite/bin/vite.js", ["build"])):
        path = WEB / "node_modules" / exe
        if not path.is_file():
            raise RuntimeError("缺少前端依赖，请先在 webui 运行 pnpm install --frozen-lockfile")
        subprocess.run([node, str(path), *args], cwd=WEB, env=env, check=True)


def browser_env(env):
    result = env.copy()
    # 已安装的 Edge 可直接在 Windows 上运行 Playwright，无需再安装浏览器。
    if os.name == "nt" and any((Path(os.environ.get(k, "")) / "Microsoft/Edge/Application/msedge.exe").exists()
                               for k in ("ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA")):
        result["NB_TEST_BROWSER"] = "msedge"
    else:
        node = require("node")
        # 允许复用开发机已安装的 Playwright 浏览器，不在用户目录创建下载缓存。
        probe = "process.exit(require('fs').existsSync(require('@playwright/test').chromium.executablePath())?0:1)"
        if subprocess.run([node, "-e", probe], cwd=WEB, env=result).returncode:
            result.pop("PLAYWRIGHT_BROWSERS_PATH")
            if subprocess.run([node, "-e", probe], cwd=WEB, env=result).returncode:
                raise RuntimeError("缺少 Chromium，见 docs/testing.md 中的项目内浏览器安装命令")
    return result


def browser_results(work):
    stats = json.loads((work / "browser.json").read_text(encoding="utf-8"))["stats"]
    print(f"浏览器用例：通过 {stats['expected']}，失败 {stats['unexpected']}，跳过 {stats['skipped']}")
    if not stats["expected"] or stats["skipped"] or stats["unexpected"] or stats["flaky"]:
        raise RuntimeError("浏览器用例未全部通过")


def run(suite, qb_exe):
    with tempfile.TemporaryDirectory(prefix="run-", dir=OUTPUT) as directory:
        work = Path(directory)
        env = environment(work)
        if suite == "go":
            go_suite(env, "./...")
        elif suite == "build":
            web_build(env)
            # 实际编译嵌入 WebUI 的正式版，验证结束立即清理产物。
            binary = work / ("nexusbridge.exe" if os.name == "nt" else "nexusbridge")
            subprocess.run([require("go"), "build", "-tags=production", "-o", str(binary),
                            "./cmd/nexusbridge"], cwd=ROOT, env=env, check=True)
        else:
            require("go")
            require("ffmpeg")
            pattern = "^TestLocalQBWebUI$" if suite == "web" else "^TestLocalQB"
            with local_pair(work, browser_env(env), executable(qb_exe)) as qa:
                go_suite(qa, "-tags=localqb", "./tests", "-run", pattern, "-timeout=5m")
                browser_results(work)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("suite", choices=["go", "build", "web", "qb", "all"], nargs="?", default="all")
    parser.add_argument("--qb", type=Path, help="本机 qBittorrent 可执行文件")
    args = parser.parse_args()
    for directory in (OUTPUT, TOOLS):
        if not directory.resolve().is_relative_to(ROOT):
            parser.error(f"输出目录必须位于仓库内：{directory}")
        directory.mkdir(parents=True, exist_ok=True)
    # 真实 qB 组包含浏览器场景，全量检查无需再启动一套前后端。
    suites = {
        "all": ["go", "build", "qb"],
        "web": ["build", "web"],
        "qb": ["build", "qb"],
    }.get(args.suite, [args.suite])
    failed = []
    for suite in suites:
        print(f"\n=== {suite} ===", flush=True)
        started = time.monotonic()
        try:
            if suite in ("web", "qb") and "build" in failed:
                raise RuntimeError("构建失败，拒绝复用旧页面")
            run(suite, args.qb)
        except (OSError, ValueError, RuntimeError, subprocess.CalledProcessError) as e:
            print(f"{suite} 失败：{e}", file=sys.stderr)
            failed.append(suite)
        else:
            print(f"{suite} 通过，耗时 {time.monotonic()-started:.1f} 秒", flush=True)
    print("本机检查未连接真实 PT 站点或生产 qB。")
    return int(bool(failed))


if __name__ == "__main__":
    for stream in (sys.stdout, sys.stderr):
        stream.reconfigure(encoding="utf-8", errors="replace")
    signal.signal(signal.SIGTERM, signal.default_int_handler)
    raise SystemExit(main())
