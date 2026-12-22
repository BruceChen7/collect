package settings

import (
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

const syncDesc = "多端只同步星标、已读、删除状态与 RSS 订阅列表；不同步正文、设置与来源凭据。"

func syncRailStatus(pg page) string {
	return pg.p.Sync.View().RailStatus
}

func syncBody(cx *core.Scope, pg page) core.Node {
	p := pg.p
	colors := ui.ColorsOf(cx)
	onFocus, onBlur := pg.focusHandlers()
	v := func() SyncView { return p.Sync.View() }

	statusText := pg.paraf(func() string { return v().StatusText }, 12, colors.Muted)
	statusText.MaxLines = 6

	main := col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
		pg.text("多端状态同步", 13.5, core.FontWeightSemibold, colors.Text),
		statusText,
	)

	statusButtons := []core.Node{
		pg.button(ui.Button{
			Text: "立即同步", Variant: ui.ButtonPrimary, TestID: "syncNow",
			Busy: func() bool { return v().Busy }, BusyLabel: "正在同步…",
			Disabled: func() bool { return !v().Configured || v().Busy },
			OnPress:  p.Sync.OnSyncNow,
		}),
		core.Show{When: func() bool { return v().HasKey || strings.TrimSpace(p.Sync.KeyDraft()) != "" }, Then: func(*core.Scope) core.Node {
			return pg.button(ui.Button{Text: "复制同步密钥", Variant: ui.ButtonSecondary, TestID: "syncCopyKey", OnPress: p.Sync.OnCopyKey})
		}},
		core.Show{When: func() bool { return v().HasKey }, Then: func(*core.Scope) core.Node {
			return pg.button(ui.Button{Text: "复制 Worker 哈希", Variant: ui.ButtonSecondary, TestID: "syncCopyHash", OnPress: p.Sync.OnCopyHash})
		}},
		core.Show{When: func() bool { return (v().Configured || v().HasKey || v().HasURL) && !v().Busy }, Then: func(*core.Scope) core.Node {
			return pg.dangerTextButton(cx, ui.Button{Text: "清除配置", TestID: "syncClear", OnPress: p.Sync.OnClear})
		}},
	}
	var statusActions core.Node
	if pg.compact {
		statusActions = col(core.Style{Gap: 8}, statusButtons...)
	} else {
		statusActions = row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, statusButtons...)
	}

	statusCard := pg.card(core.Symmetric(12, 14), 10,
		row(core.Style{AlignItems: core.AlignCenter, Gap: 12},
			statusDot(cx, func() bool { return v().Configured || v().Busy }),
			main,
		),
		statusActions,
	)

	urlInput := pg.input(ui.Input{
		TestID: "syncWorkerURL", Label: "Worker 地址",
		Placeholder: "https://collect-sync.<your>.workers.dev",
		Value:       p.Sync.URLDraft, OnChange: p.Sync.SetURLDraft,
		OnFocus: onFocus, OnBlur: onBlur,
	})
	keyInput := pg.input(ui.Input{
		TestID: "syncKey", Label: "同步密钥",
		Placeholder: "点「生成密钥」或粘贴另一台设备的密钥",
		Value:       p.Sync.KeyDraft, OnChange: p.Sync.SetKeyDraft,
		OnFocus: onFocus, OnBlur: onBlur,
	})

	saveButtons := []core.Node{
		pg.button(ui.Button{Text: "生成密钥", Variant: ui.ButtonGhost, TestID: "syncGenerateKey", OnPress: p.Sync.OnGenerateKey}),
		spacer(),
		pg.button(ui.Button{Text: "保存", Variant: ui.ButtonPrimary, TestID: "syncSave", OnPress: p.Sync.OnSave}),
	}
	configActions := row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, saveButtons...)

	hashText := pg.paraf(func() string {
		if !v().HasKey || v().Hash == "" {
			return ""
		}
		return "Worker 配置哈希（填进 Worker 环境变量 AUTH_TOKEN_SHA256）：" + v().Hash
	}, 11.5, colors.Muted)
	hashText.MaxLines = 3

	configCard := pg.groupCard(
		col(core.Style{Gap: 8},
			fieldLabel(cx, "Worker 地址"), urlInput,
			fieldLabel(cx, "同步密钥（两台设备填同一个）"), keyInput,
			core.Show{When: func() bool { return v().HasKey && v().Hash != "" }, Then: func(*core.Scope) core.Node {
				return hashText
			}},
		),
		configActions,
	)

	notes := col(core.Style{Gap: 6},
		helperLine(cx, "首次配置：按 cloudflare/sync-worker/README.md 部署 Worker 与 D1；把「Worker 配置哈希」填进 Worker 的 AUTH_TOKEN_SHA256；两台设备填同一个同步密钥并保存。", pg.compact),
		helperLine(cx, "同步时机：启动 App、回到前台、手动「立即同步」。删除墓碑优先，已读 OR 合并，星标按修改时间后写胜出（同时间 true 胜）。", pg.compact),
	)

	return col(core.Style{Gap: 18},
		col(core.Style{Gap: 8},
			sectionRow(sectionLabel(cx, "同步状态"), spacer(), statePill(cx,
				func() string { return v().PillLabel },
				func() TokenTone { return v().PillTone },
			)),
			statusCard,
		),
		col(core.Style{Gap: 8},
			sectionRow(sectionLabel(cx, "连接配置"), spacer()),
			configCard,
		),
		col(core.Style{Gap: 8},
			sectionRow(sectionLabel(cx, "说明"), spacer()),
			notes,
		),
	)
}
