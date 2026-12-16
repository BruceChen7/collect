package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestMain gives the platform the main thread under nsgo test -target.
func TestMain(m *testing.M) { nsgotest.Main(m) }

func waitText(t *testing.T, app *nsgotest.App, text string) {
	t.Helper()
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:" + text) })
}

func TestDesktopFilterAndStar(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")

	// Source filter: only Raindrop rows remain.
	app.Press("id:sourceTabs >> text:Raindrop")
	waitText(t, app, "Designing Interfaces That Feel Native")
	app.WaitUntil(3*time.Second, func() bool {
		return !app.Exists("text:在京都拍的清晨照片")
	})

	// Star the selected item from the detail toolbar.
	app.Press("id:starToggle")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:已星标") })
}

func TestDesktopSearch(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:chipTabs >> text:全部")
	app.Type("id:search", "SQLite")
	waitText(t, app, "SQLite 成为个人知识库引擎")
	app.WaitUntil(3*time.Second, func() bool {
		return !app.Exists("text:在京都拍的清晨照片")
	})
}

func TestScreenshotDesktop(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Screenshot("desktop-home")
}

func TestScreenshotMobile(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.Screenshot("mobile-home")
}

func TestMobileListToDetailAndBack(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")

	app.Press("text:GitHub Trending: 本周热门的 Go 与 Rust 桌面项目")
	waitText(t, app, "收藏时间（来源侧）")

	app.Press("role:button 返回")
	waitText(t, app, "收件箱")
}
