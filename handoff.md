# Handoff — Collect 未做事项与下一步

> 写于 2026-12-16，基于 commit `b7d9dd7`（v1 骨架；该提交曾因作者邮箱对齐本地配置而重写，旧哈希 `02cabc5` 已替换）。原型与调研原文在 `.pi/`（见 `.pi/context.md` 的索引）。先读本文再读 `README.md`、`DESIGN.md`。
>
> 注：`.pi/` 是本机本地上下文，已在 `.gitignore` 中排除、不入库；新克隆的机器上不会有这三个文件，本文的待办结论不依赖它们存在。

## 当前状态快照

- 三端已验证（2026-12-16）：`mise exec -- nsgo check` 通过；`nsgo test` 13/13 通过；`-target macos` 真窗口截图与 `-target android` 模拟器截图均产出并已目检（`.nsgo/test/screenshots/`，该目录被 gitignore，不入库）；
- Android APK 可构建：`dist/releases/collect-0.1.0-android-arm64.apk`（5.2 MB，`dist/` 不入库，本地可重建）；
- 已实现：统一 Item 模型 + JSON 文件存储（合并保留本地状态）；Raindrop 官方 REST 同步（Test token 走环境变量 `RAINDROP_TOKEN`）；RSS 本地轮询（无后端，默认 2 个订阅硬编码在 `app.go:defaultFeeds`，ETag 条件请求）；Telegram 仅支持 tdl/Desktop 导出 JSON 导入（环境变量 `COLLECT_TELEGRAM_EXPORT`）；三栏桌面 + 移动两页界面、筛选/搜索/星标/归档/J-K-S 键盘；
- 工具链：mise 锁定 Go 1.27.5 + `github:nsgo-dev/nsgo` 0.6.0（`mise.toml`）。本机 brew 的 Go 与 `~/.local/bin/nsgo` 是脚手架期临时装的，项目不依赖它们（`go tool nsgo` 等价可用）。

## 未做事项（按优先级）

### P0-1 Telegram 直连登录（最大缺口）

现状：只有导出文件导入（`internal/sources/telegram.go` 的 `TelegramImport`），界面按钮仅在设了 `COLLECT_TELEGRAM_EXPORT` 时真正导入，否则只显示路径说明。

要做：

1. 选型决策（先写 ADR 再编码）：(a) 调外部 `tdl`（iyear/tdl）做定时导出再导入——零登录态风险、可先落地；(b) 进程内 MTProto（Go 侧 gotdlib 类库）直连——体验完整但要管 session 与限速。调研结论在 `.pi/research/2026-12-16-collect-x-telegram-raindrop-rss-feasibility.md` 第 2 节（Bot API 不通、官方对非官方客户端登录账号的警告原文、Telethon 已 archived、Kurigram 是活跃 Pyrogram 分支）；
2. 登录态保管：session 只进系统钥匙串/`cx.Secrets()` 或 DataDir 下权限 0600 文件，禁止进普通 Storage 与日志；
3. 限速与退避：遍历 Saved Messages 按 FloodWait 退避、分页拉取、媒体只下缩略图（已定策略：缩略图先行、原图按需）；
4. 范围确认：仅 Saved Messages 对话内容；频道内只点收藏未转存的内容采不到，需要用户先转存（导入路径已如此）。

验收：全新安装能扫码/验证码登录 → 同步 Saved → 增量同步不重复（external_id=message_id 去重已就绪）；失败可见原因且不清空本地数据。

### P0-2 设置页与凭据安全（Raindrop token 收口）

现状：`RAINDROP_TOKEN` 环境变量（`app.go:syncRaindrop`），仅开发期可用。

要做：设置页表单填 Test token，存 `cx.Secrets()`（NSGo 技能文档明示：token 类只进 Secrets，不进 Storage）；同步按钮从设置读 token；环境变量保留作开发覆盖。Telegram 的 `COLLECT_TELEGRAM_EXPORT` 一并收进设置页（文件选择器 `cx.PickFiles`）。

验收：无环境变量时在设置页填 token 即可同步 Raindrop；重启 app token 仍可读；仓库中无明文 token。

### P1-1 RSS 订阅管理界面

现状：订阅硬编码 2 条（HN、NSGo Releases）；`ParseOPML` 已实现但没有 UI 入口；轮询只在点同步时发生，校验器（ETag）只存内存，重启丢失（只是多拉一次，无数据错误）。

要做：订阅列表持久化（Feed 集合进 store 或独立小 JSON：URL/Title/ETag/LastModified/lastPolledAt/interval）；添加/删除订阅 UI；OPML 导入/导出（移动端走文件选择器）；桌面端打开时自动轮询 + 可选定时（Android 后台轮询尽力而为，见下「已知边界」）。

验收：导入一份 OPML（含分组嵌套）→ 订阅落库 → 同步后条目按 feed 名进统一列表；重启后 ETag 生效（第二次同步 304 不重复入库）。

### P1-2 RSS 全文抽取

现状：只有 feed 自带摘要或 `content:encoded` 全文；无全文时详情页提示「打开原文」。

要做：选型 Go readability 类库（评估：是否纯 Go、是否能在 Android arm64 构建、许可证），在适配器层对 article 类条目补抓全文并落 `Body`；失败静默保留摘要。注意挡在详情页的合规问题：抽取只对已订阅源逐条做，不做全网爬取。

验收：任选一个只有摘要的源，条目详情出现全文段落；无全文的源行为不变。

### P1-3 X（Twitter）收藏适配器

状态：v1 明确不做，路线已调研清楚（报告第 1 节），随时可加：官方 API `GET /2/users/{id}/bookmarks` + 收藏夹端点，OAuth 2.0 `bookmark.read`，Owned Reads 定价 $0.001/条（3000 条首同步约 $3，24h 去重）；免费备胎 twikit 逆向内部 API 但脆弱。侧栏加一行即可（`Source` 加枚举值、筛选 Tabs 加选项）。

验收：OAuth 授权一次 → 书签与收藏夹同步入库、按文件夹进 `container`；增量同步成本可预期（控制台小额实测确认 expansions 计费口径）。

### P2-1 多设备同步

现状：每台设备各自从来源拉取，本地状态（星标/已读/归档）不同步、无后端是已确认的产品决策（用户 2026-12-16 同意不用 RSS 后端精神延伸至全局本地优先）。

要做：先决策再编码，候选：(a) 同步文件夹（Syncthing 同步 DataDir 文件，冲突合并走现有 Upsert 语义）；(b) 自建极简同步服务（只传 Item JSON，用户自托管）。决策前不要动工。

验收：两台设备互改星标/归档后最终一致，无条目丢失或复活已删归档。

### P2-2 打磨项（原型已有口径、代码待补）

- 同步按钮 Busy 态（`ui.Button.Busy` 已有接口）与「正在同步」长状态；
- 详情页「复制链接」真正写系统剪贴板（现为状态文案占位，`detail.go`）；
- 列表首入场 stagger 波浪（DESIGN.md 动效清单标「待实现核对」）；
- 媒体下载管理：Raindrop cover 缓存、Telegram 媒体按需下载后回填 `Media.LocalPath`、详情页内联看图/播视频（现在只显示元信息行）；
- 详情正文可选文本已开（SelectableOn），高亮/笔记未做（Omnivore 式标注在原型借鉴里，产品未承诺）；
- 应用图标（`assets/Icon.png` 1024 或 macOS `.icon`）与启动图；`nsgo.yaml` 仍是模板默认名/版本；
- 无 Xcode 环境下 iOS 目标不可用（本机无 Xcode，与产品无关，iOS 不在目标内）。

## 已知边界（不是 bug）

- Android 后台轮询受系统电池策略限制，是「尽力而为」：桌面常驻可靠，手机以打开 App 时同步为准；不要为此引入常驻服务或同步后端（与已定决策冲突，需重新拍板）。
- Telegram 只采 Saved Messages 对话；频道内收藏标记未转存时不可见（见 P0-1 第 4 条）。
- NSGo API 尚不稳定（官方 README 明示）：升级 nsgo 版本前先 `nsgo check` + 全测试 + 双端截图，API 细节以模块源码为准（`go list -m -f {{.Dir}} github.com/nsgo-dev/nsgo`），不要凭记忆写签名。
- 演示种子数据只在空库首次启动写入（`demo.go`）；连接真实来源后如需清理演示条目，删 DataDir 的 `items.json` 重启即可（会重新种子，届时注意）。

## 验收金标准（每个里程碑收尾必跑）

```sh
mise exec -- nsgo check
mise exec -- nsgo test
mise exec -- nsgo test -target macos -run TestScreenshot .   # 目检 .nsgo/test/screenshots/macos/
mise exec -- nsgo build -target android_arm64                # 产物在 dist/releases/
mise exec -- nsgo test -target android -run TestScreenshotMobile .  # 模拟器真机核对（有设备时）
```
