package app

import (
	"time"

	"collect/internal/model"
)

// demoItems seeds a fresh install so every screen is visible before any
// source is connected. Once the store file exists it is never re-seeded.
func demoItems() []model.Item {
	at := func(day, hour, min int) time.Time {
		return time.Date(2026, 12, day, hour, min, 0, 0, time.Local)
	}
	return []model.Item{
		{
			Source: model.SourceTelegram, ExternalID: "4821", Kind: model.KindLink, Unread: true,
			Title: "本周值得一读：把 RSS 当作整个互联网的通知层",
			Body:  "RSS 死了很多年，但它其实是最适合个人做信息聚合的协议：无算法、无推荐、全文可控。这篇把「为什么自托管阅读器在 2026 年反而更香」讲得很透。\n\n要点：协议层不变，变的是客户端——统一的时间线、原文抽取、离线全文。\n\n自己的备注：下次整理博客订阅源时参考。",
			URL:   "https://example.com/rss-is-back", Author: "数据工坊（转存）",
			Container: "Telegram Saved Messages", Tags: []string{"RSS", "阅读器"},
			SavedAt: at(16, 9, 12), SyncedAt: at(16, 9, 30),
		},
		{
			Source: model.SourceRaindrop, ExternalID: "77881234", Kind: model.KindArticle, Unread: true, Starred: true,
			Title: "Designing Interfaces That Feel Native — Native Shell / NSGo 的设计原则摘录",
			Body:  "Clarity before personality；Tokens before values；State must be visible。摘录里最有用的一条：选组件前先写清「这块屏的主任务是什么」，不要从组件目录开始搭页面。\n\n另一条是平台优先：桌面端保留键盘与可调栏宽，手机端用系统导航与触控尺寸，不要把桌面缩进手机里。",
			URL:   "https://nsh.dev/docs/design-guides", Author: "NSH",
			Container: "设计参考", Tags: []string{"design", "nsgo", "ui"},
			Media:   []model.Media{{URL: "https://nsh.dev/cover.png"}},
			SavedAt: at(15, 21, 40), SyncedAt: at(16, 9, 30),
		},
		{
			Source: model.SourceRSS, ExternalID: "gh-trending-20261216", Kind: model.KindArticle, Unread: true,
			Title:    "GitHub Trending: 本周热门的 Go 与 Rust 桌面项目",
			Body:     "今日 Trending 里最值得点开的是跨平台原生 UI 框架类项目：单二进制、原生视图、flexbox 布局，桌面与手机同一套业务逻辑。\n\n其余条目多为 AI 工具链与终端应用，适合周末扫读。",
			FullText: true,
			URL:      "https://github.com/trending", Author: "GitHub Trending",
			Container: "GitHub Trending", Tags: []string{"github", "trending"},
			SavedAt: at(16, 7, 30), SyncedAt: at(16, 7, 30),
		},
		{
			Source: model.SourceTelegram, ExternalID: "4790", Kind: model.KindFile, Starred: true,
			Title:     "《The Go Programming Language》PDF（收藏的电子书）",
			Body:      "转发自 @ebook_daily：英文版 PDF，118MB，含书签目录。客户端策略：只同步元信息与下载状态，不默认拉满 118MB 到手机；点开后按需下载到本地并回填路径。\n\n周末想把第 5 章并发模式那节重读一遍。",
			Author:    "@ebook_daily（转存）",
			Container: "Telegram Saved Messages", Tags: []string{"书籍", "go"},
			Media:   []model.Media{{MIME: "application/pdf"}},
			SavedAt: at(14, 22, 3), SyncedAt: at(16, 9, 30),
		},
		{
			Source: model.SourceRaindrop, ExternalID: "77879001", Kind: model.KindVideo,
			Title: "How I organize my read-later system — 15 分钟演讲视频",
			Body:  "演讲分三部分：收集、整理、回顾。最实用的部分是去重规则——同一篇文章在三个来源出现时，保留正文最全的那份并合并标签。\n\n这正是统一收藏箱要做的默认行为。",
			URL:   "https://youtube.com/watch?v=example", Author: "Tech Talks",
			Container: "视频", Tags: []string{"workflow", "video"},
			SavedAt: at(13, 8, 20), SyncedAt: at(16, 9, 30),
		},
		{
			Source: model.SourceRSS, ExternalID: "hn-46221180", Kind: model.KindArticle,
			Title:    "Hacker News 今日热帖：SQLite 成为个人知识库引擎",
			Body:     "热帖共 214 条评论。共识点：个人量级（万条以内）下 SQLite + FTS5 足够，省掉一个数据库服务进程。\n\n少数反对意见集中在多端同步——那是同步层的问题，不该反过来决定本地存储。",
			FullText: true,
			URL:      "https://news.ycombinator.com/item?id=example", Author: "Hacker News",
			Container: "Hacker News", Tags: []string{"sqlite", "存储"},
			SavedAt: at(15, 7, 31), SyncedAt: at(16, 7, 31),
		},
		{
			Source: model.SourceTelegram, ExternalID: "4755", Kind: model.KindImage, Unread: true,
			Title:     "在京都拍的清晨照片（自己发的图片消息）",
			Body:      "自己存到 Telegram 的图片原图。客户端同步策略：缩略图先行（约 100KB），点开看大图时再拉原图，避免手机流量浪费。",
			Author:    "我自己",
			Container: "Telegram Saved Messages", Tags: []string{"照片", "旅行"},
			Media:   []model.Media{{MIME: "image/jpeg", Width: 4032, Height: 3024}},
			SavedAt: at(12, 6, 48), SyncedAt: at(16, 9, 30),
		},
		{
			Source: model.SourceRaindrop, ExternalID: "77870155", Kind: model.KindLink, Starred: true,
			Title: "Linkwarden vs Raindrop：自托管书签管理器的取舍清单",
			Body:  "对比表覆盖六个项目：Linkwarden、Wallabag、Shiori、Linkding、Omnivore、Readeck。结论是没有银弹——存链接、存全文、存快照是三件不同的事。\n\n对个人统一收藏箱的启示：存储层选最简单的，连接器自己写；不要为了某个 SaaS 的专有功能绑死数据源。",
			URL:   "https://example.com/bookmark-managers", Author: "Tools Compared",
			Container: "工具选型", Tags: []string{"书签", "选型"},
			SavedAt: at(10, 19, 15), SyncedAt: at(16, 9, 30),
		},
	}
}
