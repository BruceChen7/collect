#!/usr/bin/env python3
import argparse
import json
import shutil
from pathlib import Path

from common import load_session, log_event, run_dir_from_args


def summarize_items(path):
    if not path.exists():
        return None
    items = json.loads(path.read_text())
    counts = {}
    for item in items:
        source = item.get("source", "unknown")
        counts[source] = counts.get(source, 0) + 1
    return {"count": len(items), "sources": counts}


def summarize_settings(path):
    if not path.exists():
        return None
    settings = json.loads(path.read_text())
    return {
        "telegram_api_id": settings.get("telegram_api_id", 0),
        "feeds_seeded": settings.get("feeds_seeded", False),
        "feeds": [
            {"url": f.get("url", ""), "title": f.get("title", "")}
            for f in settings.get("feeds", [])
        ],
    }


def main():
    parser = argparse.ArgumentParser(description="Copy Collect side-effect state into verification evidence")
    parser.add_argument("label", help="evidence label, such as after-star")
    parser.add_argument("--run-dir", help="verification run directory (default: VERIFY_RUN)")
    args = parser.parse_args()
    run_dir = run_dir_from_args(args.run_dir)
    session = load_session(run_dir)
    data_dir = Path(session["data_dir"])
    evidence = run_dir / "evidence"
    evidence.mkdir(parents=True, exist_ok=True)

    saved = {}
    for name in ("items.json", "settings.json"):
        src = data_dir / name
        if src.exists():
            dst = evidence / f"{args.label}-{name}"
            shutil.copy2(src, dst)
            saved[name] = str(dst)
    if not saved:
        raise SystemExit(f"error: no state files under {data_dir}")

    summary = {
        "label": args.label,
        "data_dir": str(data_dir),
        "saved": saved,
    }
    items_path = data_dir / "items.json"
    settings_path = data_dir / "settings.json"
    summary["items"] = summarize_items(items_path)
    summary["settings"] = summarize_settings(settings_path)
    log_event(run_dir, "state", {"label": args.label}, summary)
    print(json.dumps(summary, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
