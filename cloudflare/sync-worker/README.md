# Collect 多端同步 Worker（Cloudflare 免费账号）

Collect 的多端同步只同步**本地状态**（星标 / 已读 / 删除墓碑）与 **RSS 订阅列表**，数据在 App 端用同步密钥加密后上传；Worker 只保存密文，看不到收藏内容、订阅 URL 或状态明文。

## 准备

需要 Node.js 18+ 与 Cloudflare 免费账号（`npx wrangler` 会在首次执行时下载）；Worker 与 D1 使用 Cloudflare 免费额度即可。

## 一次性部署步骤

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

## 排障

- 401：App 里复制的 Worker 哈希和 `AUTH_TOKEN_SHA256` 不一致，或 App 换了同步密钥 —— 重新复制哈希并 `npx wrangler secret put AUTH_TOKEN_SHA256`，App 两端填同一个密钥。
- 解密失败：两台设备同步密钥不一致，重新在两台设备填入同一个密钥。
- 免费额度以 Cloudflare 当前政策为准，可在 Cloudflare Dashboard 查看用量。
