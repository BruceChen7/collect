# Collect 多端同步 Worker（Cloudflare 免费额度）

Collect 的多端同步只同步**本地状态**（星标 / 已读 / 删除墓碑）与 **RSS 订阅列表**，数据在 App 端用同步密钥加密后上传；Worker + D1 只保存密文批次与递增 id，看不到 item key、订阅 URL 或状态明文。

## 免费额度

- Workers 免费计划：10 万次请求/天（不需要信用卡）
- D1 免费计划：5GB 存储、约 500 万行读/天、10 万行写/天；个人两台设备远用不完
- 不使用 Durable Objects / R2（需付费或绑卡）

## 一次性部署步骤

需要 Node.js 18+ 与 Cloudflare 免费账号（`npx wrangler` 会在首次执行时下载）。

```sh
cd cloudflare/sync-worker
cp wrangler.toml.example wrangler.toml
npx wrangler login
npx wrangler d1 create collect-sync
# 把输出里的 database_id 填进 wrangler.toml
npx wrangler d1 execute collect-sync --remote --file=schema.sql
npx wrangler secret put AUTH_TOKEN_SHA256
# 粘贴 App「设置 → 多端同步 → 复制 Worker 哈希」得到的 64 位十六进制哈希
npx wrangler deploy
```

部署成功后输出类似 `https://collect-sync.<your-subdomain>.workers.dev`，这就是 App 里要填的 **Worker 地址**。

## App 配置（两台设备）

1. 设备 A：设置 → 多端同步 → 点「生成密钥」→「保存」→「复制同步密钥」。
2. 设备 B：填同一个 Worker 地址，粘贴同一个同步密钥 →「保存」。
3. 任一设备点「立即同步」；之后 App 启动、回到前台或手动点按钮都会同步。
4. 验证健康检查：`curl https://<your-worker>/v1/health` 返回 `{"ok":true}`。

## 接口

- `POST /v1/batches`：`{deviceId, seq, nonce, ciphertext}`，`(device_id, seq)` 唯一，幂等忽略重复。
- `GET /v1/batches?after=<id>`：返回 `id > after` 的批次与最新 cursor。
- `GET /v1/health`：健康检查。
- 除 `/v1/health` 外都需要 `Authorization: Bearer <authToken>`；Worker 用 `AUTH_TOKEN_SHA256` 做哈希比对。

## 排障

- 401：App 里复制的 Worker 哈希和 `AUTH_TOKEN_SHA256` 不一致，或 App 换了同步密钥 —— 重新复制哈希并 `npx wrangler secret put AUTH_TOKEN_SHA256`，App 两端填同一个密钥。
- 解密失败：两台设备同步密钥不一致（或 D1 数据被篡改），重新在两台设备填入同一个密钥。
- 免费额度按 Cloudflare 当前政策为准，可在 Cloudflare Dashboard 查看用量。
