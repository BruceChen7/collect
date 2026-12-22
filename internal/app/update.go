package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/updater"

	settingsui "collect/internal/ui/settings"
)

func displayUpdateVersion(version string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		return ""
	}
	if strings.HasPrefix(version, "v") || strings.HasPrefix(version, "V") {
		return version
	}
	return "v" + version
}

func formatUpdateCheck(t time.Time) string {
	if t.IsZero() {
		return "尚未检查"
	}
	return t.Format("2006-01-02 15:04")
}

func updateAutoRail(auto bool) string {
	if auto {
		return "自动检查已开启"
	}
	return "自动检查已关闭"
}

func updateViewState(info core.AppInfo, st updater.State, auto, checking bool) settingsui.UpdateView {
	v := settingsui.UpdateView{
		Version:   info.Version,
		Build:     info.Build,
		LastCheck: formatUpdateCheck(st.LastCheck),
		Checking:  checking,
	}
	capability := st.Capability
	switch capability.Managed {
	case updater.ManagedSelf:
		v.CanAuto = true
		v.Auto = auto
		switch st.Phase {
		case updater.PhaseDownloading:
			v.Downloading = true
			v.StatusTitle = "正在下载更新"
			v.StatusDetail = "下载并校验完成后会交给系统安装；期间可继续使用 Collect。"
			v.RailStatus = "正在下载更新"
			if st.Total > 0 {
				p := float64(st.Loaded) / float64(st.Total)
				p = math.Max(0, math.Min(1, p))
				v.Progress = p
				v.ProgressText = fmt.Sprintf("正在下载更新 %d%%", int(math.Round(p*100)))
			} else {
				v.ProgressText = "正在下载更新…"
			}
		case updater.PhaseInstalling:
			v.Installing = true
			v.StatusTitle = "等待安装更新"
			v.StatusDetail = "更新包已通过校验，请按系统提示完成安装。"
			v.RailStatus = "等待安装更新"
			v.ProgressText = "更新包已就绪，请在系统提示中完成安装"
		default:
			v.CanCheck = true
			if checking {
				v.StatusTitle = "正在检查更新"
				v.StatusDetail = "正在获取最新版本清单，请稍候。"
				v.RailStatus = "正在检查更新"
			} else {
				switch {
				case st.Available.Version != "":
					available := displayUpdateVersion(st.Available.Version)
					v.Available = available
					v.StatusTitle = "发现新版本 " + available
					v.StatusDetail = "升级只替换应用本体，不会改动本机收藏与设置。"
					v.RailStatus = "有新版 " + available
					v.Notes = strings.TrimSpace(st.Available.Notes.Markdown)
				case st.LastCheck.IsZero():
					v.StatusTitle = "尚未检查更新"
					v.RailStatus = updateAutoRail(auto)
				default:
					v.StatusTitle = "已是最新版本"
					v.RailStatus = updateAutoRail(auto)
				}
			}
		}
	case updater.ManagedPage:
		v.CanCheck = true
		v.StatusTitle = "由应用商店更新"
		v.StatusDetail = "此构建通过应用商店分发，点击「检查更新」可前往对应商店页面。"
		v.RailStatus = "由应用商店更新"
	case updater.ManagedStore:
		detail := "此安装由分发渠道管理，请在该渠道更新。"
		if store := strings.TrimSpace(capability.Store); store != "" {
			detail = "此安装由 " + store + " 管理，请在该渠道更新。"
		}
		v.StatusTitle = "由分发渠道更新"
		v.StatusDetail = detail
		v.RailStatus = "由分发渠道更新"
	case updater.ManagedDevelopment:
		v.StatusTitle = "开发版本"
		v.StatusDetail = "开发版本不会在线升级；发布版才会检查更新。"
		v.RailStatus = "开发版本不升级"
	case updater.ManagedChannel:
		v.StatusTitle = "当前渠道不检查更新"
		v.StatusDetail = "此构建由分发渠道管理，不连接在线更新源。"
		v.RailStatus = "渠道不检查更新"
	default:
		v.StatusTitle = "更新不可用"
		v.StatusDetail = "当前平台或构建没有可用的更新器。"
		v.RailStatus = "更新不可用"
	}
	return v
}

func (a *app) updateView() settingsui.UpdateView {
	return updateViewState(core.App(), updater.Status(a.cx), a.updateAuto.Get(), a.updateCheck.Get().checking())
}

func (a *app) syncUpdateAuto() {
	if a.updateReady.done() || a.updateAuto == nil {
		return
	}
	a.updateAuto.Set(updater.Status(a.cx).AutomaticChecks)
	a.updateReady.mark()
}

const (
	updateCheckMinFeedback = 700 * time.Millisecond
	updateCheckTimeout     = 32 * time.Second
)

func updateCheckAnswered(before, after updater.State) bool {
	return !before.LastCheck.Equal(after.LastCheck) ||
		before.Available.Version != after.Available.Version ||
		before.Available.Notes.Markdown != after.Available.Notes.Markdown ||
		before.Phase != after.Phase
}

func watchesUpdateAnswer(st updater.State, native bool, wall time.Time) bool {
	if st.Capability.Managed != updater.ManagedSelf || native {
		return false
	}
	return st.LastCheck.IsZero() || st.LastCheck.Unix() != wall.Unix()
}

func (a *app) checkUpdates() {
	state := a.updateCheck.Get()
	if !state.begin() {
		return
	}
	a.updateCheck.Set(state)
	a.cx.Run(func() {
		started := a.cx.Now()
		base := updater.Status(a.cx)
		native := core.UpdaterStatus(a.cx).NativePreferences
		watchAnswer := watchesUpdateAnswer(base, native, a.cx.WallTime())

		var (
			stopWatch func()
			stopMin   func() bool
			stopMax   func() bool
			run       updateRun
		)
		finish := func() {
			if !run.finish() {
				return
			}
			if stopWatch != nil {
				stopWatch()
			}
			if stopMin != nil {
				stopMin()
			}
			if stopMax != nil {
				stopMax()
			}
			state := a.updateCheck.Get()
			state.finish()
			a.updateCheck.Set(state)
		}
		finishAfterMin := func() {
			if run.finished {
				return
			}
			if remaining := updateCheckMinFeedback - a.cx.Now().Sub(started); remaining > 0 {
				if stopMin == nil {
					stopMin = a.cx.AfterFunc(remaining, finish)
				}
				return
			}
			finish()
		}

		if watchAnswer {
			stopWatch = a.cx.Effect(func() {
				cur := updater.Status(a.cx)
				if run.finished || run.answered || !updateCheckAnswered(base, cur) {
					return
				}
				if !run.answer() {
					return
				}
				a.cx.Post(finishAfterMin)
			})
			stopMax = a.cx.AfterFunc(updateCheckTimeout, finish)
		} else {
			stopMin = a.cx.AfterFunc(updateCheckMinFeedback, finish)
		}
		updater.Check(a.cx)
	})
}

func (a *app) setAutoUpdateChecks(on bool) {
	updater.SetAutomaticChecks(a.cx, on)
	a.updateAuto.Set(on)
}
