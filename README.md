# Collect · 统一收藏箱

本地优先的统一收藏客户端：把 **Telegram Saved Messages、Raindrop 收藏、RSS 订阅、YouTube 收藏** 收进一个列表，点开可读/查看、可跳原文、可星标、可删除。无后端、无账号体系，数据只存本机。X（Twitter）收藏不在范围（Telegram Saved 里保存的 X 链接仍会抓取公开预览）。

技术栈：[NSGo](https://github.com/nsgo-dev/nsgo)（Go 后端、signals/memos、flexbox，各平台原生绘制），同一套 Go 代码出 macOS 与 Android 两端。依赖由 mise 管理（见 `mise.toml`：Go 1.27.5 + nsgo 0.8.0）。

## 运行

```sh
mise install          # 装 Go 1.27.5 与 nsgo 0.8.0（首次）
mise exec -- nsgo dev                 # macOS 本地运行（热重载）
mise exec -- nsgo dev -target android # Android 设备/模拟器
mise exec -- nsgo check               # vet（含 catalog 检查）
mise exec -- nsgo test                # 全部测试（逻辑层 + 界面流程）
mise exec -- nsgo build -target macos_arm64,android_arm64
make install-macos                     # 构建并安装 macOS 版到 /Applications（可用 MACOS_INSTALL_DIR 覆盖），供 Raycast 搜索启动
```

不装 mise 时可用 `go tool nsgo <命令>`（go.mod 的 `tool` 行已锁定同一版本）。

首次启动无数据时写入演示条目；连接来源后通过「设置」与侧栏「同步」按钮拉真实数据（RSS 启动自动轮询，Telegram/YouTube 连接后自动补一次；按流量计费网络下暂停自动轮询与后台批量预取，手动同步仍可用）：

- **Raindrop**：在「设置」里填 Test token（app.raindrop.io → Settings → Integrations），保存后进系统钥匙串（`cx.Secrets()`），重启仍可读；启动环境变量 `RAINDROP_TOKEN` 仍可作开发覆盖（优先于钥匙串）。点「同步 Raindrop」全量增量拉取（50 条/页，本地合并去重，保留本地星标/已读状态）。
- **RSS**：首次启动把默认订阅（Hacker News、NSGo Releases，`internal/app/sync.go` 的 `defaultFeeds`）播种进 `settings.json` 的 `feeds`（`feeds_seeded` 标记只播种一次，之后以该列表为准）；在「设置」里管理订阅：添加（URL + 可选标题）、删除（清理该订阅已入库的未星标文章，已星标保留）、OPML 导入（桌面选文件、移动端临时副本）、OPML 导出（`internal/sources/rss` 的 `BuildOPML`/`ParseOPML`）。打开 App 自动轮询一次（同一自动刷新有 15 分钟冷却；设置了定时轮询则按间隔；自动刷新与移动端下拉刷新每次最多轮转 50 个订阅，优先最久未同步的），侧栏「同步 RSS（本地轮询）」随时手动同步全部订阅；条件请求校验器（ETag/Last-Modified）按 URL 持久化在 `settings.json`，重启后第二次同步走 304 不重复入库；遇到已有条目会提前停止读取（包括在读取 `content:encoded`/Atom `<content>` 前停止），每个订阅单次最多解析 100 条，避免为未变化的旧内容重复下载整份 feed 或超大历史归档。按流量计费网络下不自动轮询。仅提供摘要或元信息的条目会在入库后后台抓取原文并抽取全文（启动/同步时补齐已有条目，失败保留摘要；计费网络下只按需补齐当前选中条目）；正文以清洗后的 HTML 通过 WebView 富文本渲染（保留图片、链接、表格与静态公式，文本模式兜底）；设置里可开定时轮询（分钟，0=关闭）。
- **Telegram**：在「设置」里填 my.telegram.org 申请的 `api_id`，把 `api_hash` 存钥匙串，再用手机号登录（验证码 + 两步验证密码），或点「扫码登录」用已登录的 Telegram 扫描二维码登录。登录后侧栏按钮变为「同步 Telegram」，点它增量补齐 Saved Messages 并核对已删/已编辑的消息，打开 App 也会自动补齐一次；未登录时该按钮仍是「导入 Telegram 导出」兜底导入。登录后在不计流量网络下图片会在后台预取高清原图并缓存到 DataDir 的 `media/`，视频缩略图也会预取；按流量计费网络下暂停批量预取与旧图自动升级，只按需加载当前选中条目，仍可手动点「加载原图」。打开图片详情会在不计流量网络自动加载高清原图（旧缩略图缓存会自动升级），加载失败可点「加载原图」重试，本地已有缓存会自动复用；保存的 X（Twitter）推文链接会在不计流量网络后台抓取公开预览信息（作者、正文、链接卡片/图片预览）回填标题、摘要与详情，Telegram 网页预览元信息也会用于新同步的链接；登录会话 AES-GCM 加密存 DataDir、密钥进钥匙串；导出文件导入保留兜底：用 tdl 导出 JSON 后在设置里选文件，导入成功才记住路径（环境变量 `COLLECT_TELEGRAM_EXPORT` 仍可覆盖）。
- **YouTube**：官方 YouTube Data API v3 + Google OAuth「桌面应用」客户端（Authorization Code + PKCE，本机 `127.0.0.1` 随机端口回环回调 + 系统浏览器，只读 `youtube.readonly`；不用内嵌 WebView）。可选内置客户端：若提供环境变量 `COLLECT_YOUTUBE_CLIENT_ID` / `COLLECT_YOUTUBE_CLIENT_SECRET`（或 `.pi/secrets/youtube-client-id.txt` / `youtube-client-secret.txt`），`make release` 会经 `-ldflags "-X collect/internal/app.builtinYouTubeClientID=… -X collect/internal/app.builtinYouTubeClientSecret=…"` 注入；缺失时发布不带内置客户端的包。未注入内置客户端的包（如 `nsgo build` / `make package` 或未提供凭据的 `make release`）可以直接用：设置页会自动展开「使用自己的 OAuth 客户端」表单，填自己的 Google Cloud「桌面应用」客户端即可（**必须是「桌面应用」类型**，Web 应用类型不支持随机端口回环）；已注入内置客户端时该表单收在「高级：使用自己的 OAuth 客户端」折叠区，可填自己的 client 覆盖内置的。在「设置 → YouTube」点「连接 YouTube」在浏览器授权，首次会看到「Google 未验证此应用」提示，点「高级 → 继续」即可；refresh token 存钥匙串（`cx.Secrets()`），access token 只在内存。只同步「点赞视频」与勾选的自建播放列表（稍后观看 Watch Later 不在官方 API 开放范围，无法同步）：连接后自动补一次，之后不计流量网络下启动 App 自动补一次、侧栏「同步 YouTube」随时手动同步（刷新全部/下拉刷新也包含已连接的 YouTube）；条目以 `videoId` 去重，保留所在列表标签，详情页以 16:9 大封面展示、点封面或「打开原文」跳 YouTube。授权过期/撤销（`invalid_grant`）时提示重新连接，已入库条目保留；断开连接只清凭据、保留条目。

## MCP Server（给 Agent 搜索收藏）

应用通过 NSGo `commands` 随 macOS 包附带一个只读 CLI：`collect-mcp`（安装后在 `/Applications/Collect.app/Contents/MacOS/collect-mcp`；`nsgo build` / `make install-macos` 会自动构建并签名；Android 包不包含该命令）。它通过 **STDIO / STDOUT** 跑 MCP Server（stdout 只输出 JSON-RPC，诊断信息走 stderr），协议固定为最新版 **2026-07-28 无状态模型**：客户端先 `server/discover`，之后每个请求自带 `_meta` 协议版本/能力，不需要 `initialize` 握手，也不在服务端保存会话状态。stdin 关闭时会先等已收到请求的响应写完再退出。每次查询直接读本机 `<DataDir>/items.json` 与 `content/`，不写任何文件，所以 App 开着或关着都能用，同步后的新条目立即可搜。

MCP 客户端配置示例（路径按实际安装位置调整）：

```json
{
  "mcpServers": {
    "collect": {
      "command": "/Applications/Collect.app/Contents/MacOS/collect-mcp"
    }
  }
}
```

- `search_items`：按关键词搜索收藏。`query` 按空白拆成多个词，全部命中才算匹配（大小写不敏感），匹配标题、全文正文、URL、作者、容器、来源和标签；`source`（`telegram`/`raindrop`/`rss`/`youtube`）、`tag`、`starred`、`unread` 过滤；`limit` 默认 20 最大 100，`offset` 分页；返回 `total`/`count`/`has_more` 与每条摘要、命中上下文和 `key`。`query` 留空按收藏时间列出最新条目。
- `get_item`：按 `search_items` 返回的 `key`（`<source>:<external_id>`）读取完整条目与纯文本正文；正文可用 `offset` / `max_chars`（默认 20000，最大 200000）分页，返回 `body_chars` 与 `truncated`，以及来源、作者、标签、媒体信息等元数据。
- 数据目录默认与 App 一致（macOS：`~/Library/Application Support/dev.nsgo.collect`）；可用 `--data-dir <path>` 或环境变量 `COLLECT_DATA_DIR` 覆盖。开发时直接 `mise exec -- go run ./cmd/collect-mcp`。

## 多端同步（可选）

只同步本地用户状态与 RSS 订阅列表：星标、已读、删除墓碑，以及 RSS 订阅（URL + 标题；增删改按时间后写胜出、同时间退订优先，ETag/Last-Modified 等本机缓存不同步）；每台设备仍各自连接来源拉取条目，正文/媒体/全文/设置/来源凭据都不同步。通道使用你自己的 Cloudflare 免费账号：Worker + D1 追加加密操作日志（不用 KV/R2/Durable Objects），部署步骤与接口见 `cloudflare/sync-worker/README.md`。

- App「设置 → 多端同步」填 Worker 地址与同步密钥（32 字节 Base64，两台设备填同一个）：密钥存系统钥匙串，`HKDF-SHA256` 派生 `auth`（Worker 鉴权；Worker 只存其 SHA-256 哈希）与 `enc`（AES-256-GCM，永不上传）；D1 里只有随机 device id、序号、nonce 与密文。
- 同步时机：启动 App、回到前台、手动「立即同步」。本地改动先记 pending，下次同步先 pull 远端增量、合并后再 push 本地变更；首次同步上传当前全量状态快照（含 RSS 订阅列表），批次 `seq` 幂等，网络失败保留 pending 下次重试。
- 合并规则：已读 OR（单调）；星标按 `starredAt` 后写胜出，同时间/真并发 true 胜（OR 兜底）；删除墓碑优先且永久，来源再次拉到同 key 不复活；状态与条目解耦，远端状态先于条目到达时暂存，条目入库时再套用。RSS 订阅按 URL 后写胜出（同时间退订优先），远端新增/改名/退订会合并进本地订阅列表，退订同时清理该源未星标条目（已星标保留）。
- 清除同步配置会删除钥匙串密钥并重置本地同步设备 ID / 游标 / 首次快照标记（本地状态保留），下次需重新生成密钥并两端重配。

## 在线升级

更新走 NSGo 内置 `updater` 的 direct 通道：macOS 由 Sparkle 检查、验签、安装并重启（默认应用菜单带 `Check for Updates…`）；Android 由 NSGo 下载、校验 SHA-256 与 Ed25519 签名后交给系统安装器确认。`nsgo.yaml` 配置了 `release.github: BruceChen7/collect` 与 `updates`（Ed25519 公钥、`automatic: true`、`interval: 24h`），feed 默认是 `https://github.com/BruceChen7/collect/releases/latest/download/`；GitHub 访问不稳定时可把 `updates.feed` 切到同结构的 HTTPS 镜像，无需改 app。私钥只存本地 gitignored `.pi/secrets/nsgo-updates-key` 或环境变量 `NSGO_UPDATES_KEY`，不提交到仓库。设置页「更新」分区展示当前版本、检查更新、自动检查开关、可用版本说明与下载/安装状态；开发版本或分发渠道安装只展示原因，不发起更新。

发布流程：更新 `nsgo.yaml` 的 `version`（严格递增），在 `docs/releases/vX.Y.Z.md` 写版本说明；合入 master 后在 master 上执行 `make release`。该目标读取 `nsgo.yaml` 的版本与 `docs/releases/vX.Y.Z.md`，用本地 `.pi/secrets/`（或环境变量）的 `NSGO_UPDATES_KEY`、Android release keystore/alias/密码，，若提供内置 YouTube OAuth 客户端（`COLLECT_YOUTUBE_CLIENT_ID` / `COLLECT_YOUTUBE_CLIENT_SECRET`，或 `.pi/secrets/youtube-client-id.txt` / `youtube-client-secret.txt`）则一并注入、缺失则发布不带内置客户端的包，签名构建 `android_arm64`，调用 `scripts/verify-release.sh` 校验 appcast 与安装包（版本、长度、SHA-256、Ed25519 签名），创建并推送 tag `vX.Y.Z`，再创建非 prerelease 的 GitHub Release 上传 `dist/releases/*.*`。默认不构建 macOS 包；需要 macOS 在线升级时用 `make release RELEASE_TARGET=macos_arm64,android_arm64`（本机 ad-hoc 签名，无 Apple 公证），否则 `releases/latest/download/appcast-macos_arm64.xml` 返回 404。本地凭据默认放 gitignored `.pi/secrets/`（0600）：`nsgo-updates-key`、`android-release.p12`、`android-key-alias.txt`、`android-keystore-password.txt`、`android-key-password.txt`、`youtube-client-id.txt`、`youtube-client-secret.txt`，可用 `SECRETS_DIR` 或对应环境变量覆盖。不依赖 GitHub Actions/CI（发布全部本地执行）。

本地验证构建（需要 `NSGO_UPDATES_KEY`；如需内置 YouTube OAuth 客户端，再提供 `COLLECT_YOUTUBE_CLIENT_ID` / `COLLECT_YOUTUBE_CLIENT_SECRET` 并通过 `-ldflags` 注入）：

```sh
NSGO_UPDATES_KEY=... \
  mise exec -- nsgo build -target macos_arm64,android_arm64 -release-notes docs/releases/vX.Y.Z.md
mise exec -- scripts/verify-release.sh X.Y.Z
# 需要内置 YouTube 客户端时追加：
#   -ldflags "-X collect/internal/app.builtinYouTubeClientID=$COLLECT_YOUTUBE_CLIENT_ID -X collect/internal/app.builtinYouTubeClientSecret=$COLLECT_YOUTUBE_CLIENT_SECRET"
```

首次带在线升级的版本需要用户手动安装一次；之后由 updater 自动升级。坏版本处理：先把对应 GitHub Release 标为 prerelease（或移除其 appcast 资产）让 `releases/latest` 回退到上一稳定版，再发布更高版本 hotfix；不要复用或移动已发布版本号。当前默认只发布 Android，macOS feed 会返回 404；需要 macOS 在线升级时必须把 `appcast-macos_arm64.xml` 与 DMG 一起上传到同一 Release。

## 发布与设计依据

发布相关：`make release`（Makefile）负责本地签名构建、校验与发布 GitHub Release；`scripts/verify-release.sh`（`scripts/verifyrelease/`）离线校验 appcast 版本、长度、SHA-256 与 Ed25519 签名；`docs/releases/vX.Y.Z.md` 作为版本说明进入 appcast。

设计依据：产品原型 `.pi/prototype/2026-12-16-unified-collector-prototype.html`（本地存档，不入库；评审用原型落在 `.pi/html/<repo>/`，同样不入库；借鉴 Folo / NetNewsWire / Capy Reader / Miniflux·Omnivore / NSGo Gallery 版式）、NSGo 设计规范（token、状态可见、桌面键盘优先、移动触控优先）。动效口径见 `DESIGN.md`。

## 已知边界（v1）

- Telegram 直连为「补齐」模式（gotd）：登录后打开 App 自动补一次、点同步增量补齐并核对已删/已编辑消息，非后台实时推送；支持手机验证码 + 两步密码与扫码登录；不计流量网络下批量下载图片高清原图与视频缩略图，计费网络下只按需加载当前选中条目；旧缩略图缓存在打开详情时自动升级（计费网络不自动升级），加载失败可点「加载原图」重试；
- RSS 全文抽取只对仅提供摘要/元信息的条目在后台补抓（不计流量网络启动/同步时逐批补齐，计费网络只按需补齐当前选中条目，失败保留摘要）；WebView 富文本正文保留静态 HTML、图片、链接与表格，依赖运行时脚本的 MathJax/KaTeX 或原站交互仍需打开原文；定时轮询默认关闭，在设置里填分钟数开启，后台仍受系统电池策略限制；
- 多设备同步只同步本地状态与 RSS 订阅列表（见「多端同步」）：不定时轮询、不做实时推送、不恢复已删除条目，同步密钥丢失需清空重配；
- Raindrop token 默认走设置页存 `cx.Secrets()`（系统钥匙串），环境变量 `RAINDROP_TOKEN` 仅作开发覆盖；平台无安全存储时会在设置页明示；macOS 的 ad-hoc 签名构建（无稳定签名身份，钥匙串 ACL 授权无法沿用）改存 DataDir 的 `secrets.json`（0600，首次按账号从旧钥匙串项迁移一次），正式签名构建仍走系统钥匙串；
- YouTube 只同步「点赞视频」与自选的自建播放列表（稍后观看 / 观看历史官方 API 不提供，不做 cookie 抓取）；不做 Google 应用验证（未验证客户端首次授权需点过「未验证应用」警告；OAuth 同意屏幕需发布为「生产」，测试态 refresh token 7 天过期）；内置客户端配额为应用级共享（10k units/天），个人使用足够；未注入内置客户端的包需使用者在设置里自填「桌面应用」OAuth 客户端；
- X 收藏不在范围（Telegram Saved 里的 X 链接仍会抓取公开预览）。

## 测试说明

- `internal/sources/{raindrop,rss,telegram,x,youtube}`：Raindrop 分页（httptest）、RSS/Atom 解析、304 条件请求、OPML、全文抽取、Telegram 富文本导入/消息映射/会话加密、X 预览解析与兜底、YouTube OAuth PKCE/换票/刷新（httptest）、播放列表分页与条目映射去重；
- `internal/store`：合并保留本地状态、排序、文件往返；
- `internal/app` 界面集成测试：桌面端列表选择 + 星标、搜索过滤、移动端列表→详情→返回、Telegram 同步/缩略图/登录态、RSS 订阅管理、RSS 自动刷新冷却与计费网络暂停/恢复、YouTube 设置四态/自定义 client 保存清除/浏览器授权回调（state 校验、error、完整授权与勾选持久化）/同步 busy/断开与过期后条目保留；`TestScreenshot*` 在 `nsgo test -target macos` 下产出真窗口截图到 `internal/app/.nsgo/test/screenshots/macos/`；
- `internal/mcpserver`：搜索排序/过滤/分页/摘要/Unicode 大小写、只读快照与 offloaded 全文检索、MCP 2026-07-28 无状态 `server/discover` + `tools/call` 原始协议（无 initialize 握手）与 SDK 客户端工具往返、数据目录解析。
