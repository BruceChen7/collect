# Sync controls and feedback

The sidebar exposes three source sync controls. With no saved credentials/session, Raindrop and Telegram give deterministic guidance instead of silently failing, and Telegram remains in its export-import fallback label.

## Sub-features

- `sync-controls-visible` the sidebar shows `同步 Raindrop` (`id=syncRaindropBtn`), `同步 RSS（本地轮询）` (`id=syncRSSBtn`), and the Telegram button `导入 Telegram 导出` (`id=syncTelegramBtn`).
- `sync-raindrop-missing` pressing Raindrop sync without a token reports `Raindrop 未同步：在「设置」里填 Test token 存入钥匙串，或在启动环境设置 RAINDROP_TOKEN 后点同步。`
- `sync-telegram-missing` pressing the Telegram button without a saved session or export path reports the login/export fallback guidance.

## How to get to it (user POV)

- Launch Collect; the sync section is in the lower sidebar under `同步`, above the `设置` button.
- Press `同步 Raindrop` or `导入 Telegram 导出` (`id=syncTelegramBtn` when no Telegram session is saved).

## Driving it with auto.py

Preconditions:

- `VERIFY_RUN` and `VERIFY_SKILL` are exported.
- Fresh `launch.py` run (it strips `RAINDROP_TOKEN` and `COLLECT_TELEGRAM_EXPORT`); `doctor.py` healthy.
- No saved Raindrop token or Telegram session exists in the fresh app id's keychain/data directory.

- **Controls visible.** Wait for ready and check the three buttons: `"$VERIFY_SKILL/scripts/auto.py" wait "id:syncRaindropBtn" --timeout-ms 5000`, `"$VERIFY_SKILL/scripts/auto.py" wait "id:syncRSSBtn" --timeout-ms 5000`, `"$VERIFY_SKILL/scripts/auto.py" wait "id:syncTelegramBtn" --timeout-ms 5000`. The snapshot contains `同步 Raindrop`, `同步 RSS（本地轮询）`, and `导入 Telegram 导出`. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/sync-controls-feedback/01-controls.png`.
- **Raindrop feedback.** Press `"$VERIFY_SKILL/scripts/auto.py" press id:syncRaindropBtn` and wait for `"$VERIFY_SKILL/scripts/auto.py" wait "text:Raindrop 未同步：在「设置」里填 Test token 存入钥匙串，或在启动环境设置 RAINDROP_TOKEN 后点同步。" --timeout-ms 10000`. The sidebar status line shows the guidance and the Raindrop button is not stuck busy. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/sync-controls-feedback/02-raindrop-missing.png`.
- **Telegram feedback.** Press `"$VERIFY_SKILL/scripts/auto.py" press id:syncTelegramBtn` and wait for `"$VERIFY_SKILL/scripts/auto.py" wait "text:Telegram 未同步：在「设置」里登录 Telegram 账号后点同步增量补齐 Saved Messages，或用 tdl 导出 JSON 后在设置里选择导出文件导入。" --timeout-ms 10000`. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/sync-controls-feedback/03-telegram-missing.png`.
- **Proof.** Keep transcript and the three screenshots; the screenshots show each button and its specific status guidance, and the snapshot shows no login/session state was created.

## Gotchas

- Do not press `id:syncRSSBtn` in this recipe. The seeded default feeds trigger real network requests and can overwrite the sidebar status text after the Raindrop/Telegram message.
- Launch starts an automatic RSS poll. Its completion or failure can overwrite sidebar status while this recipe runs; wait for the specific Raindrop/Telegram message and take the screenshot immediately after it appears. If the background poll replaced the message before the screenshot, press the sync button again and capture the reappearing message.
- If `RAINDROP_TOKEN` or `COLLECT_TELEGRAM_EXPORT` are exported in the parent shell, `launch.py` strips them for the app; do not pass them into a manually started app for this recipe.
- The Telegram button label is `导入 Telegram 导出` only without a saved session; logging in elsewhere would change it to `同步 Telegram` and require real Telegram network/credentials—out of scope here.
- These buttons only update status text and write no state files in the missing-credential paths; do not expect `state.py` changes for this feature.
