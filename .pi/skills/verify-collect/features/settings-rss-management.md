# Settings and RSS subscriptions

The settings dialog manages credentials and RSS subscriptions. A user can open it, see the seeded subscriptions, add a feed with optional title, delete it, and close the dialog; feed changes persist in `settings.json`.

## Sub-features

- `settings-open` pressing the sidebar `设置` button opens the `设置` dialog with Raindrop token, Telegram account, export import, and RSS subscription sections.
- `rss-add` adding URL `https://example.com/verify-feed.xml` with title `Verify Feed` updates the list/count to `3 个订阅`, shows `已添加订阅：https://example.com/verify-feed.xml`, and persists the feed in `settings.json`.
- `rss-delete` pressing the added feed's delete button (`id:deleteFeed-2`) returns to `2 个订阅`, removes the title from the dialog, and removes the feed from `settings.json`.
- `settings-close` pressing `关闭` hides the dialog and returns to the main window.

## How to get to it (user POV)

- Launch Collect and press the sidebar `设置` button (`id=settingsButton`), or on mobile the gear button.
- Inside the dialog, scroll to the `RSS 订阅` section to find the subscription rows, feed URL input (`id=newFeedURL`), optional title (`id=newFeedTitle`), `添加订阅` (`id=addFeedBtn`), and delete buttons (`id=deleteFeed-<index>`).
- Press `关闭` (`id=closeSettings`) to dismiss the dialog.

## Driving it with auto.py

Preconditions:

- `VERIFY_RUN` and `VERIFY_SKILL` are exported.
- Fresh `launch.py` run with `doctor.py` healthy.
- `settings.json` has the two seeded default feeds (`2 个订阅`); no new feed URL exists before this recipe.
- The dialog may be below the fold; `auto.py type/press` by id waits and targets the mounted view even when clipped by the dialog scroll view.

- **Open settings.** Run `"$VERIFY_SKILL/scripts/auto.py" press id:settingsButton` and `"$VERIFY_SKILL/scripts/auto.py" wait "text:Raindrop Test token" --timeout-ms 5000`. The snapshot contains `id=settingsDialog`, `Telegram 账号`, and `2 个订阅`. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/settings-rss-management/01-settings-open.png`.
- **Add subscription.** Fill URL and title, then press add: `"$VERIFY_SKILL/scripts/auto.py" type id:newFeedURL "https://example.com/verify-feed.xml" --clear`, `"$VERIFY_SKILL/scripts/auto.py" type id:newFeedTitle "Verify Feed" --clear`, `"$VERIFY_SKILL/scripts/auto.py" press id:addFeedBtn`. Wait for `"$VERIFY_SKILL/scripts/auto.py" wait "text:3 个订阅" --timeout-ms 5000` and `"$VERIFY_SKILL/scripts/auto.py" wait "text:已添加订阅：https://example.com/verify-feed.xml" --timeout-ms 5000`. The snapshot contains `Verify Feed` and its URL. Copy state with `"$VERIFY_SKILL/scripts/state.py" after-rss-add`; `evidence/after-rss-add-settings.json` has 3 feeds including the added URL/title. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/settings-rss-management/02-feed-added.png`.
- **Delete subscription.** The added feed is appended after the two seeded feeds, so its delete button is `id:deleteFeed-2`. Run `"$VERIFY_SKILL/scripts/auto.py" press id:deleteFeed-2`, wait `"$VERIFY_SKILL/scripts/auto.py" wait "text:2 个订阅" --timeout-ms 5000` and `"$VERIFY_SKILL/scripts/auto.py" wait "text:已删除订阅：https://example.com/verify-feed.xml" --timeout-ms 5000`. The snapshot no longer contains `Verify Feed`; capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/settings-rss-management/03-feed-deleted.png`. Copy state with `"$VERIFY_SKILL/scripts/state.py" after-rss-delete`; `evidence/after-rss-delete-settings.json` has 2 feeds and no `https://example.com/verify-feed.xml`.
- **Close settings.** Run `"$VERIFY_SKILL/scripts/auto.py" press id:closeSettings` and wait for the dialog content to disappear: `"$VERIFY_SKILL/scripts/auto.py" wait "text:Raindrop Test token" --gone --timeout-ms 5000`. The snapshot shows the main inbox again. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/settings-rss-management/04-settings-closed.png`.
- **Proof.** Keep transcript, four screenshots, and both settings state snapshots; the snapshots show the added feed written and then removed.

## Gotchas

- Delete button indices follow the persisted feed array. The seeded defaults are index 0 (`Hacker News`) and 1 (`NSGo Releases`); the newly appended feed is index 2. If you added more than one feed or mutated state, start a fresh run instead of guessing indices.
- The background RSS poll updates its own ETag/Last-Modified validators in `settings.json` concurrently. Do not assert the whole file byte-for-byte; use `state.py` and check the `feeds` entries for the verification URL/title and count.
- Saving a Raindrop token or Telegram credentials writes macOS keychain entries and can prompt for keychain access; those are separate features and not part of this recipe. Do not press `id:saveToken` or `id:saveTelegramCreds` here.
- Inputs have focus guards: typing `s/j/k` in a focused settings field edits text instead of triggering list shortcuts. Use `auto.py type` with `--clear` so prior draft text does not leak between steps.
- The settings dialog uses a scroll view; `snapshot` can contain off-screen rows. Target elements by id and let `auto.py` press/type them rather than clicking by coordinates.
