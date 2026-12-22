#!/usr/bin/env python3
import argparse
import base64
import json
import sys
import time
from pathlib import Path

from common import (
    AutomationError,
    automation_call,
    is_transient,
    load_session,
    log_event,
    run_dir_from_args,
)


def emit(value):
    if isinstance(value, str):
        print(value)
    else:
        print(json.dumps(value, ensure_ascii=False, indent=2))


def main():
    parser = argparse.ArgumentParser(description="Drive the running Collect verification app through NSGo automation")
    parser.add_argument("--run-dir", help="verification run directory (default: VERIFY_RUN)")
    sub = parser.add_subparsers(dest="command", required=True)

    sub.add_parser("status")
    sub.add_parser("windows")
    p = sub.add_parser("snapshot")
    p.add_argument("--all", action="store_true")
    p.add_argument("--bounds", action="store_true")

    p = sub.add_parser("find")
    p.add_argument("selector")
    p.add_argument("--mounted", action="store_true")

    p = sub.add_parser("press")
    p.add_argument("selector")
    p.add_argument("--snapshot", action="store_true")

    p = sub.add_parser("type")
    p.add_argument("selector")
    p.add_argument("text")
    p.add_argument("--clear", action="store_true")
    p.add_argument("--submit", action="store_true")
    p.add_argument("--snapshot", action="store_true")

    p = sub.add_parser("key")
    p.add_argument("key")
    p.add_argument("--selector")
    p.add_argument("--snapshot", action="store_true")

    p = sub.add_parser("wait")
    p.add_argument("selector")
    p.add_argument("--gone", action="store_true")
    p.add_argument("--timeout-ms", type=int, default=10000)

    p = sub.add_parser("screenshot")
    p.add_argument("path")
    p.add_argument("--window", type=int)

    p = sub.add_parser("logs")
    p.add_argument("--lines", type=int, default=200)

    sub.add_parser("reload")
    p = sub.add_parser("call")
    p.add_argument("method")
    p.add_argument("params", nargs="?", default="{}")

    args = parser.parse_args()
    run_dir = run_dir_from_args(args.run_dir)

    if args.command == "status":
        result = automation_call(run_dir, "status")
        emit(result)
    elif args.command == "windows":
        result = automation_call(run_dir, "windows")
        emit(result)
    elif args.command == "snapshot":
        params = {"all": args.all, "bounds": args.bounds}
        result = automation_call(run_dir, "snapshot", params)
        log_event(run_dir, "snapshot", params, result)
        print(result.get("text", ""))
    elif args.command == "find":
        params = {"selector": args.selector, "mounted": args.mounted}
        result = automation_call(run_dir, "find", params)
        log_event(run_dir, "find", params, result)
        emit(result)
    elif args.command == "press":
        params = {"selector": args.selector, "snapshot": args.snapshot}
        result = automation_call(run_dir, "press", params)
        log_event(run_dir, "press", params, result)
        settled = "" if result.get("settled", True) else " (not settled)"
        print("done" + settled)
        if result.get("line"):
            print(result["line"])
        if result.get("note"):
            print("note: " + result["note"])
        if args.snapshot:
            print(result.get("snapshot", ""))
    elif args.command == "type":
        params = {
            "selector": args.selector,
            "text": args.text,
            "clear": args.clear,
            "submit": args.submit,
            "snapshot": args.snapshot,
        }
        result = automation_call(run_dir, "type", params)
        log_event(run_dir, "type", params, result)
        settled = "" if result.get("settled", True) else " (not settled)"
        print("done" + settled)
        if result.get("line"):
            print(result["line"])
        if result.get("note"):
            print("note: " + result["note"])
        if args.snapshot:
            print(result.get("snapshot", ""))
    elif args.command == "key":
        params = {"key": args.key, "snapshot": args.snapshot}
        if args.selector:
            params["selector"] = args.selector
        result = automation_call(run_dir, "key", params)
        log_event(run_dir, "key", params, result)
        settled = "" if result.get("settled", True) else " (not settled)"
        print("done" + settled)
        if result.get("line"):
            print(result["line"])
        if args.snapshot:
            print(result.get("snapshot", ""))
    elif args.command == "wait":
        deadline = time.time() + max(args.timeout_ms, 1) / 1000.0
        outcome = {"matched": True}
        last = None
        while time.time() < deadline:
            remaining = max(200, int((deadline - time.time()) * 1000))
            params = {"selector": args.selector, "gone": args.gone, "timeout_ms": min(remaining, 5000)}
            try:
                result = automation_call(run_dir, "wait", params, timeout=min(remaining / 1000.0 + 5, 10))
                outcome = {"matched": not args.gone, "line": result.get("line", "")}
                log_event(run_dir, "wait", params, result)
                print(("gone: " if args.gone else "matched: ") + args.selector)
                return
            except AutomationError as exc:
                if exc.code == "timeout" or is_transient(exc):
                    last = exc
                    time.sleep(0.2)
                    continue
                log_event(run_dir, "wait", params, error=exc)
                raise
            except Exception as exc:
                if is_transient(exc):
                    last = exc
                    time.sleep(0.2)
                    continue
                log_event(run_dir, "wait", params, error=exc)
                raise
        message = f"timeout waiting for {args.selector}: {last}"
        log_event(run_dir, "wait", {"selector": args.selector, "gone": args.gone}, error=message)
        raise SystemExit("error: " + message)
    elif args.command == "screenshot":
        params = {}
        if args.window is not None:
            params["window"] = args.window
        result = automation_call(run_dir, "screenshot", params)
        out = Path(args.path).expanduser()
        if not out.is_absolute():
            out = run_dir / out
        out.parent.mkdir(parents=True, exist_ok=True)
        out.write_bytes(base64.b64decode(result["png"]))
        log_event(run_dir, "screenshot", params, result, extra={"saved": str(out)})
        print(f"{out} ({result.get('width')}×{result.get('height')})")
    elif args.command == "logs":
        result = automation_call(run_dir, "logs", {"lines": args.lines})
        log_event(run_dir, "logs", {"lines": args.lines}, result)
        print("\n".join(result.get("lines") or []))
    elif args.command == "reload":
        before = automation_call(run_dir, "status")
        result = automation_call(run_dir, "reload", timeout=120)
        log_event(run_dir, "reload", {}, result, extra={"before_run": before.get("run")})
        deadline = time.time() + 60
        last = None
        while time.time() < deadline:
            time.sleep(0.3)
            try:
                status = automation_call(run_dir, "status", timeout=5)
                if (
                    status.get("app")
                    and not status.get("building")
                    and status.get("run", 0) > before.get("run", 0)
                ):
                    snap = automation_call(run_dir, "snapshot", timeout=5)
                    if "COLLECT" in snap.get("text", ""):
                        log_event(run_dir, "status", {}, status)
                        print(json.dumps(status, ensure_ascii=False, indent=2))
                        return
                    last = "app restarted but ready screen not shown"
                else:
                    last = status
            except Exception as exc:
                if not is_transient(exc):
                    raise
                last = exc
        raise SystemExit(f"error: app did not become ready after reload: {last}")
    elif args.command == "call":
        try:
            params = json.loads(args.params)
        except json.JSONDecodeError as exc:
            raise SystemExit(f"error: params must be JSON: {exc}")
        result = automation_call(run_dir, args.method, params)
        log_event(run_dir, args.method, params, result)
        emit(result)


if __name__ == "__main__":
    main()
