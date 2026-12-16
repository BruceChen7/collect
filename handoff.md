# Handoff — Collect 未做事项与下一步

> 写于 2026-12-16，基于 commit `b7d9dd7`（v1 骨架；该提交曾因作者邮箱对齐本地配置而重写，旧哈希 `02cabc5` 已替换）。原型与调研原文在 `.pi/`（见 `.pi/context.md` 的索引）。先读本文再读 `README.md`、`DESIGN.md`。
>
> 目录结构已按领域重组：应用状态/编排在 `internal/app/`，界面领域包在 `internal/ui/{theme,kit,sidebar,list,detail,settings}/`，来源适配器在 `internal/sources/{raindrop,rss,telegram,x,sourceutil}/`；下文旧文件路径仅作历史记录。
>
> 更新 2026-12-16：P0-2 已完成（见下，未提交）。P0-1 仍是最高优先未完成项，卡在选型拍板。
>
> 注：`.pi/` 是本机本地上下文，已在 `.gitignore` 中排除、不入库；新克隆的机器上不会有这三个文件，本文的待办结论不依赖它们存在。

## 当前状态快照

- 三端已验证（2026-12-16）：`mise exec -- nsgo check` 通过；`nsgo test` 87/87 通过；`-target macos` 真窗口截图与 `-target android` 模拟器截图均产出并已目检（`.nsgo/test/screenshots/`，该目录被 gitignore，不入库）；
- Android APK 可构建：`dist/releases/collect-0.1.0-android-arm64.apk`（8.3 MB，`dist/` 不入库，本地可重建）；
- 已实现：统一 Item 模型 + JSON 文件存储（合并保留本地状态）；媒体内联预览（Raindrop cover / Telegram 缩略图自动下载）；Raindrop 官方 REST 同步（Test token 存设置页系统钥匙串，环境变量 `RAINDROP_TOKEN` 优先覆盖）；RSS 本地轮询（无后端，订阅列表首次启动从 `app.go:defaultFeeds` 播种进 `settings.json` 后在设置页管理，ETag/Last-Modified 校验器按 URL 持久化，打开 App 自动轮询一次、可设定时轮询；仅提供摘要的条目后台抽全文并保留已抽正文）；Telegram 直连补齐（gotd 登录，打开自动补一次、同步增量补齐，导出文件导入保留兜底）；三栏桌面 + 移动两页界面、筛选/搜索/星标/归档/J-K-S 键盘；
- 工程：`Makefile`（`make fmt` 全仓 gofmt、`make package` 双端打包到 `dist/`）；mise 锁定 Go 1.27.5 + `github:nsgo-dev/nsgo` 0.6.0（`mise.toml`）。本机 brew 的 Go 与 `~/.local/bin/nsgo` 是脚手架期临时装的，项目不依赖它们（`go tool nsgo` 等价可用）。

### 在线升级（已完成，2026-12-16）

- `nsgo.yaml` 增加 `release.github: BruceChen7/collect` 与 `updates`（Ed25519 公钥 `key: o3asPoaamW7qSqcOUvdfWpaPjaSuxh9lqw35MOp1mTI=`，key id `3d873488bfa3c91f`，`automatic: true`，`interval: 24h`，feed 默认 `releases/latest/download/`）。私钥只存本地 `.pi/secrets/nsgo-updates-key`（0600，gitignored）或环境变量 `NSGO_UPDATES_KEY`；不要提交进库，轮换会让旧客户端拒收新 appcast。
- App 侧：`internal/app/update.go` 提供 `updateViewState` 纯函数（Self / Page / Store / Development / Channel / Unavailable、可用版本/notes、下载/安装进度、上次检查）与 `updateView` / `checkUpdates` / `setAutoUpdateChecks`；`wiring.go` 传入 `settingsui.UpdateProps`；自动检查开关用本地 `updateAuto` signal 保证 macOS 原生偏好与 Android 分区存储切换后界面即时刷新。
- 设置页：`internal/ui/settings/update.go` 新增第 4 分区「更新」（`PaneUpdate`，桌面导航项 + 移动总览行 + 详情页），展示当前版本、在线升级状态/版本说明/上次检查/检查更新按钮、自动检查开关、进度条/百分比与能力说明；开发/商店/渠道构建禁用按钮并显示原因。macOS 默认应用菜单在 Sparkle 启用后自带 `Check for Updates…`（未自定义应用菜单）；Android 自动检查由 NSGo backend `updater.CheckDaily` 负责。
- 发布：不走 CI，改由 master 上 `make release` 本地发布（`Makefile`，`RELEASE_TARGET` 默认 `android_arm64`）：读取 `nsgo.yaml` 版本与 `docs/releases/vX.Y.Z.md`，从 `.pi/secrets/` 或环境变量取 `NSGO_UPDATES_KEY` 与 Android release keystore（`android-release.p12`、`android-key-alias.txt`、密码文件），`nsgo check` + `nsgo build -target ... -keystore ... -key-alias ... -release-notes ...`；`scripts/verify-release.sh "$version" <targets>` 校验版本、长度、SHA-256 与 Ed25519 签名；创建并推送 tag `vX.Y.Z`，再创建非 prerelease GitHub Release 上传 `dist/releases/*.*`。默认不构建 macOS；需 mac 在线升级时 `make release RELEASE_TARGET=macos_arm64,android_arm64` 并把 `appcast-macos_arm64.xml` + DMG 一起上传（缺 mac appcast 会让 mac feed 404）。
- 验证：`nsgo check` 通过；`nsgo test` 123 passed（新增 `TestUpdateViewState` 纯函数矩阵、`TestSettingsUpdatePaneCheckAndAuto`、`TestSettingsUpdatePaneAvailableState`、`TestSettingsUpdatePaneUnavailableCapability`，并扩展设置页 Tab 键盘导航与截图用例）；用本地 `NSGO_UPDATES_KEY` 构建双端成功产出 `appcast-macos_arm64.xml` / `appcast-android_arm64.xml` 与签名，`mise exec -- scripts/verify-release.sh 0.1.0` 验证两个安装包 SHA-256/Ed25519 通过；macOS 截图 `desktop-settings-update.png`、`mobile-settings-update.png` 已目检。
- Android 签名已配置：本地生成固定 release keystore `.pi/secrets/android-release.p12`（PKCS12，alias `collect`，密码在 `.pi/secrets/android-*-password.txt`，base64 在 `.pi/secrets/android-release.p12.b64`，均 0600/gitignored），已写入 GitHub repo secrets `ANDROID_KEYSTORE_BASE64`、`ANDROID_KEY_ALIAS`、`ANDROID_KEYSTORE_PASSWORD`、`ANDROID_KEY_PASSWORD`；带 `-keystore .pi/secrets/android-release.p12 -key-alias collect` 构建 APK 不再出现 debug key 警告，`verify-release.sh` 通过。**务必离线备份 keystore 与密码；丢失后已安装用户无法原地升级。**
- 默认发布目标不构建 macOS 包，因此 Apple 签名/公证 secrets 不再需要；本地如需 macOS 分发可自备 Developer ID + notary 凭据（本机目前 0 identities，无证书）；个人自用可本地 ad-hoc 构建（Sparkle 仍校验 appcast Ed25519 签名，首次安装需右键打开或 `xattr -dr com.apple.quarantine /Applications/collect.app`），但需手动把 macOS appcast/DMG 上传到 Release 才能走 mac 在线升级。
- 已手动发布 Android 版本（2026-12-16）：`v0.1.0`（首个含 updater，需手动安装 APK）、`v0.1.1`（latest appcast 指向它，用于验证在线升级）与 `v0.1.2`（Android 安全区/紧凑工具栏与系统返回修复）；均用本地 release keystore + `NSGO_UPDATES_KEY` 签名，`verify-release.sh <version> android_arm64` 通过，`releases/latest/download/appcast-android_arm64.xml` 返回 0.1.2。GitHub Actions 的 macOS runner 排队 >10 分钟，已取消释放额度并关闭 GitHub Actions；`.github/workflows/release.yml` 已删除，改由 `make release` 手动发版。尚未做 Android 真机实际点更新/回滚演练；无 macOS appcast（默认不构建 mac 包，mac feed 目前 404）。

## 未做事项（按优先级）

### P0-1 Telegram 直连登录（补齐版）✅ 已完成并真机验证（2026-12-16）

选型结论（用户 2026-12-16 拍板）：方案 B 进程内 gotd（`github.com/gotd/td` v0.180.0，纯 Go），补齐模式不做实时订阅——用户确认「打开补齐就行」。导出文件导入保留兜底。

已实现（`telegram.go` + `internal/sources/telegram_live.go`/`telegram_session.go`）：

- 登录：设置页填 my.telegram.org 的 `api_id`（存 `settings.json`）+ `api_hash`（存 `cx.Secrets()`），手机号 → 验证码 → 两步验证密码分步登录（gotd `auth.Session` 状态机经 channel 桥接 UI）；登出先走 `AuthLogOut`，服务器失败则保留本机会话与密钥并提示重试、凭据不可用时明确只删本机，服务器成功或跳过才删本机会话与密钥；
- 会话保管：gotd session 字节 AES-GCM 加密存 DataDir `telegram.session`（0600），32B 密钥 base64 进 `cx.Secrets()`（account `telegram_session_key`）；平台无安全存储时登录直接失败并明示，不落明文；
- 补齐：`MessagesGetHistory` 以 `settings.json` 里持久化的连续游标（`telegram_sync_cursor`）为水位分页拉取（`MinID`/`OffsetID`）；首次播种以 `telegram_sync_seeded` 标记一次（播种值取本地最大 message_id、可为 0，播种后即使游标为 0 也永不从本地条目重算，水位即游标快照），拉到的条目先经 Upsert 落库，再合并写回 `settings.json`，写回成功才回主线程更新内存游标（写回失败仅提示游标未持久化、内存游标保持旧值、下次重叠补齐）；同步失败回 `idle` 步态（设置页显示「开始登录」而非「取消登录」），成功才置 `done`，登出操作与同步同享 10 分钟超时，失败保留已拉条目并报错、下次重叠补齐（Upsert 去重）；FloodWait 按服务端秒数退避重试（单次补齐总上限 5 次、单次等待上限 120 秒）；消息映射复用导出导入口径（实体首链接、UTF-16 偏移切片、媒体元信息）；打开 App 时检测到会话后自动补齐一次，侧栏同步按钮随时增量补齐；
- 兜底不变：无会话时同步走导出文件导入（设置页选文件或 `COLLECT_TELEGRAM_EXPORT`）。

后续未做：QR 登录（需登录期 updates）；后台实时订阅（已确认补齐足够，暂不做）；Saved 内编辑/删除消息的对账（补齐只拉水位之后的新消息，已删的旧条目不自动消失）。媒体缩略图已做：Telegram 图片/视频打开详情时自动下载缩略图回填 `Media.LocalPath` 并内联预览，原图按需未做。

验证情况：`nsgo check` 通过；`nsgo test` 48/48（新增消息映射、水位推导、分页/FloodWait 编排假服务器、全过滤页无进展、服务消息全页跨页不中断、加密会话往返/错密钥/明文不落盘、api 凭据保存落 Secrets、无凭据登录校验、seed-0 部分失败后重同步、seed 失败释放操作位后可再同步、游标写回失败保持旧游标与已登录态、坏会话密钥显示登录表单、settings 合并写）；macOS 截图目检设置页两端；Android APK 构建成功（8.3 MB）。**真机登录已验**（2026-12-16）：真实账号手机号登录成功，入库 3226 条，`telegram.session` 0600 加密无明文，重启免登录自动补齐且游标不变、无新增；缩略图内联预览与媒体按需在真机未逐一核对（测试缝覆盖）。范围仍为仅 Saved Messages 对话，频道内未转存收藏不可见（调研原文在 `.pi/research/2026-12-16-...` 第 2 节）。

### P0-2 设置页与凭据安全（Raindrop token 收口）✅ 已完成（2026-12-16）

已实现（`settings.go` + `app.go`/`sidebar.go`/`listpane.go` 接线）：

- 设置 Dialog（`ui.Dialog`，桌面模态 / 移动端形态）：Raindrop Test token 掩码输入，保存进 `cx.Secrets()`（account `raindrop_token`，goroutine 读写 + `cx.Post` 回主线程，状态均离线程重算后回写）；状态行只报「已存入/环境变量生效中/无安全存储/读取失败/未保存」，永不回显 token 内容；钥匙串里有 token 时可清除（即使环境变量覆盖生效）；保存/清除/导入等操作结果同时回写 Dialog 内反馈行，移动端失败不只依赖桌面 sidebar 状态；关闭 Dialog 时清除未保存的 token 草稿并复位键盘编辑状态；
- token 解析：环境变量 `RAINDROP_TOKEN` 优先（开发覆盖），否则读钥匙串；平台无安全存储（`ErrSecretsUnavailable`）时回落到环境变量，设置页与同步状态文案均明示；
- Telegram 导出路径收进设置页：`cx.PickFiles` 选 `.json` 后立即导入，导入成功才把非临时文件（桌面）路径记入 DataDir `settings.json`（0600，tmp 写完 Sync 后 rename 并 sync 父目录），之后「导入 Telegram 导出」复用；移动端临时副本在回调内同步读入内存再导入、只导不记路径；`COLLECT_TELEGRAM_EXPORT` 仍可覆盖；
- 入口：桌面 sidebar「设置」按钮、移动端标题栏齿轮。

验证：`nsgo check` 通过；`nsgo test` 24/24 全绿（新增 11 例：纯解析函数、settings 文件往返含 0600 与损坏文件、填 token 落 Secrets 且新实例重播种后显示已保存、种子 token 显示与清除、环境变量生效态、关闭清除草稿、环境变量路径同步 Telegram、无 token 同步提示、桌面/移动设置截图）；macOS 真窗口截图已目检（`desktop-settings`、`mobile-settings`）；Android APK 构建成功（5.3 MB）。真机钥匙串读写未验（本机无 Android 设备在连；逻辑层以 `nsgotest` MemorySecrets 覆盖）。

### P1-1 RSS 订阅管理界面 ✅ 已完成（含定时轮询）

已实现（`settings.go` + `app.go` 同步重构 + `internal/sources/rss.go` 的 `BuildOPML`）：

- 订阅持久化：`feedSettings{url,title,etag,last_modified}` 进 `settings.json` 的 `feeds`，`feeds_seeded` 标记首次播种（默认 HN + NSGo Releases 从 `defaultFeeds` 转换，启动时同步小写合并写、失败并入既有加载失败反馈且内存仍按默认订阅继续）；`feedsSig` 信号镜像 `cfg.Feeds`；所有写走既有 `updateSettings` 合并（按 URL 更新校验器/增删、保留其它字段）；
- 设置页「RSS 订阅」区（Telegram 兜底之后，Dialog 内容包 `ui.ScrollView` 以免长表单溢出遮住 Footer）：条目行（标题或 URL + URL、删除按钮）、添加（URL 需 http/https + host、标题可选、按 URL 去重）、OPML 导入（`PickFiles` 取 `.opml`/`.xml`，Temporary 回调内同步读、非临时 goroutine 读文件，`ParseOPML` 含分组嵌套，按 URL 去重并报新增/跳过数）、OPML 导出（`SaveFile` 存 `collect-subscriptions.opml`，`BuildOPML` 扁平 outline + `encoding/xml` 转义）；关闭设置页清添加草稿；
- 同步：引擎线程快照 `feedsSig`（空订阅/同步中各给明确反馈，`rssBusy` 防重入）、goroutine 用 30s `http.Client` 逐 feed 45s 超时上下文拉取、成功才把校验器写回 `settings.json`（失败保留旧校验器）、反馈含抓到/新增数与失败订阅数、校验器落盘失败追加警告；内存 `feedState` 已删；
- 自动轮询：打开 App 时 `syncRSS` 一次（`autoRSSOnLaunch`，测试恒关）；手动同步按钮保留。**定时轮询**：设置里填分钟间隔（0=关闭，默认关闭），后台每分钟检查到期后以 auto 模式同步；Android 后台仍受电池策略限制，见「已知边界」。

验证：`nsgo check` 通过；`nsgo test` 62/62（原新增 5 例：`BuildOPML` 往返含 `&`/引号转义、订阅添加→落盘→删除、httptest ETag「一同步落盘、二同步带 `If-None-Match` 且 304 新增 0」——nsgotest 无同 DataDir 重启选项故未做真重启、OPML 假选择器导入含嵌套分组、假保存器导出往返；既有 settings 往返/合并用例扩到 Feeds 字段。审查修复后另增 8 例并扩展 ETag/OPML 用例：已播种空列表不复活、未播种仅合并缺失默认订阅、无效/重复添加反馈、聚焦输入框时 s/j/k 不触发快捷键、Last-Modified 持久化与条件请求、失败时保留旧校验器、自动启动静默完成不打扰状态但部分失败仍提醒、部分失败仍导入好订阅、拉取中删除订阅不复活、Temporary OPML 导入重复/无效计数与标题修剪；全量连跑两次无 flake）；`nsgo test -target macos -run TestScreenshot` 4/4 产出并已目检（桌面/移动设置页 RSS 区块在滚动区内、footer 可见）；Android APK 构建成功（8.3 MB）。

### P1-2 RSS 全文抽取 ✅ 已完成（后台补齐版）

已实现（`internal/sources/rss/article.go` + `internal/app/rssenrich.go`）：抽取库用 `codeberg.org/readeck/go-readability/v2`（原 `go-shiori/go-readability` 已归档废弃）；`rss.ArticleExtractor` 走 SSRF 防护抓链接页；RSS/Atom/JSON Feed 中仅提供摘要/元信息的条目（未带 `content:encoded` / Atom `<content>` / JSON `content_html|content_text`）在启动、同步、选中时后台并发 4 路补齐，每批 30 条并自动续批，15s/条超时；抽取正文长于现有摘要才替换并落 `full_text`，成功但更短时落 `full_text_checked` 防止重复抓取；`content:encoded` 等 feed 原生全文直接保留并随轮询刷新，摘要刷新不覆盖已抽正文；相对链接按 feed 地址解析；HN 摘要里的 `Article URL:` 作为抽取目标回退。

已补齐 Papr 风格富文本链路（`internal/sources/rss/sanitize.go` + `internal/ui/detail/webdoc.go`）：feed 的 `content_html` 与全文抽取的 `extracted_html` 分开存清洗后的安全 HTML（lazy 图片提升、相对 URL 重写、链接 rel、图片 no-referrer、安全 video/MathML），`Body` 保留纯文本用于搜索/列表/AI；详情页 `HasWebView` 时用 `core.WebView` 渲染清洗 HTML（自定义 CSS、外链拦截交给系统浏览器），无 WebView 或旧数据时回退纯文本。

验证：`internal/sources/rss` 覆盖段落提取、HTML 清洗、SSRF 拦截、非 HTML/失败拒绝、相对链接与 JSON summary；`internal/app` 覆盖存量条目启动补齐、新条目同步补齐、轮询保留全文、超过 30 条续批、失败跨会话重试与 WebView 富文本渲染；全量 142+ 测试通过。

### P1-3 X（Twitter）收藏适配器

状态：v1 明确不做，路线已调研清楚（报告第 1 节），随时可加：官方 API `GET /2/users/{id}/bookmarks` + 收藏夹端点，OAuth 2.0 `bookmark.read`，Owned Reads 定价 $0.001/条（3000 条首同步约 $3，24h 去重）；免费备胎 twikit 逆向内部 API 但脆弱。侧栏加一行即可（`Source` 加枚举值、筛选 Tabs 加选项）。

验收：OAuth 授权一次 → 书签与收藏夹同步入库、按文件夹进 `container`；增量同步成本可预期（控制台小额实测确认 expansions 计费口径）。

### P2-1 多设备同步

现状：每台设备各自从来源拉取，本地状态（星标/已读/归档）不同步、无后端是已确认的产品决策（用户 2026-12-16 同意不用 RSS 后端精神延伸至全局本地优先）。

要做：先决策再编码，候选：(a) 同步文件夹（Syncthing 同步 DataDir 文件，冲突合并走现有 Upsert 语义）；(b) 自建极简同步服务（只传 Item JSON，用户自托管）。决策前不要动工。

验收：两台设备互改星标/归档后最终一致，无条目丢失或复活已删归档。

### P2-2 打磨项（原型已有口径、代码待补）

- （已完成）同步按钮 Busy 态（`ui.Button.Busy` + BusyLabel，三源全路径清除、忙碌防重按）与详情页「复制链接」真写系统剪贴板（`cx.SetClipboard`）、⌘K 聚焦搜索（`Ref.Focus()`）；
- 列表首入场 stagger 波浪（DESIGN.md 动效清单标「待实现核对」）；
- （已完成）媒体内联预览：Raindrop cover 与带 URL 的媒体直接内联图/视频（`ui.Image`/`core.Video`），Telegram 图片/视频缩略图在选中条目时自动下载回填 `Media.LocalPath` 并内联预览；原图按需下载未做；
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
mise exec -- nsgo test -target macos -run TestScreenshot ./internal/app   # 目检 internal/app/.nsgo/test/screenshots/macos/
mise exec -- nsgo build -target android_arm64                # 产物在 dist/releases/
mise exec -- nsgo test -target android -run TestScreenshotMobile ./internal/app  # 模拟器真机核对（有设备时）
```
