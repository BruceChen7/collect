# Collect · 统一收藏箱

本地优先的统一收藏客户端：把 **Telegram Saved Messages、Raindrop 收藏、RSS 订阅** 收进一个列表，点开直接读、可跳原文、可星标归档。无后端、无账号体系，数据只存本机。v1 不含 X（Twitter 官方 API 路线已调研，后续加源只需新增适配器）。

技术栈：[NSGo](https://github.com/nsgo-dev/nsgo)（Go 后端、signals/memos、flexbox，各平台原生绘制），同一套 Go 代码出 macOS 与 Android 两端。依赖由 mise 管理（见 `mise.toml`：Go 1.27.5 + nsgo 0.6.0）。

## 运行

```sh
mise install          # 装 Go 1.27.5 与 nsgo 0.6.0（首次）
mise exec -- nsgo dev                 # macOS 本地运行（热重载）
mise exec -- nsgo dev -target android # Android 设备/模拟器
mise exec -- nsgo check               # vet（含 catalog 检查）
mise exec -- nsgo test                # 全部测试（逻辑层 + 界面流程）
mise exec -- nsgo build -target macos_arm64,android_arm64
```

不装 mise 时可用 `go tool nsgo <命令>`（go.mod 的 `tool` 行已锁定同一版本）。

首次启动无数据时写入演示条目；连接来源后通过侧栏「同步」按钮拉真实数据：

- **Raindrop**：在「设置」里填 Test token（app.raindrop.io → Settings → Integrations），保存后进系统钥匙串（`cx.Secrets()`），重启仍可读；启动环境变量 `RAINDROP_TOKEN` 仍可作开发覆盖（优先于钥匙串）。点「同步 Raindrop」全量增量拉取（50 条/页，本地合并去重，保留本地星标/已读/归档状态）。
- **RSS**：首次启动把默认订阅（Hacker News、NSGo Releases，`internal/app/sync.go` 的 `defaultFeeds`）播种进 `settings.json` 的 `feeds`（`feeds_seeded` 标记只播种一次，之后以该列表为准）；在「设置」里管理订阅：添加（URL + 可选标题）、删除、OPML 导入（桌面选文件、移动端临时副本）、OPML 导出（`internal/sources/rss` 的 `BuildOPML`/`ParseOPML`）。打开 App 自动轮询一次，侧栏「同步 RSS（本地轮询）」随时手动同步；条件请求校验器（ETag/Last-Modified）按 URL 持久化在 `settings.json`，重启后第二次同步走 304 不重复入库。摘要过短的条目会自动抓原文抽全文（失败保留摘要）；设置里可开定时轮询（分钟，0=关闭）。
- **Telegram**：在「设置」里填 my.telegram.org 申请的 `api_id`，把 `api_hash` 存钥匙串，再用手机号登录（验证码 + 两步验证密码）。登录后侧栏按钮变为「同步 Telegram」，点它增量补齐 Saved Messages，打开 App 也会自动补齐一次；未登录时该按钮仍是「导入 Telegram 导出」兜底导入。登录后图片/视频缩略图会在后台预取并显示在列表与详情（原图按需，缓存到 DataDir 的 `media/`，本地已有缓存会自动复用）；保存的 X（Twitter）推文链接会在后台抓取公开预览信息（作者、正文、链接卡片/图片预览）回填标题、摘要与详情，Telegram 网页预览元信息也会用于新同步的链接；登录会话 AES-GCM 加密存 DataDir、密钥进钥匙串；导出文件导入保留兜底：用 tdl 导出 JSON 后在设置里选文件，导入成功才记住路径（环境变量 `COLLECT_TELEGRAM_EXPORT` 仍可覆盖）。

## 在线升级

更新走 NSGo 内置 `updater` 的 direct 通道：macOS 由 Sparkle 检查、验签、安装并重启（默认应用菜单带 `Check for Updates…`）；Android 由 NSGo 下载、校验 SHA-256 与 Ed25519 签名后交给系统安装器确认。`nsgo.yaml` 配置了 `release.github: BruceChen7/collect` 与 `updates`（Ed25519 公钥、`automatic: true`、`interval: 24h`），feed 默认是 `https://github.com/BruceChen7/collect/releases/latest/download/`；GitHub 访问不稳定时可把 `updates.feed` 切到同结构的 HTTPS 镜像，无需改 app。私钥只放 CI Secret `NSGO_UPDATES_KEY`，不提交到仓库。设置页「更新」分区展示当前版本、检查更新、自动检查开关、可用版本说明与下载/安装状态；开发版本或分发渠道安装只展示原因，不发起更新。

发布流程：更新 `nsgo.yaml` 的 `version`（严格递增），在 `docs/releases/vX.Y.Z.md` 写版本说明；合并后打 tag `vX.Y.Z` 并 push。`.github/workflows/release.yml` 目前只构建并发布 `android_arm64`（节省 CI 额度）：校验 tag 与 `nsgo.yaml` 版本一致、跑 `nsgo check` 与 `nsgo test`、用 `NSGO_UPDATES_KEY` 签 appcast、用 Android release keystore 签 APK、调用 `scripts/verify-release.sh <version> android_arm64` 校验 appcast 与安装包（版本、长度、SHA-256、Ed25519 签名），最后创建非 prerelease 的 GitHub Release。workflow 不构建 macOS 包；需要 macOS 在线升级时在本地 `NSGO_UPDATES_KEY=... mise exec -- nsgo build -target macos_arm64 -release-notes docs/releases/vX.Y.Z.md` 后把 `appcast-macos_arm64.xml` 与 DMG 手动补进同一 Release（缺 macOS appcast 时 `releases/latest/download/appcast-macos_arm64.xml` 返回 404）。发布前必须在仓库 Secrets 配好 `NSGO_UPDATES_KEY`、`ANDROID_KEYSTORE_BASE64`、`ANDROID_KEY_ALIAS`、`ANDROID_KEYSTORE_PASSWORD`、`ANDROID_KEY_PASSWORD`（Android release keystore 与密码/别名已生成并保存在本地 gitignored `.pi/secrets/`（0600），并已写入对应 GitHub secrets）。CI 不再需要 Apple 签名/公证 secrets；本机做 macOS 签名与公证时再按 NSGo 的 `sign` / `NSGO_NOTARY_*` 配置，不写入仓库。

本地验证构建（需要 `NSGO_UPDATES_KEY` 环境变量）：

```sh
NSGO_UPDATES_KEY=... mise exec -- nsgo build -target macos_arm64,android_arm64 -release-notes docs/releases/vX.Y.Z.md
mise exec -- scripts/verify-release.sh X.Y.Z
```

首次带在线升级的版本需要用户手动安装一次；之后由 updater 自动升级。坏版本处理：先把对应 GitHub Release 标为 prerelease（或移除其 appcast 资产）让 `releases/latest` 回退到上一稳定版，再发布更高版本 hotfix；不要复用或移动已发布版本号。每次稳定发布必须同时包含 `appcast-macos_arm64.xml` 与 `appcast-android_arm64.xml`，任一缺失会让对应平台 feed 404。

## 架构

```
main.go                          入口：nsgo.Run(app.Root)
internal/model                   统一 Item 形状（source/external_id/kind/media/tags/container/raw）
internal/store                   单文件 JSON 存储；Upsert 合并时本地状态（星标/已读/归档）永不被覆盖
internal/app                     应用状态（signals/memos）与编排
  app.go                         状态结构、Root、桌面/移动布局、过滤
  actions.go                     选择、星标、归档、打开原文、复制链接
  sync.go                        三源同步编排、RSS 轮询、Telegram 导出导入
  settings.go                    设置文件持久化与开启/关闭设置
  credentials.go                 Raindrop token / Telegram 凭据状态与导出路径
  rss_feeds.go                   RSS 订阅增删、OPML 导入导出、轮询间隔
  telegram.go                    gotd 登录桥接、Saved 增量补齐、缩略图预取/缓存
  update.go                      updater.Status 到更新页视图的纯函数与检查/自动开关接线
  xpreview.go                    X/Twitter 链接预览后台回填
  wiring.go                      把应用状态接到 UI 各领域组件
  demo.go                        演示种子数据（仅空库首次启动）
internal/sources                 纯 Go 来源适配器（无 UI 依赖）
  raindrop/                      官方 REST：GET /rest/v1/raindrops/0 分页，Bearer Test token
  rss/                           本地轮询：RSS 2.0 / Atom / JSON Feed 解析、OPML、条件请求、全文抽取
  telegram/                      导出导入、消息映射、实时补齐、加密会话
  x/                             X/Twitter 链接预览（syndication + oEmbed 兜底）
  sourceutil/                    适配器共享的时间/文本小工具
internal/ui                      界面领域包（ui 组件 + 主题 token）
  theme/                         浅色/深色语义色板与来源色
  kit/                           共享文本/布局/图标/媒体/格式化助手
  sidebar/                       侧栏
  list/                          收件箱列表、移动端列表与底部页签
  detail/                        详情面板与预览
  settings/                      设置 Dialog（来源面板 + 更新分区）
```

发布相关：`.github/workflows/release.yml` 负责签名构建、校验与发布 GitHub Release；`scripts/verify-release.sh`（`scripts/verifyrelease/`）离线校验 appcast 版本、长度、SHA-256 与 Ed25519 签名；`docs/releases/vX.Y.Z.md` 作为版本说明进入 appcast。

设计依据：原型 `.pi/html`（scratch 区，借鉴 Folo / NetNewsWire / Capy Reader / Miniflux·Omnivore / NSGo Gallery 版式）、NSH/NSGo 设计规范（token、状态可见、桌面键盘优先、移动触控优先）。动效口径见 `DESIGN.md`。

## 已知边界（v1）

- Telegram 直连为「补齐」模式（gotd）：登录后打开 App 自动补一次、点同步增量补齐，非后台实时推送；仅支持手机验证码 + 两步密码登录（QR 登录未做）；媒体缩略图自动下载内联预览，原图按需；
- RSS 全文抽取只对摘要过短的条目逐条补抓（失败保留摘要）；定时轮询默认关闭，在设置里填分钟数开启，后台仍受系统电池策略限制；
- 多设备同步未做（每台设备各自从来源拉取，本地状态不同步）；
- Raindrop token 默认走设置页存 `cx.Secrets()`（系统钥匙串），环境变量 `RAINDROP_TOKEN` 仅作开发覆盖；平台无安全存储时（web、无 Secret Service 的 Linux）会回落到环境变量并在设置页明示；
- X 收藏不在 v1。

## 测试说明

- `internal/sources/{raindrop,rss,telegram,x}`：Raindrop 分页（httptest）、RSS/Atom 解析、304 条件请求、OPML、全文抽取、Telegram 富文本导入/消息映射/会话加密、X 预览解析与兜底；
- `internal/store`：合并保留本地状态、排序、文件往返；
- `internal/app` 界面集成测试：桌面端来源筛选 + 星标、搜索过滤、移动端列表→详情→返回、Telegram 同步/缩略图/登录态、RSS 订阅管理；`TestScreenshot*` 在 `nsgo test -target macos` 下产出真窗口截图到 `internal/app/.nsgo/test/screenshots/macos/`。
