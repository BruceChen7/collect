#!/usr/bin/env python3
import argparse
import json
import os
import shutil
import signal
import socket
import subprocess
import sys
import time
from pathlib import Path

from common import (
    AutomationError,
    app_dirs,
    automation_call,
    is_transient,
    repo_root,
)


def free_port():
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def kill_group(pgid):
    try:
        os.killpg(pgid, signal.SIGTERM)
    except ProcessLookupError:
        return
    deadline = time.time() + 5
    while time.time() < deadline:
        try:
            os.killpg(pgid, 0)
        except ProcessLookupError:
            return
        time.sleep(0.2)
    try:
        os.killpg(pgid, signal.SIGKILL)
    except ProcessLookupError:
        pass


def wait_ready(run_dir, proc, timeout):
    deadline = time.time() + timeout
    last = "no response"
    while time.time() < deadline:
        if proc.poll() is not None:
            raise RuntimeError(f"nsgo dev exited early with code {proc.returncode}")
        session_file = run_dir / "project" / ".nsgo" / "automation.yaml"
        if session_file.exists():
            try:
                status = automation_call(run_dir, "status", timeout=5)
                if status.get("app") and not status.get("building"):
                    snap = automation_call(run_dir, "snapshot", timeout=5)
                    text = snap.get("text", "")
                    if "统一收藏箱" in text and "COLLECT" in text:
                        return status
                    last = "app connected but ready screen not shown"
                else:
                    last = json.dumps(status, ensure_ascii=False)
            except Exception as exc:
                last = str(exc)
        time.sleep(0.5)
    raise RuntimeError(f"app not ready after {timeout}s: {last}")


def main():
    parser = argparse.ArgumentParser(description="Launch Collect in an isolated verification run")
    parser.add_argument("run_dir", nargs="?", help="evidence/run directory (default under .pi/verification/collect)")
    parser.add_argument("--timeout", type=int, default=90, help="seconds to wait for the app to be ready")
    args = parser.parse_args()

    root = repo_root()
    if args.run_dir:
        run_dir = Path(args.run_dir).expanduser().resolve()
    else:
        run_dir = root / ".pi/verification/collect" / time.strftime("run-%Y%m%d-%H%M%S")
    if (run_dir / "session.json").exists():
        raise SystemExit(f"error: {run_dir} already contains session.json; use a new run directory")
    run_dir.mkdir(parents=True, exist_ok=True)

    if not shutil.which("mise"):
        raise SystemExit("error: mise is required on PATH")

    version = subprocess.run(
        ["mise", "exec", "--", "nsgo", "version"],
        cwd=root,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
    )
    if version.returncode != 0:
        raise SystemExit(f"error: mise exec -- nsgo version failed:\n{version.stdout}")

    project = run_dir / "project"
    if project.exists():
        shutil.rmtree(project)
    ignore = shutil.ignore_patterns(".git", ".nsgo", "dist", ".pi", ".DS_Store")
    shutil.copytree(root, project, ignore=ignore)

    app_id = f"dev.nsgo.collect.verify.v{int(time.time())}p{os.getpid()}"
    data_dir, cache_dir, logs_dir = app_dirs(app_id)
    port = free_port()
    dev_log = run_dir / "dev.log"

    env = os.environ.copy()
    for key in ("RAINDROP_TOKEN", "COLLECT_TELEGRAM_EXPORT"):
        env.pop(key, None)

    command = [
        "mise",
        "exec",
        "--",
        "nsgo",
        "dev",
        "-automation",
        "-id",
        app_id,
        "-port",
        str(port),
        "-hot-reload=false",
        "-target",
        "native",
    ]
    log_file = dev_log.open("wb")
    proc = subprocess.Popen(
        command,
        cwd=project,
        env=env,
        stdout=log_file,
        stderr=subprocess.STDOUT,
        start_new_session=True,
    )
    log_file.close()

    session = {
        "run_dir": str(run_dir),
        "app_id": app_id,
        "port": port,
        "project_dir": str(project),
        "session_file": str(project / ".nsgo" / "automation.yaml"),
        "data_dir": str(data_dir),
        "cache_dir": str(cache_dir),
        "logs_dir": str(logs_dir),
        "dev_pid": proc.pid,
        "dev_pgid": proc.pid,
        "dev_log": str(dev_log),
        "started_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
    }
    session_path = run_dir / "session.json"
    session_path.write_text(json.dumps(session, ensure_ascii=False, indent=2) + "\n")
    session_path.chmod(0o600)

    try:
        status = wait_ready(run_dir, proc, args.timeout)
    except Exception as exc:
        print(f"error: launch failed: {exc}", file=sys.stderr)
        try:
            tail = dev_log.read_text(errors="replace").splitlines()[-30:]
            print("\n".join(tail), file=sys.stderr)
        finally:
            kill_group(proc.pid)
            for path in (project, data_dir, cache_dir, logs_dir):
                shutil.rmtree(path, ignore_errors=True)
        raise SystemExit(1)

    print(f"launched run: {run_dir}")
    print(f"app_id: {app_id}")
    print(f"port: {port}")
    print(f"session: {session_path}")
    print(f"status: {json.dumps(status, ensure_ascii=False)}")


if __name__ == "__main__":
    main()
