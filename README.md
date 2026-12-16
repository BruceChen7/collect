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

- **Raindrop**：在启动环境设置 `RAINDROP_TOKEN`（app.raindrop.io → Settings → Integrations → Test token）。点「同步 Raindrop」全量增量拉取（50 条/页，本地合并去重，保留本地星标/已读/归档状态）。
- **RSS**：点「同步 RSS（本地轮询）」直连默认订阅（Hacker News、NSGo Releases），带条件请求（ETag/Last-Modified），无新内容返回 0 条。订阅列表目前硬编码在 `app.go` 的 `defaultFeeds`，OPML 解析器在 `internal/sources/rss.go`（`ParseOPML`），界面导入入口待补。
- **Telegram**：直连登录是后续里程碑。当前路径：用 tdl 导出 Saved Messages 的 JSON，设置 `COLLECT_TELEGRAM_EXPORT=<文件路径>` 后点「导入 Telegram 导出」。

## 架构

```
internal/model     统一 Item 形状（source/external_id/kind/media/tags/container/raw）
internal/store     单文件 JSON 存储；Upsert 合并时本地状态（星标/已读/归档）永不被覆盖
internal/sources   三源适配器（纯 Go，无 UI 依赖）
  raindrop.go      官方 REST：GET /rest/v1/raindrops/0 分页，Bearer Test token
  rss.go           本地轮询：RSS 2.0 / Atom / JSON Feed 解析 + OPML 解析 + 条件请求
  telegram.go      导出文件导入：富文本拼纯文本、首链接作 URL、媒体初步映射
app.go             状态（signals/memos）、同步编排（goroutine + cx.Post 回主线程）
sidebar/listpane/detail  界面（ui 层组件 + 主题 token，见 theme.go）
demo.go            演示种子数据（仅空库首次启动）
```

设计依据：原型 `.pi/html`（scratch 区，借鉴 Folo / NetNewsWire / Capy Reader / Miniflux·Omnivore / NSGo Gallery 版式）、NSH/NSGo 设计规范（token、状态可见、桌面键盘优先、移动触控优先）。动效口径见 `DESIGN.md`。

## 已知边界（v1）

- Telegram 没有直连登录（Bot API 读不了自己的 Saved；MTProto 登录需单独里程碑处理 session 与限速）；
- RSS 订阅列表硬编码、无 OPML 导入界面、无全文抽取（feed 有 `content:encoded` 时用全文，否则摘要）；
- 多设备同步未做（每台设备各自从来源拉取，本地状态不同步）；
- Raindrop token 走环境变量，正式设置页应改走 `cx.Secrets()`（系统钥匙串）；
- X 收藏不在 v1。

## 测试说明

- `internal/sources`：Raindrop 分页（httptest）、RSS/Atom 解析、304 条件请求、OPML、Telegram 富文本导入；
- `internal/store`：合并保留本地状态、排序、文件往返；
- 根包界面测试：桌面端来源筛选 + 星标、搜索过滤、移动端列表→详情→返回；`TestScreenshot*` 在 `nsgo test -target macos` 下产出真窗口截图到 `.nsgo/test/screenshots/macos/`。
