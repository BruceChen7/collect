# .pi 上下文索引 — Collect 项目背景

本目录是会话上下文归档（不是运行时数据，勿被 app 代码引用）。handoff/待办在仓库根 `handoff.md`，先读它。

## 本目录内容

| 文件 | 内容 |
|---|---|
| `research/2026-12-16-collect-x-telegram-raindrop-rss-feasibility.md` | 四路调研原文：X 官方 API 与 Owned Reads 定价、Telegram 三路线、Raindrop API 规格、RSS 栈与现成客户端核实，带一手引用。所有「为什么这样选型」的问题先查它。 |
| `prototype/2026-12-16-unified-collector-prototype.html` | 批准过的 HTML 产品原型（桌面三栏可点击 + Android 双帧 + 借鉴来源与数据形状）。注意：原型中 RSS 后端写的是 Miniflux 托管，用户已裁决不用后端（见下决策表），以仓库代码为准。 |

## 决策记录（2026-12-16，用户逐项确认）

| 决策 | 内容 | 依据 |
|---|---|---|
| 框架 | NSGo（`nsgo-dev/nsgo`，Go 后端），不是 NSH（TSX/Rust）。用户在 GitHub（BruceChen7）star 过 nsgo-dev/nsgo，据此定位。 | 用户原话「NSHgo 不是 NSH，我有 star 这个项目」 |
| 平台 | macOS + Android（arm64），同一 Go 代码；不做 iOS/Windows/Web（nsgo.yaml targets 已收敛到这两项） | 用户需求 |
| 首版范围 | Telegram Saved + Raindrop + RSS；X 明确推迟（P1-3） | 用户「先不做 x 的收藏」 |
| RSS 后端 | 不用 Miniflux/FreshRSS，客户端本地轮询写统一表；保留日后接外部阅读器为来源的可能性 | 用户「RSS 后端可以不用吗」→「先同意，不用后端」 |
| 应用名 | 「Collect · 统一收藏箱」（原型默认名，用户同意默认） | 用户「其他的都选同意」 |
| Telegram 媒体 | 缩略图/元信息先行，原图大文件按需拉取 | 同上 |
| 依赖管理 | mise 管 Go 1.27.5 与 nsgo 0.6.0（`mise.toml`，github backend 装 nsgo CLI 已实测可行） | 用户「用 Mise 管理依赖」 |
| 仓库位置 | `~/work/collect`，本地 git（commit `02cabc5` 起），无远程 | 用户「项目放到 work 目录下」 |

## 环境事实（本机，2026-12-16）

- 机器：macOS arm64；Go 曾为 1.24.3，已用 brew 升到 1.27.5（项目不依赖 brew Go，走 mise）；nsgo CLI v0.6.0 经官方 install.sh 装在 `~/.local/bin`（同上，项目走 mise/go tool）；
- `nsgo doctor`：macos_arm64 build/run ✓，android_arm64 build/run ✓（模拟器 emulator-5554 arm64-v8a 在线，NDK 29 在 brew 路径），无 Xcode（iOS 目标不可建，不在目标内），无 Chrome（web 测试不可用）；
- GitHub 搜索在该环境速率受限时可用 `gh` CLI（已登录 BruceChen7）；`web_search` 工具后端当时故障，调研改用 curl 直抓一手页（报告末有方法说明）。

## NSGo 开发坑（实测踩过，写码前先看）

1. `core.NewSignal[T comparable]`：`[]model.Item` 这类切片不能直接 NewSignal，要 `NewSignalFunc(cx, v, equal)`；memo 同理用 `NewMemoFunc`。短路写法给 equal 返回 false 可接受（每次 set 都算变化）。
2. `ui.List` 行宽：行容器不给宽度约束时按内容宽测量，文本溢出列表右缘。行 View 必须 `Width: core.Pct(100)`，标题/摘要 Text 的 StyleFunc 里加 `FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)`，MaxLines 才生效。
3. 字重常量是 `core.FontWeightNormal`（不是 Regular，`ui.Regular` 是它的别名）；`CornerRadius` 是 Points 数值，不能传 `core.Pt()`（那是 Length）；文本可选中用 `core.SelectableOn`。
4. `cx.Palette()` 返回值、其 `Color(name)` 是指针方法，先赋局部变量再调。
5. 主题：`cx.SetTheme(newTheme())` 模式见 `examples/feed/theme.go`（照抄结构：DefaultTheme().Clone() 后设 Palette 字段 + SetColor 命名色）；组件里颜色经 `ui.ColorsOf(cx)` 的 Text/Muted/Faint/Accent 函数传，不要在组件里写 RGB 字面量（品牌色图标上的白除外）。
6. 组件只跑一次：Body 里直接 `signal.Get()` 只取一次快照。动态文本一律 ContentFunc/TextFunc，动态样式走 StyleFunc，动态列表走 Count/Key/Row 函数——本仓 `listpane.go:itemRow` 是现成范例（行内用 `core.Untracked(cx, row.Index)` 取索引）。
7. 后台 goroutine 禁止直接写 signal：用 `cx.Post(...)` 回主线程（见 `app.go` 三个 sync 方法）。
8. 截图验证：`nsgo test -target macos|android -run TestScreenshot...`，PNG 落 `.nsgo/test/screenshots/<target>/`；headless 下 Screenshot 只打日志。nsgotest 默认是手机形态（390×844、phone idiom），测桌面布局要加 `nsgotest.Size(1240,800)` + `nsgotest.Idiom(core.IdiomDesktop)`。
9. 官方技能文档在模块内：`$(go list -m -f {{.Dir}} github.com/nsgo-dev/nsgo)/skills/nsgo/SKILL.md` 与 `examples/feed`、`examples/gallery` 都是可抄结构的真源；签名以本版本源码为准（API 未稳定）。

## 验证基线（commit 02cabc5 时点）

- `mise exec -- nsgo check` ✓；`mise exec -- nsgo test` 13/13 ✓；
- `-target macos` 截图测：desktop-home.png / mobile-home.png 目检通过（标签竖排、文本溢出两问题已修并复拍确认）；
- `-target android` 截图测 + APK 构建 ✓（`dist/releases/collect-0.1.0-android-arm64.apk`）。

## 代码地图（与 README 架构节互补，这里只记落点）

- 状态与同步编排：`app.go`（`app` 结构、`filterItems` 纯函数在这里，可单测扩展）；
- 界面：`sidebar.go`（侧栏行/来源行）、`listpane.go`（Tabs/列表行/移动页/底部页签）、`detail.go`（工具栏/正文/媒体/链接卡/标签/溯源）、`widgets.go`（tile/图标映射/时间格式）、`theme.go`（token）、`demo.go`（种子）；
- 纯逻辑：`internal/model`、`internal/store`、`internal/sources`（raindrop/rss/telegram + `sources.go` 的 Adapter/Importer 接口）。新来源按 Adapter 接口接入，UI 的 Source 枚举在 `internal/model`，筛选 Tabs 在 `listpane.go:sourceTabs`。
