# Item detail, star and archive

Opening an item shows its reading/detail pane. The user can star or archive it, and those local-state changes persist across an app restart.

## Sub-features

- `detail-open` selecting the demo Telegram item `本周值得一读：把 RSS 当作整个互联网的通知层` shows its detail with external id `4821`, body paragraphs, original link card, and provenance rows.
- `star-toggle` pressing the star button changes `星标` to `已星标` and local state to `已读 · 已星标`.
- `archive-toggle` pressing `归档` changes the button to `取消归档`, local state to `已读 · 已星标 · 已归档`, and increments the `已归档` count.
- `state-persist` reloading the app keeps the item in `已归档` with `已读 · 已星标 · 已归档`, and `items.json` contains the persisted flags/timestamp.

## How to get to it (user POV)

- Launch Collect, type a demo title in the sidebar search field, and click the matching item row in the list.
- The detail toolbar is on the right pane: `打开原文`, `星标`/`已星标`, `归档`/`取消归档`, `复制链接`.
- Choose the `已归档` status tab above the list to see archived items after reopening.

## Driving it with auto.py

Preconditions:

- `VERIFY_RUN` and `VERIFY_SKILL` are exported.
- The run was launched with `launch.py` and `doctor.py` reports healthy; no search/filter/selection mutations yet.
- Background RSS sync may be running; the recipe targets the unique demo item title and id `4821`.

- **Open detail.** Search for the demo item and click its row. Run `"$VERIFY_SKILL/scripts/auto.py" type id:search "本周值得一读" --clear`, `"$VERIFY_SKILL/scripts/auto.py" wait "text:本周值得一读：把 RSS 当作整个互联网的通知层" --timeout-ms 10000`, and `"$VERIFY_SKILL/scripts/auto.py" press "text:本周值得一读：把 RSS 当作整个互联网的通知层"`. Then wait for detail provenance: `"$VERIFY_SKILL/scripts/auto.py" wait "text:4821" --timeout-ms 5000`. The snapshot shows the title in the detail pane, `外部 ID` / `4821`, `来源` `Telegram Saved`, and a `本地状态` row. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/item-detail-star-archive/01-detail.png`.
- **Star.** Press `"$VERIFY_SKILL/scripts/auto.py" press id:starToggle`, wait `"$VERIFY_SKILL/scripts/auto.py" wait "text:已星标" --timeout-ms 5000`. The snapshot shows the star button text `已星标` and local state `已读 · 已星标`. Copy the persisted store: `"$VERIFY_SKILL/scripts/state.py" after-star`; `evidence/after-star-items.json` contains the item with `"starred": true` and `"unread": false`. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/item-detail-star-archive/02-starred.png`.
- **Archive.** Press the archive button by role: `"$VERIFY_SKILL/scripts/auto.py" press "role:button 归档"`. Wait for `"$VERIFY_SKILL/scripts/auto.py" wait "text:取消归档" --timeout-ms 5000`. The snapshot shows local state `已读 · 已星标 · 已归档`, sidebar count `已归档 · 1`, and the item row is gone from the unread list while detail stays open. Copy state with `"$VERIFY_SKILL/scripts/state.py" after-archive`; `evidence/after-archive-items.json` contains `archived_at` for external id `4821`. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/item-detail-star-archive/03-archived.png`.
- **Persist across reload.** Restart the app with `"$VERIFY_SKILL/scripts/auto.py" reload` (it waits for the ready screen). Then choose the archived chip and search again: `"$VERIFY_SKILL/scripts/auto.py" press "id:chipTabs >> text:已归档"`, `"$VERIFY_SKILL/scripts/auto.py" type id:search "本周值得一读" --clear`, `"$VERIFY_SKILL/scripts/auto.py" wait "text:本周值得一读：把 RSS 当作整个互联网的通知层" --timeout-ms 10000`, `"$VERIFY_SKILL/scripts/auto.py" press "text:本周值得一读：把 RSS 当作整个互联网的通知层"`, and `"$VERIFY_SKILL/scripts/auto.py" wait "text:已读 · 已星标 · 已归档" --timeout-ms 5000`. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/item-detail-star-archive/04-after-reload-archived.png` and `"$VERIFY_SKILL/scripts/state.py" after-reload`; the state snapshot still has the persisted flags.
- **Proof.** Keep transcript, four screenshots, and state snapshots. The screenshots show the same app instance before/after each action; the post-reload screenshot shows the archived chip selected and the restored local status.

## Gotchas

- The demo Raindrop article `Designing Interfaces That Feel Native…` is already starred. Use Telegram demo item `4821` (`本周值得一读…`) for the star transition.
- The archive button has no test id; use `role:button 归档` and `role:button 取消归档` (its visible text changes).
- Selecting a row marks it read and removes it from the default `未读` list. An empty list after clicking does not mean detail failed; detail remains visible and the selected row can be gone.
- `reload` rebuilds/restarts the app, resets UI filters/search and invalidates `view:` refs; the helper waits for the ready screen and then the recipe reapplies `已归档` and search.
- Do not use `id:settingsButton`/keychain actions in this recipe; the fresh app id has no secrets.
- If the detail pane is cut off, use `auto.py scroll` or capture the screenshot after `text:本地状态` is visible; do not infer state from a clipped screenshot alone.
