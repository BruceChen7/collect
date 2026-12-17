# Item detail, star and delete

Opening an item shows its reading/detail pane. The user can star or delete it; deletion asks for confirmation, and Telegram items also offer deleting the remote Telegram message when logged in.

## Sub-features

- `detail-open` selecting the demo Telegram item `本周值得一读：把 RSS 当作整个互联网的通知层` shows its detail with external id `4821`, body paragraphs, original link card, and provenance rows.
- `star-toggle` pressing the star button changes `星标` to `已星标` and local state to `已读 · 已星标`.
- `delete-cancel` pressing `删除` opens the confirmation dialog; pressing `取消` keeps the item in the store and closes the dialog.
- `delete-confirm` pressing `删除` again then confirming removes the item from `items.json` and the list; with no remaining search match the detail shows the empty state.
- `delete-local-only-dialog` on a fresh app without Telegram secrets the dialog explains that only the local copy can be deleted. The logged-in remote-delete branch (`仅删除本地` / `同时删除 Telegram`) is covered by Go tests, not this recipe.

## How to get to it (user POV)

- Launch Collect, type a demo title in the sidebar search field, and click the matching item row in the list.
- The detail toolbar is on the right pane: `打开原文`, `星标`/`已星标`, `删除`, `复制链接` (mobile shows the same actions as icon buttons).
- The dialog for a Telegram item without a logged-in session explains that only the local copy can be deleted and offers `取消` / `删除`.

## Driving it with auto.py

Preconditions:

- `VERIFY_RUN` and `VERIFY_SKILL` are exported.
- The run was launched with `launch.py` and `doctor.py` reports healthy; no search/filter/selection mutations yet.
- Background RSS sync may be running; the recipe targets the unique demo item title and id `4821`.

- **Open detail.** Search for the demo item and click its row. Run `"$VERIFY_SKILL/scripts/auto.py" type id:search "本周值得一读" --clear`, `"$VERIFY_SKILL/scripts/auto.py" wait "text:本周值得一读：把 RSS 当作整个互联网的通知层" --timeout-ms 10000`, and `"$VERIFY_SKILL/scripts/auto.py" press "text:本周值得一读：把 RSS 当作整个互联网的通知层"`. Then wait for detail provenance: `"$VERIFY_SKILL/scripts/auto.py" wait "text:4821" --timeout-ms 5000`. The snapshot shows the title in the detail pane, `外部 ID` / `4821`, `来源` `Telegram Saved`, and a `本地状态` row. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/item-detail-star-delete/01-detail.png`.
- **Star.** Press `"$VERIFY_SKILL/scripts/auto.py" press id:starToggle`, wait `"$VERIFY_SKILL/scripts/auto.py" wait "text:已星标" --timeout-ms 5000`. The snapshot shows the star button text `已星标` and local state `已读 · 已星标`. Copy the persisted store: `"$VERIFY_SKILL/scripts/state.py" after-star`; `evidence/after-star-items.json` contains the item with `"starred": true` and `"unread": false`. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/item-detail-star-delete/02-starred.png`.
- **Delete dialog cancel.** Press `"$VERIFY_SKILL/scripts/auto.py" press id:deleteItem`, wait for the dialog with `"$VERIFY_SKILL/scripts/auto.py" wait "id:deleteConfirm" --timeout-ms 5000`. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/item-detail-star-delete/03-delete-dialog.png`. Press `"$VERIFY_SKILL/scripts/auto.py" press id:deleteCancel`, wait `"$VERIFY_SKILL/scripts/auto.py" wait "id:deleteDialog" --gone --timeout-ms 5000`, and check the item is still present in the store (`state.py after-delete-cancel` still contains external id `4821`).
- **Delete confirm.** Press `"$VERIFY_SKILL/scripts/auto.py" press id:deleteItem`, wait `"$VERIFY_SKILL/scripts/auto.py" wait "id:deleteConfirm" --timeout-ms 5000`, then press `"$VERIFY_SKILL/scripts/auto.py" press id:deleteConfirm`. Wait for `"$VERIFY_SKILL/scripts/auto.py" wait "id:deleteDialog" --gone --timeout-ms 5000` and `"$VERIFY_SKILL/scripts/auto.py" wait "text:还没有选中条目" --timeout-ms 5000` (no search match remains after deletion). Copy state with `"$VERIFY_SKILL/scripts/state.py" after-delete`; `evidence/after-delete-items.json` no longer contains external id `4821`. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/item-detail-star-delete/04-after-delete.png`.
- **Proof.** Keep transcript and four screenshots: `01-detail.png`, `02-starred.png`, `03-delete-dialog.png`, `04-after-delete.png`, plus state snapshots `after-star-items.json`, `after-delete-cancel-items.json`, `after-delete-items.json`. The snapshots show the detail, delete dialog, cancelled state with the item present, and post-delete store with the item gone.

## Gotchas

- The demo Raindrop article `Designing Interfaces That Feel Native…` is already starred. Use Telegram demo item `4821` (`本周值得一读…`) for the star transition.
- Delete actions have test ids: `id:deleteItem` opens the dialog; `id:deleteCancel`, `id:deleteConfirm`, `id:deleteLocalOnly`, `id:deleteLocalAndTelegram` are the actions.
- Selecting a row marks it read and removes it from the default `未读` list. An empty detail after deletion is expected when the search query no longer matches any item.
- Remote Telegram deletion (`messages.deleteMessages`) is only offered when a Telegram session is logged in; a fresh verify app has no secrets, so the dialog only shows local delete and explains that remote deletion is unavailable.
- Do not use `id:settingsButton`/keychain actions in this recipe; the fresh app id has no secrets.
- If the detail pane is cut off, use `auto.py scroll` or capture the screenshot after `text:本地状态` is visible; do not infer state from a clipped screenshot alone.
