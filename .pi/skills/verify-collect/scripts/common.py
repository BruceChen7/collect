import base64
import json
import os
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path


class AutomationError(Exception):
    def __init__(self, code, message):
        super().__init__(f"{code}: {message}")
        self.code = code
        self.message = message


def repo_root():
    return Path(__file__).resolve().parents[4]


def run_dir_from_args(value=None):
    raw = value or os.environ.get("VERIFY_RUN")
    if not raw:
        raise SystemExit("error: pass a run directory or export VERIFY_RUN")
    run_dir = Path(raw).expanduser().resolve()
    if not (run_dir / "session.json").exists():
        raise SystemExit(f"error: no session.json in {run_dir}")
    return run_dir


def load_session(run_dir):
    return json.loads((run_dir / "session.json").read_text())


def read_automation_yaml(path):
    data = {}
    for line in Path(path).read_text().splitlines():
        if ": " in line:
            key, value = line.split(": ", 1)
            data[key.strip()] = value.strip()
    if "url" not in data or "token" not in data:
        raise SystemExit(f"error: malformed automation session file {path}")
    return data


_id = 0


def automation_call(run_dir, method, params=None, timeout=60):
    global _id
    session = load_session(run_dir)
    session_file = Path(session["session_file"])
    if not session_file.exists():
        raise OSError(f"automation session file missing: {session_file}")
    auto = read_automation_yaml(session_file)
    _id += 1
    payload = {"id": _id, "method": method, "params": params or {}}
    request = urllib.request.Request(
        auto["url"].rstrip("/") + "/_nsgo/automation",
        data=json.dumps(payload).encode(),
        headers={
            "Content-Type": "application/json",
            "Authorization": "Bearer " + auto["token"],
        },
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            answer = json.loads(response.read().decode())
    except urllib.error.HTTPError as err:
        raise OSError(f"automation HTTP {err.code}: {err.read().decode(errors='replace')[:240]}")
    if answer.get("error"):
        error = answer["error"]
        raise AutomationError(error.get("code", "failed"), error.get("message", ""))
    return answer.get("result") or {}


def is_transient(exc):
    if isinstance(exc, AutomationError):
        return exc.code in ("no_app", "timeout")
    return isinstance(exc, (OSError, urllib.error.URLError, TimeoutError))


def log_event(run_dir, method, params=None, result=None, error=None, extra=None):
    entry = {
        "time": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
        "method": method,
        "params": params or {},
    }
    if error is not None:
        entry["error"] = str(error)
    if result is not None:
        clean = dict(result)
        if "png" in clean:
            clean["png_bytes"] = len(base64.b64decode(clean.pop("png")))
        entry["result"] = clean
    if extra:
        entry.update(extra)
    with (run_dir / "transcript.jsonl").open("a") as f:
        f.write(json.dumps(entry, ensure_ascii=False) + "\n")


def app_dirs(app_id):
    home = Path.home()
    if sys.platform == "darwin":
        return (
            home / "Library/Application Support" / app_id,
            home / "Library/Caches" / app_id,
            home / "Library/Logs" / app_id,
        )
    if sys.platform.startswith("win"):
        appdata = Path(os.environ.get("APPDATA", home / "AppData/Roaming"))
        local = Path(os.environ.get("LOCALAPPDATA", home / "AppData/Local"))
        return appdata / app_id, local / app_id / "Cache", local / app_id / "Logs"
    return (
        home / ".local/share" / app_id,
        home / ".cache" / app_id,
        home / ".local/state" / app_id,
    )
