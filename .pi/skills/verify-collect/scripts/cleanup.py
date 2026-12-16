#!/usr/bin/env python3
import argparse
import os
import shutil
import signal
import time
from pathlib import Path

from common import app_dirs, load_session


def kill_group(pgid):
    try:
        os.killpg(pgid, signal.SIGTERM)
    except ProcessLookupError:
        return False
    deadline = time.time() + 5
    while time.time() < deadline:
        try:
            os.killpg(pgid, 0)
        except ProcessLookupError:
            return True
        time.sleep(0.2)
    try:
        os.killpg(pgid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    return True


def remove_path(path, must_contain):
    path = Path(path)
    if not path.exists():
        return False
    resolved = path.resolve()
    if must_contain not in str(resolved):
        raise SystemExit(f"refusing to remove unexpected path: {resolved}")
    if resolved.is_dir():
        shutil.rmtree(resolved)
    else:
        resolved.unlink()
    return True


def main():
    parser = argparse.ArgumentParser(description="Tear down a Collect verification run while keeping evidence")
    parser.add_argument("run_dir", help="verification run directory")
    args = parser.parse_args()
    run_dir = Path(args.run_dir).expanduser().resolve()
    session = load_session(run_dir)
    app_id = session["app_id"]

    killed = kill_group(int(session["dev_pgid"]))
    print(("stopped process group " if killed else "process group already gone ") + str(session["dev_pgid"]))

    removed = []
    project_dir = Path(session["project_dir"])
    if project_dir == run_dir / "project" and remove_path(project_dir, str(run_dir)):
        removed.append(str(project_dir))

    data_dir, cache_dir, logs_dir = app_dirs(app_id)
    for expected, path in zip((session["data_dir"], session["cache_dir"], session["logs_dir"]), (data_dir, cache_dir, logs_dir)):
        if Path(expected).resolve() == path.resolve() and remove_path(path, app_id):
            removed.append(str(path))

    for path in removed:
        print("removed: " + path)
    print("kept evidence: " + str(run_dir))


if __name__ == "__main__":
    main()
