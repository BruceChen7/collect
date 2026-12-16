package app

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/updater"

	settingsui "collect/internal/ui/settings"
)

func TestUpdateViewState(t *testing.T) {
	info := core.AppInfo{ID: "dev.nsgo.collect", Name: "collect", Version: "0.1.0", Build: "100"}
	checked := time.Date(2026, 12, 16, 10, 30, 0, 0, time.UTC)

	cases := []struct {
		name  string
		state updater.State
		auto  bool
		check func(t *testing.T, v settingsui.UpdateView)
	}{
		{
			name:  "self fresh",
			state: updater.State{Capability: updater.Capability{Managed: updater.ManagedSelf}},
			auto:  true,
			check: func(t *testing.T, v settingsui.UpdateView) {
				if v.StatusTitle != "尚未检查更新" || v.LastCheck != "尚未检查" || v.RailStatus != "自动检查已开启" {
					t.Fatalf("fresh = %+v", v)
				}
				if !v.CanCheck || !v.CanAuto || !v.Auto {
					t.Fatalf("fresh controls = %+v", v)
				}
			},
		},
		{
			name:  "self up to date",
			state: updater.State{Capability: updater.Capability{Managed: updater.ManagedSelf}, LastCheck: checked},
			auto:  false,
			check: func(t *testing.T, v settingsui.UpdateView) {
				if v.StatusTitle != "已是最新版本" || v.RailStatus != "自动检查已关闭" {
					t.Fatalf("up to date = %+v", v)
				}
				if v.LastCheck != "2026-12-16 10:30" || !strings.Contains(v.StatusDetail, "2026-12-16 10:30") {
					t.Fatalf("last check detail = %+v", v)
				}
			},
		},
		{
			name: "self available",
			state: updater.State{
				Capability: updater.Capability{Managed: updater.ManagedSelf},
				Available:  "0.2.0", Notes: "  修复同步与设置页问题\n",
			},
			auto: true,
			check: func(t *testing.T, v settingsui.UpdateView) {
				if v.StatusTitle != "发现新版本 v0.2.0" || v.RailStatus != "有新版 v0.2.0" || v.Notes != "修复同步与设置页问题" {
					t.Fatalf("available = %+v", v)
				}
				if !v.CanCheck || !v.CanAuto {
					t.Fatalf("available controls = %+v", v)
				}
			},
		},
		{
			name:  "available already prefixed",
			state: updater.State{Capability: updater.Capability{Managed: updater.ManagedSelf}, Available: "v0.2.0"},
			check: func(t *testing.T, v settingsui.UpdateView) {
				if v.StatusTitle != "发现新版本 v0.2.0" {
					t.Fatalf("prefixed = %q", v.StatusTitle)
				}
			},
		},
		{
			name: "downloading with progress",
			state: updater.State{
				Capability: updater.Capability{Managed: updater.ManagedSelf},
				Phase:      updater.PhaseDownloading, Loaded: 50, Total: 200,
			},
			check: func(t *testing.T, v settingsui.UpdateView) {
				if !v.Downloading || v.CanCheck || !v.CanAuto {
					t.Fatalf("downloading controls = %+v", v)
				}
				if v.Progress != 0.25 || v.ProgressText != "正在下载更新 25%" || v.StatusTitle != "正在下载更新" {
					t.Fatalf("progress = %+v", v)
				}
			},
		},
		{
			name: "downloading unknown total",
			state: updater.State{
				Capability: updater.Capability{Managed: updater.ManagedSelf},
				Phase:      updater.PhaseDownloading,
			},
			check: func(t *testing.T, v settingsui.UpdateView) {
				if v.Progress != 0 || v.ProgressText != "正在下载更新…" {
					t.Fatalf("unknown total = %+v", v)
				}
			},
		},
		{
			name: "downloading progress clamps",
			state: updater.State{
				Capability: updater.Capability{Managed: updater.ManagedSelf},
				Phase:      updater.PhaseDownloading, Loaded: 300, Total: 200,
			},
			check: func(t *testing.T, v settingsui.UpdateView) {
				if v.Progress != 1 || v.ProgressText != "正在下载更新 100%" {
					t.Fatalf("clamped = %+v", v)
				}
			},
		},
		{
			name: "installing",
			state: updater.State{
				Capability: updater.Capability{Managed: updater.ManagedSelf},
				Phase:      updater.PhaseInstalling, Loaded: 200, Total: 200,
			},
			check: func(t *testing.T, v settingsui.UpdateView) {
				if !v.Installing || v.Downloading || v.CanCheck || v.ProgressText == "" || v.StatusTitle != "等待安装更新" {
					t.Fatalf("installing = %+v", v)
				}
			},
		},
		{
			name:  "store page",
			state: updater.State{Capability: updater.Capability{Managed: updater.ManagedPage}},
			check: func(t *testing.T, v settingsui.UpdateView) {
				if v.StatusTitle != "由应用商店更新" || !v.CanCheck || v.CanAuto || v.Auto {
					t.Fatalf("page = %+v", v)
				}
			},
		},
		{
			name:  "store managed",
			state: updater.State{Capability: updater.Capability{Managed: updater.ManagedStore, Store: "Google Play"}},
			check: func(t *testing.T, v settingsui.UpdateView) {
				if v.StatusTitle != "由分发渠道更新" || !strings.Contains(v.StatusDetail, "Google Play") {
					t.Fatalf("store = %+v", v)
				}
				if v.CanCheck || v.CanAuto || v.Auto {
					t.Fatalf("store controls = %+v", v)
				}
			},
		},
		{
			name:  "development",
			state: updater.State{Capability: updater.Capability{Managed: updater.ManagedDevelopment}},
			check: func(t *testing.T, v settingsui.UpdateView) {
				if v.StatusTitle != "开发版本" || v.RailStatus != "开发版本不升级" || v.CanCheck || v.CanAuto {
					t.Fatalf("development = %+v", v)
				}
			},
		},
		{
			name:  "channel disabled",
			state: updater.State{Capability: updater.Capability{Managed: updater.ManagedChannel}},
			check: func(t *testing.T, v settingsui.UpdateView) {
				if v.StatusTitle != "当前渠道不检查更新" || v.CanCheck || v.CanAuto {
					t.Fatalf("channel = %+v", v)
				}
			},
		},
		{
			name:  "unavailable",
			state: updater.State{Capability: updater.Capability{Managed: updater.ManagedUnavailable}},
			check: func(t *testing.T, v settingsui.UpdateView) {
				if v.StatusTitle != "更新不可用" || v.CanCheck || v.CanAuto {
					t.Fatalf("unavailable = %+v", v)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := updateViewState(info, tc.state, tc.auto)
			if got.Version != "0.1.0" || got.Build != "100" {
				t.Fatalf("version = %+v", got)
			}
			tc.check(t, got)
		})
	}
}

func TestSettingsUpdatePaneCheckAndAuto(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf, AutomaticChecks: true}),
	)
	waitText(t, app, "统一收藏箱")
	openSettingsPane(t, app, "update")
	waitText(t, app, "当前版本")
	waitText(t, app, "尚未检查更新")
	waitText(t, app, "自动检查已开启")
	if !app.Enabled("id:checkUpdates") || !app.Enabled("id:autoUpdateSwitch") {
		t.Fatal("check and auto controls should be enabled on a direct build")
	}
	app.Press("id:checkUpdates")
	app.WaitUntil(3*time.Second, func() bool { return len(app.UpdateChecks) == 1 })
	if app.UpdateChecks[0] {
		t.Fatal("manual check should request a foreground update check")
	}
	app.Press("id:autoUpdateSwitch")
	waitText(t, app, "自动检查已关闭")
}

func TestSettingsUpdatePaneAvailableState(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.UpdaterState(core.UpdaterState{
			Managed: core.UpdaterSelf, AutomaticChecks: true,
			Available: "0.2.0", Notes: "修复同步与设置页问题",
			LastCheck: time.Date(2026, 12, 16, 10, 30, 0, 0, time.UTC),
		}),
	)
	waitText(t, app, "统一收藏箱")
	openSettingsPane(t, app, "update")
	waitText(t, app, "发现新版本 v0.2.0")
	waitText(t, app, "版本说明")
	waitText(t, app, "修复同步与设置页问题")
	waitText(t, app, "有新版 v0.2.0")
	waitText(t, app, "2026-12-16 10:30")
}

func TestSettingsUpdatePaneUnavailableCapability(t *testing.T) {
	for _, tc := range []struct {
		name, title string
		state       core.UpdaterState
	}{
		{"development", "开发版本", core.UpdaterState{Managed: core.UpdaterDevelopment}},
		{"store", "由分发渠道更新", core.UpdaterState{Managed: core.UpdaterStore, Store: "Google Play"}},
		{"channel", "当前渠道不检查更新", core.UpdaterState{Managed: core.UpdaterChannel}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := nsgotest.Start(t, Root,
				nsgotest.Size(1240, 800),
				nsgotest.Idiom(core.IdiomDesktop),
				nsgotest.UpdaterState(tc.state),
			)
			waitText(t, app, "统一收藏箱")
			openSettingsPane(t, app, "update")
			waitText(t, app, tc.title)
			if app.Enabled("id:checkUpdates") {
				t.Fatal("check button should be disabled without a usable updater")
			}
			if app.Enabled("id:autoUpdateSwitch") {
				t.Fatal("auto-check switch should be disabled without a usable updater")
			}
			if len(app.UpdateChecks) != 0 {
				t.Fatalf("update checks started without capability: %v", app.UpdateChecks)
			}
		})
	}
}
