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
  settings/                      设置 Dialog
```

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
