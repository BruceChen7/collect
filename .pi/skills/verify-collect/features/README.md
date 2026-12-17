# Collect verification map

This directory is the maintained source for verifying the user-facing behavior of Collect, an NSGo desktop app. Read this index before driving the app, then use the matching feature file as the recipe.

## Baseline preconditions

- Run verification from the repository root with `VERIFY_SKILL` and `VERIFY_RUN` exported.
- Launch with `"$VERIFY_SKILL/scripts/launch.py" "$RUN"`: it starts a throwaway project copy and a fresh app id/data directory, so concurrent developer `nsgo dev`/MCP sessions are untouched.
- Run `"$VERIFY_SKILL/scripts/doctor.py" "$VERIFY_RUN"` and require a healthy instance before driving it.
- A launched run starts with an empty data directory: demo items are seeded by `demo.go`, and the two default RSS feeds are seeded into `settings.json`. The app's automatic launch RSS poll may run in the background.
- Never drive an instance that was not started by this skill's `launch.py`.

## Driving conventions

- Start every recipe from the baseline state produced by `launch.py` unless its preconditions say otherwise.
- Treat every command as literal. Keep quoted titles, URLs, selectors, and flags unchanged.
- Drive the app only through `"$VERIFY_SKILL/scripts/auto.py"` and read persisted side effects through `"$VERIFY_SKILL/scripts/state.py"`.
- Prefer stable `id:` and `role:` selectors; avoid `view:` refs because `reload` invalidates them.
- Do not use fixed sleeps as proof. Wait for a selector with `auto.py wait` or a state file condition.
- Do not use keychain-writing paths (saving Raindrop/token credentials, Telegram login) in routine verification; the fresh app id has no saved secrets and those actions touch macOS keychain prompts.

## Proof and skip reporting

- Capture the user action and the resulting state, not only the final screen.
- UI proof includes a screenshot with the app identity visible and the relevant selector state from `snapshot`/`find`.
- Mutation proof includes `state.py` snapshots (copied `items.json`/`settings.json`) plus a restart/persistence check when the feature claims persistence.
- Record the feature file ID and step label with every artifact name under `$VERIFY_RUN/evidence/`.
- Report an unreachable path with the attempted command and unmet precondition; do not report a skipped entry point as verified through a different path.

## Feature entry contract

Each feature file starts with an H1 title and one paragraph describing the user-visible behavior. It then uses exactly four H2 sections in order: `Sub-features`, `How to get to it (user POV)`, `Driving it with auto.py`, and `Gotchas`.

## Features

- [Inbox filtering and search](./inbox-filter-search.md) covers source tabs, search matching, combined empty state, and clearing filters.
- [Item detail, star and delete](./item-detail-star-delete.md) covers opening a demo item, star/delete mutations, delete confirmation cancel/confirm, and persisted store state.
- [Settings and RSS subscriptions](./settings-rss-management.md) covers opening settings, adding/deleting a subscription, persisted settings, and closing the dialog.
- [Sync controls and feedback](./sync-controls-feedback.md) covers the three sync controls, Telegram fallback label, and deterministic missing-token/missing-login feedback.
