# 统一收藏客户端可行性调研：X 收藏 + Telegram Saved + Raindrop + RSS

检索时点：2026-12-16。方法：直接抓取一手页面与仓库源码（X 官方文档、Raindrop 官方 developer-site 与 help 仓库、Telegram 官方文档、RSSHub 源码树、GitHub API 仓库状态）。本机 `web_search` 后端故障（codex 二进制 ENOENT），子代理 explore 档无联网工具，其凭记忆的结论已逐条复核纠正，纠正点见文末「与子代理初稿的出入」。文中「事实」均附来源 URL；「推断/建议」单独标注。

## 结论先行

1. **Raindrop 最容易**：官方 REST API + 个人 Test Token 即可全量拉取，分页 50/页、120 次/分钟，无需写爬虫。评级：**易**。
2. **X 可行但要花钱（很少）**：官方 API 有 bookmarks 与收藏夹端点，必须用 OAuth 2.0 用户身份；现行计费是 pay-per-use 积分制，本人账号读自己收藏走 Owned Reads 定价 **$0.001/条**（1000 条 $1，24 小时去重）。不付费的替代是 twikit 逆向内部 API，免费但脆弱且有账号风险。评级：**易~中（官方路线）**。
3. **Telegram 可行但风险最高**：Bot API 读不了自己的 Saved Messages（路线不通）；必须以本人账号走 MTProto 登录采集，免费但官方明示非官方客户端登录的账号会被自动置于观察下、滥用永封，session 文件等同账号凭据。评级：**中（技术可行、风险自担）**。
4. **RSS 不要自己写解析层**：自托管 Miniflux（或 FreshRSS）+ RSSHub 组合是现成答案。注意：RSSHub **没有** X bookmarks 路由、**没有** Raindrop 路由（已核源码树），这两源仍需各写适配器（Raindrop 用官方 API 或其原生合集 RSS，X 用官方 API/twikit）。
5. **不存在现成的四合一开源客户端**：Omnivore/Wallabag/Linkwarden 等是「存链接/存文章」的稍后读或书签管理器，没有原生同步 X 收藏、Telegram Saved、Raindrop 的能力（推断：其 README 定位均未承诺此类同步）。统一层要自己写一层薄适配器 + 统一存储，但阅读器后端可复用。

## 1. X / Twitter 收藏（bookmarks）

### 事实：官方 API

- 端点存在且完整：`GET /2/users/{id}/bookmarks`（id 为认证用户本人数字 ID，先经 `GET /2/users/me` 获取）；`max_results` 1–100，`pagination_token` 翻页；`post.fields` 可选 `created_at, entities, text, public_metrics` 等，`expansions` 可展开 `attachments.media_keys`（媒体）、`author_id`、`referenced_posts` 等，正文与媒体 URL 可一次拿全。[https://docs.x.com/x-api/bookmarks/get-bookmarks]
- 收藏夹（folders）也有官方端点：`GET /2/users/{id}/bookmarks/folders`（每页至多 20 个文件夹）、按文件夹取收藏的端点、建/删收藏端点。[https://docs.x.com/x-api/bookmarks/get-bookmark-folders]
- 认证：必须用 OAuth 2.0 用户上下文 token，作用域 `bookmark.read`（另有 OAuth1 UserToken 兼容，但官方文档注明新应用必须 OAuth 2.0，OAuth 1.0a 已停发新应用、2027-03-31 退役）。App-only Bearer Token 不能读他人/自己的收藏。[https://docs.x.com/x-api/bookmarks/get-bookmarks] [https://docs.x.com/x-api/getting-started/getting-access]

### 事实：现行定价（pay-per-use，旧 Basic/Pro 月费档已不存在于当前文档）

- 全部按资源计费、购积分抵扣。**Owned Reads**：开发者本人 app 读本人数据（posts、bookmarks、likes、lists 等清单中有 `GET /2/users/{id}/bookmarks`）按 **$0.001/资源**计，1000 条 $1；同一资源在同一 UTC 日内重复请求不重复计费（deduplication）。[https://docs.x.com/x-api/getting-started/pricing]
- 普通读价对比：Post $0.005/条、User $0.010/条（expansions 展开 author 是否按此另计费，文档未逐项说明，见未决问题）。
- 测算（本次计算命令输出）：1000 条收藏首次全量同步 $1.00，3000 条 $3.00，10000 条 $10.00；增量同步因去重基本是零头。单月上限 300 万 Post reads（个人量级无关）。

### 事实：开源替代

- **twikit**（[github.com/d60/twikit](https://github.com/d60/twikit)，4808 stars， pushed 2026-03-10）：用内部 GraphQL API 逆向、无需 API key，源码含 `get_bookmarks()`（支持按 folder 取）与 `bookmark_tweet/delete_bookmark`。失效模式：X 改内部 query id 即坏，社区 fork（如 unclecode/twikit「2026 patches」）常年追赶。登录需自有账号 cookie/账密，有账号风控风险（库 README 自述为 scraping）。
- **tweepy**（11188 stars，pushed 2026-07-02，MIT）：只是官方 API 的 Python 封装，不解决「无付费额度」问题，价值是少写 OAuth 样板。
- **snscrape**（5473 stars，**pushed 2023-11-15**，GPL-3.0）：已停更两年以上，X 游客接口收紧后基本失效（推断其不可靠），不推荐。
- RSSHub：源码树核实**无 twitter bookmarks 路由**；相邻的 `/twitter/likes/:id`、`/twitter/user/:id`、`/twitter/list/:id` 存在但需配置 `TWITTER_AUTH_TOKEN`（cookie）或第三方 API（`TWITTER_THIRD_PARTY_API`）。[https://github.com/DIYgod/RSSHub/blob/master/lib/routes/twitter/likes.ts]

### 未确认

- 「下载您的数据」归档是否含 bookmarks：help.x.com 页面本次抓取被 403，未核实，不下结论。
- Expansions 中 User 资源的计费口径、bookmarks 端点的具体速率限制数值（rate-limits 页未逐项提取）。

**评级：易~中。** 成本约 $1/千条收藏；主要工作量在 OAuth 2.0 用户授权流程（自己授权自己，属一次性配置）。

## 2. Telegram 收藏（Saved Messages）

### 事实：Bot API 路线不通

- Bot 只能收到：与它私聊的消息、它作为成员的频道/群组消息（官方 Bot FAQ）。Bot 没有用户账号身份，无法枚举普通用户的任何对话，更无法读其 Saved Messages 存量历史。[https://core.telegram.org/bots/faq] [https://core.telegram.org/bots/api]
- Bot 唯一能「收」到的 Saved 内容，是用户逐条转发给它的副本——那是人工转发管道，不是批量采集。

### 事实：MTProto 用户路线（可行）

- Saved Messages 本质是与自己（peer `me`）的对话，用用户身份登录后可遍历历史、搜文本、下载媒体：Telethon 文档列有 `iter_messages()` 等完整客户端方法面。[https://docs.telethon.dev/en/stable/modules/client.html]
- 凭证：到 `my.telegram.org` 用手机号申请 `api_id`/`api_hash`（官方说明：每个号码只能关联一个 api_id），再短信/+两步验证登录，session 文件即登录态、须当凭据保管。[https://core.telegram.org/api/obtaining_api_id]
- 官方风险原文要点：所有第三方 API 客户端库被严格监控防滥用；flooding/刷量等会被 **banned forever**；因滥用严重，**用非官方客户端登录的账号会被自动置于观察下**；误封可写信 recover@telegram.org（人工审）。[https://core.telegram.org/api/obtaining_api_id] —— 个人低频备份不在其列举的滥用行为内，但没有「自备份必安全」的保证（事实：文档无此承诺）。
- 文件上限（官方 FAQ）：普通用户单文件 2GB，Premium 4GB。[https://telegram.org/faq]

### 事实：可选开源工具/库（2026-12-16 GitHub API 快照）

| 工具 | 形态 | 状态 |
|---|---|---|
| [iyear/tdl](https://github.com/iyear/tdl)（8403 stars，pushed 2026-12-15，AGPL-3.0) | Go 工具，基于 TDLib 系，登录后下载聊天文件、导出消息为 JSON、支持转发路由 | 活跃；「导出消息 JSON」对自建客户端是现成入口 |
| [LonamiWebs/Telethon](https://github.com/LonamiWebs/Telethon)（12062 stars，MIT) | Python MTProto 库，本路线的标准选型 | **已 archived**（pushed 2026-02-21），库本身稳定但上游停维护，需评估 fork |
| [kurigram-org/kurigram](https://github.com/kurigram-org/kurigram)（870 stars，pushed 2026-12-11) | 活跃维护的 Pyrogram 分支（Gifts/Stories/Topics 等新特性） | 原版 Pyrogram 维护放缓后的社区替代 |
| [Dineshkarthik/telegram_media_downloader](https://github.com/Dineshkarthik/telegram_media_downloader)（2779 stars，pushed 2026-04-27) | v3 已从 Pyrogram 迁 Telethon 后端，配置多聊天、断点续传、明确为防封加了限速/延迟参数 | 适合「只下 Saved 媒体」的场景，其反封号设计反证限速必要 |

### 区分：只在频道里「收藏标记」、未转存的内容

- 事实：MTProto 能遍历的是对话历史（Saved Messages 对话、加入的频道对话）。未转存进 Saved 的频道内容（如频道内反应/书签类标记）不在 Saved 对话里，本次查到的官方文档未提供枚举此类标记的稳定接口 → 按**默认不可采集**处理（未确认项：不排除有未公开方法，但不依赖）。先把内容转发进 Saved Messages 再采，路径成立。

### 未确认

- Telegram Desktop 手动「导出聊天记录」对 Saved Messages 的当前菜单行为：本次常用官方页未抓到对应说明（博客 slug 跳转首页），不下结论；自动化路线请用上表工具。

**评级：中。** 零 API 费用；成本在 session 保管、请求限速（FloodWait 退避）、选一条不随上游停摆的库（实例：tdl 现成导出 JSON，或 Kurigram 自写薄脚本）。

## 3. Raindrop 链接

### 事实：官方 REST API 完整且对个人路径友好

- Base：`https://api.raindrop.io/rest/v1/raindrops/{collectionId}` 读取（`collectionId=0` 为全部除回收站；`-1` 未分类、嵌套合集 `nested=true`）；`GET /rest/v1/raindrop/{id}` 单条；`GET /rest/v1/collections`、`GET /rest/v1/tags/{collectionId?}`。本次以无 token 请求实测上述端点均返回 401 `Unauthorized`（端点存在性确证）。
- 分页：`page`（0 起）+ `perpage` **50 max**；排序默认 `-created`（新在前），支持 `created/title/domain/-sort`；可带 `search` 过滤。3000 条全量 = 60 页（计算命令输出）。[https://raw.githubusercontent.com/raindropio/developer-site/master/v1/raindrops/multiple.md]
- 字段（单条创建/更新文档）：`link`（必填）、`title`、`excerpt`、`note`、`type`、`cover`、`tags[]`、`collection`、`important`（收藏星标）、`highlights[]`、`media[]`、`created`、`lastUpdate`、`order`。时间戳 ISO 8601。[https://raw.githubusercontent.com/raindropio/developer-site/master/v1/raindrops/single.md]
- 认证两条路：① 仅访问自己账号时，在 App Management Console（`app.raindrop.io/settings/integrations`)复制 **Test token** 直接用，省去 OAuth 整套流程（官方文档 hint 原话精神）；② 给他人用才需 OAuth2 注册应用拿 Client ID/Secret。[https://raw.githubusercontent.com/raindropio/developer-site/master/v1/authentication/token.md]
- 速率：OAuth 每用户 **120 请求/分钟**，响应头 `X-RateLimit-*`，超限 429。[https://raw.githubusercontent.com/raindropio/developer-site/master/README.md]
- 导出端点：`GET /rest/v1/raindrops/{collectionId}/export.{csv|html|zip}`；网页端全账号备份为 HTML/CSV/TXT（手动，邮件通知后下载；「每日自动备份」是 Pro）。[https://raw.githubusercontent.com/raindropio/developer-site/master/v1/export.md] [https://raw.githubusercontent.com/raindropio/help/master/export.mdx]

### 事实/推断：定价门槛

- 事实：官方 Pro 功能清单（全文检索、网页存档、AI 助手、提醒、重复/死链检查、每日自动备份、文件容量 10GB/月 vs 免费 100MB 等）**不含 API**；Free vs Pro 限额表亦未提 API/RSS。[https://raw.githubusercontent.com/raindropio/help/master/premium-features.mdx] [https://raw.githubusercontent.com/raindropio/help/master/limitations.mdx]
- 推断：API 对免费账号开放（Test token 路线）。正式结论建议以「用免费账号 Test token 拉一页」实测为准，列为未决项。

### 事实：RSS 能力

- 每个合集自带 RSS feed：在合集内点 Share 复制链接（仅在具体合集内有此按钮，系统视图如 All bookmarks 无）。[https://raw.githubusercontent.com/raindropio/help/master/integrations/rss.mdx] 对自建客户端，API 数据（excerpt/tags/collection 分开）比 RSS（标题+链接为主，推断）更全，RSS 适合喂给外部阅读器。

### 开源 SDK 现状：不值得依赖

- PBorocz/raindrop-io-py（48 stars）已 **archived**（pushed 2025-12-07）；其余为个人脚本。官方 API 面极小（GET 三端点 + 分页），自己写数十行 REST 客户端比绑死停更 SDK 稳。

**评级：易。** 四源里唯一不需要登录态逆向、不需要付费、不需要 cookie 的一路。

## 4. RSS 订阅层（现成开源栈）

### 事实：RSSHub（采集层，补无 RSS 的源）

- 定位：把无 RSS 内容转 RSS 的开源网络，5,000+ 实例，可自托管（Docker 镜像 `diygod/rsshub`）。[https://github.com/DIYgod/RSSHub]
- 与本需求相关的现有路由（按当前 master 源码树 10037 条路径逐一核实，2026-12-16）：
  - **不存在** `twitter` 的 bookmarks 路由；`/twitter/user/:id`、`/twitter/likes/:id`、`/twitter/list/:id` 存在，但需 `TWITTER_AUTH_TOKEN`（网页 cookie）或第三方 API 配置才能跑。[lib/routes/twitter/likes.ts](https://raw.githubusercontent.com/DIYgod/RSSHub/master/lib/routes/twitter/likes.ts)
  - **不存在** raindrop 路由（要用 Raindrop 原生合集 RSS 或官方 API，别指望 RSSHub）。
  - `/telegram/channel/:username` 存在，默认抓 `t.me/s` 网页预览，可选配自己的 MTProto session（`TELEGRAM_SESSION`/`TELEGRAM_API_ID`）走 teleproto 读频道——**这是公开频道，不是你的 Saved Messages**。[lib/routes/telegram/channel.ts](https://raw.githubusercontent.com/DIYgod/RSSHub/master/lib/routes/telegram/channel.ts)
- 公共实例 rsshub.app 可试用，生产自托管（其 Twitter cookie 失效与限流问题自担）。

### 事实：阅读器后端二选一

| | Miniflux | FreshRSS |
|---|---|---|
| 许可证/栈 | Apache-2.0，Go 单二进制 + PostgreSQL | AGPL-3.0，PHP，SQLite/MySQL/PostgreSQL |
| 活跃度（2026-12-16 快照） | 10039 stars，pushed 2026-12-13 | 16794 stars，pushed 2026-12-15 |
| API | 完整 REST API + Fever/Google Reader 兼容（官方 README 明示）[https://github.com/miniflux/v2] | 有客户端 API（Google Reader/Fever 系）与 CLI（官方 README 明示）[https://github.com/FreshRSS/FreshRSS] |
| 拉取机制 | 内置调度器周期拉取（配置项控制间隔） | 无常驻进程，靠 cron 跑 actualize（可配） |
| 特色 | 极简、单二进制、全文抓取+重写规则 | WebSub 推送、多用户、XPath 网页抓取转 feed、扩展生态 |

（推断）个人单用户 + 要自写前端对接：选 Miniflux；要多用户/WebSub/XPath 抓任意网页：选 FreshRSS。

### 事实：现成「统一稍后读」项目逐个核实

- **Omnivore**（16461 stars，AGPL-3.0，pushed 2026-12-16 未 archived）：托管云已于 2024 年 11 月下线（README 明示），现为**完全自托管**、社区维护，客户端（Web/移动端/PWA，含原生 iOS/Android 源码）仍开源。定位 read-it-later：存文章、标注、RSS 订阅、邮件投稿——**无 X/Telegram/Raindrop 原生同步**。[omnivore-app/omnivore](https://github.com/omnivore-app/omnivore)
- **Wallabag**（13100 stars，MIT，pushed 2026-12-15）：自托管存网页全文稍后读，有 API；无四源原生同步。[https://github.com/wallabag/wallabag]
- **Linkwarden**（20705 stars，AGPL-3.0，pushed 2026-12-14）：自托管书签管理+存档，靠浏览器扩展/导入/API 存链接；无四源原生同步。[https://github.com/linkwarden/linkwarden]
- **Shiori**（11893 stars，MIT，pushed 2026-10-26）、**Linkding**（11526 stars，MIT，pushed 2026-12-14）：同为自托管书签管理器，定位存链接；同上。
- （推断）以上项目可做「存入层」经其 API 落库，但「从哪来」这一截——X 适配、TG 适配、Raindrop 适配——开源界没有现成四合一现成件，要自己写薄适配器。`telegram-to-obsidian` 一类同名脚本存在但子代理未能证实维护状态，不作为依赖推荐。

## 5. 可行性矩阵与推荐形态

| 源 | 官方路径 | 开源/免费路径 | 钱 | 风险/维护点 | 评级 |
|---|---|---|---|---|---|
| Raindrop | REST API + Test Token | —（API 本身即最优） | $0 | 分页 50/页、120/min，几乎无 | **易** |
| X bookmarks | API v2 + OAuth2 `bookmark.read`，Owned Reads $0.001/条 | twikit 内部 API 逆向 | 官方约 $1/千条首同步；twikit $0 | twikit 随 X 改版易碎；官方需买积分+授权流程 | **易~中** |
| Telegram Saved | 无（Bot API 不通） | MTProto：tdl 导出 JSON / Kurigram 脚本 | $0 | 账号观察期、FloodWait、session 即凭据；Telethon 上游已 archived | **中** |
| RSS 订阅 | — | Miniflux/FreshRSS + RSSHub 自托管 | $0（自托管机器） | RSSHub 的 Twitter cookie 类路由易失效；阅读器本身轮换 feed 不操心 | **易**（借现成栈） |

### 建议（推断与设计意见，非调研事实）

```
适配器层（各自独立、可单独停用/更换）        存储层            展示层
├─ raindrop-sync   REST+TestToken 增量拉 ──┐
├─ x-sync          官方API(OAuth2)/twikit ─┤→ 统一条目表      → 自写极简前端
├─ telegram-sync   tdl导出/Kurigram ───────┤  (source, ext_id,    （按源/标签/时间筛，
│                                          │   url, title, body,   全文搜、跳原文）
│                                          │   media[], tags, raw)
└─ RSS 不写适配器 ──→ Miniflux 或 FreshRSS ─┴→ （或同表，source=rss）
                      ↑ RSSHub 补 telegram 频道 / twitter 用户等无RSS源
                      ↑ Raindrop 合集 RSS 仅在想零代码时顺手喂入
```

要点：
1. 每源一张适配器映射到统一模型：来源、外部 ID、URL、标题、正文/摘要、作者、媒体数组、标签/合集/收藏夹、创建时间、原始 JSON 留底。跨源去重键用规范化 URL；同源去重用 external_id。
2. 媒体策略先定再写：只存 URL 还是下载缩略图？X 媒体链接、Telegram 文件（须下载、2GB 上限）决定存储与带宽；建议先「存 URL + 可选缩略图」，Telegram 文件按需缓存。
3. X 先官方后备胎：预算 $5 积分足够个人量级一轮全量+增量；若嫌授权麻烦再评估 twikit 并接受其脆弱性。
4. Telegram 先跑通最小闭环：`tdl` 登录导出 Saved 的 JSON 验证字段，再决定自写 Kurigram 增量脚本还是定时导出；全程限速、session 文件按密码文件对待。
5. RSS 层别自研：Miniflux 自托管当 RSS 后端；前端是否统一进自写客户端，取决于 Miniflux 注入条目能力（未决项）——退路是适配器顺带生成本地 Atom 订阅源喂 Miniflux（保命但损标签/媒体保真，只作备选）。

## 未决问题（开工前各验证一次，均为分钟级）

1. X：Owned Reads 下 expansions 的 author/media 是否另按 User/Post 价计费（Developer Console 小额实测一条确认）。
2. X：bookmarks 端点速率限制确切数值。
3. Raindrop：免费账号 Test token 是否可拉全量（Pro 清单未列 API 属推断）。
4. Miniflux REST 是否支持经 API 注入任意条目（决定四源是否同表同 UI，还是 RSS 独立后端）。
5. X「下载您的数据」是否含 bookmarks（help 页 403 未核实；有则可作冷备路径）。
6. Telegram Desktop 手动导出对 Saved Messages 的现状（`.tdl` 路线已成立，此项仅影响人工备选）。

## 与子代理初稿的出入（已逐条以一手源纠正）

- Omnivore：初稿称「仓库归档」，实测未 archived 且 2026-12-16 仍有推送，云服务 2024-11 下线属实。
- tdl 归属：初稿写 iamhjo/tdl（404），实为 iyear/tdl；Telegram-Media-Downloader 实为 Dineshkarthik/telegram_media_downloader 且后端已换 Telethon。
- twikit 归属 d60/twikit（非 derekdk）。
- RSSHub：初稿猜测有 twitter bookmarks 与 raindrop 路由，源码树核实**均不存在**；twitter 路由需 `TWITTER_AUTH_TOKEN`。
- X 定价：无现行 Basic/Pro 月费档，现行文档为 pay-per-use + Owned Reads $0.001/条。
- Raindrop RSS：官网原生存在（初稿未确认），RSSHub 侧不存在——两者不要混淆。
