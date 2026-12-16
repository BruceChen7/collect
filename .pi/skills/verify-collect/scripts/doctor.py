#!/usr/bin/env python3
import argparse
import json
import os
import shutil
import subprocess
import sys
from pathlib import Path

from common import (
    app_dirs,
    automation_call,
    load_session,
    read_automation_yaml,
    repo_root,
)


def pid_alive(pid):
    try:
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False


def preflight():
    ok = True
    print("check: mise on PATH")
    if not shutil.which("mise"):
        print("fail: mise not found on PATH")
        return 1
    version = subprocess.run(
        ["mise", "exec", "--", "nsgo", "version"],
        cwd=repo_root(),
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
    )
    print("ok: " + version.stdout.strip().splitlines()[0] if version.returncode == 0 else "fail: nsgo unavailable")
    if version.returncode != 0:
        print(version.stdout)
        ok = False
    existing = repo_root() / ".nsgo" / "automation.yaml"
    if existing.exists():
        print(f"note: repo root has an active dev session file {existing}; launch.py uses a disposable project copy")
    return 0 if ok else 1


def main():
    parser = argparse.ArgumentParser(description="Read-only health check for a Collect verification run")
    parser.add_argument("run_dir", nargs="?", help="verification run directory; omit for preflight checks")
    args = parser.parse_args()
    if not args.run_dir:
        raise SystemExit(preflight())

    run_dir = Path(args.run_dir).expanduser().resolve()
    session = load_session(run_dir)
    checks = []

    def check(name, condition, detail=""):
        checks.append(bool(condition))
        status = "ok" if condition else "FAIL"
        print(f"{status}: {name}" + (f" ({detail})" if detail else ""))

    dev_pid = int(session.get("dev_pid", 0))
    check("dev process alive", dev_pid > 0 and pid_alive(dev_pid), f"pid {dev_pid}")

    project_dir = Path(session.get("project_dir", ""))
    session_file = Path(session.get("session_file", ""))
    check("project copy exists", project_dir.is_dir(), str(project_dir))
    check("automation session file exists", session_file.is_file(), str(session_file))

    if session_file.is_file():
        try:
            auto = read_automation_yaml(session_file)
            check("automation url matches port", auto["url"].endswith(f":{session['port']}"), auto["url"])
            check("automation pid matches launched process", int(auto.get("pid", 0)) == dev_pid)
        except Exception as exc:
            check("automation session readable", False, str(exc))

    status = None
    try:
        status = automation_call(run_dir, "status", timeout=5)
        check("app connected", status.get("app") is True)
        check("build finished", status.get("building") is False)
        check("target is native", status.get("target") == "native", str(status.get("target")))
        check("app run count >= 1", int(status.get("run", 0)) >= 1, f"run {status.get('run')}")
    except Exception as exc:
        check("status answers", False, str(exc))

    try:
        windows = automation_call(run_dir, "windows", timeout=5).get("windows", [])
        main = next((w for w in windows if w.get("title") == "collect"), None)
        check("collect window exists", main is not None, str([(w.get("id"), w.get("title")) for w in windows]))
        if main:
            check("window is 1240x800", main.get("width") == 1240 and main.get("height") == 800,
                  f"{main.get('width')}x{main.get('height')}")
    except Exception as exc:
        check("windows answer", False, str(exc))

    try:
        snap = automation_call(run_dir, "snapshot", timeout=5).get("text", "")
        check("ready screen shows", "统一收藏箱" in snap and "COLLECT" in snap)
        check("search and source controls show", "id=search" in snap and "id=sourceTabs" in snap)
    except Exception as exc:
        check("snapshot answers", False, str(exc))

    data_dir, _, _ = app_dirs(session["app_id"])
    check("app data directory exists", data_dir.is_dir(), str(data_dir))

    if all(checks):
        print("doctor: healthy")
        return
    raise SystemExit(1)


if __name__ == "__main__":
    main()
