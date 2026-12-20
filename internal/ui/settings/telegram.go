package settings

import (
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

const telegramDesc = "直连读取 Saved Messages；打开 App 时自动补齐，也可导入导出文件兜底。"

func telegramBody(cx *core.Scope, pg page) core.Node {
	p := pg.p

	statusCard := telegramStatusCard(cx, pg)
	accountSection := col(core.Style{Gap: 8},
		sectionRow(sectionLabel(cx, "Telegram 账号")),
		statusCard,
	)

	loginSection := core.Show{
		When: p.Telegram.ShowLoginForm,
		Then: func(cx *core.Scope) core.Node {
			return col(core.Style{Gap: 8},
				sectionRow(sectionLabel(cx, "登录步骤"), spacer(), ui.Badge{Text: "my.telegram.org"}),
				telegramLoginCard(cx, pg),
			)
		},
	}

	exportSection := col(core.Style{Gap: 8},
		sectionRow(sectionLabel(cx, "导出文件导入（兜底）")),
		telegramExportCard(cx, pg),
	)

	return col(core.Style{Gap: 18},
		accountSection,
		loginSection,
		exportSection,
	)
}

func telegramStatusCard(cx *core.Scope, pg page) core.Node {
	p := pg.p
	colors := ui.ColorsOf(cx)
	active := func() bool { return !p.Telegram.Idle() || p.Telegram.SessionSaved() }

	sub := pg.paraf(p.Telegram.StateText, 12, colors.Muted)
	sub.MaxLines = 4
	main := col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
		pg.textf(func() string { return telegramStateTitle(pg) }, 13.5, core.FontWeightSemibold, colors.Text),
		sub,
	)
	cancel := core.Show{When: func() bool { return !p.Telegram.Idle() }, Then: func(*core.Scope) core.Node {
		return pg.button(ui.Button{
			Text: "取消登录", Variant: ui.ButtonGhost, TestID: "cancelTelegramLogin", OnPress: p.Telegram.OnCancelLogin,
		})
	}}
	logout := core.Show{When: func() bool { return p.Telegram.SessionSaved() }, Then: func(*core.Scope) core.Node {
		return pg.dangerTextButton(cx, ui.Button{
			Text: "退出登录", TestID: "telegramLogout", OnPress: p.Telegram.OnLogout,
		})
	}}

	if pg.compact {
		return pg.card(core.Symmetric(12, 14), 10,
			row(core.Style{AlignItems: core.AlignCenter, Gap: 12}, statusDot(cx, active), main),
			cancel,
			logout,
		)
	}
	return pg.card(core.Symmetric(12, 14), 12,
		row(core.Style{AlignItems: core.AlignCenter, Gap: 12},
			statusDot(cx, active),
			main,
			cancel,
			logout,
		),
	)
}

func telegramLoginCard(cx *core.Scope, pg page) core.Node {
	p := pg.p
	editing := func() bool {
		return !p.Telegram.CredsSaved() || p.Telegram.EditingCreds()
	}
	return pg.groupCard(
		core.View{Style: core.Style{Gap: 10}, Children: []core.Node{
			core.Show{
				When: editing,
				Then: func(cx *core.Scope) core.Node { return telegramCredsForm(cx, pg) },
				Else: func(cx *core.Scope) core.Node { return telegramCredsDone(cx, pg) },
			},
		}},
		core.Show{
			When: func() bool { return !editing() && !p.Telegram.WaitingQR() },
			Then: func(cx *core.Scope) core.Node { return telegramPhoneStep(cx, pg) },
		},
		core.Show{
			When: func() bool { return !editing() && p.Telegram.WaitingQR() },
			Then: func(cx *core.Scope) core.Node { return telegramQRStep(cx, pg) },
		},
		core.Show{
			When: func() bool { return !editing() && p.Telegram.WaitingCode() },
			Then: func(cx *core.Scope) core.Node { return telegramCodeStep(cx, pg) },
		},
		core.Show{
			When: func() bool { return !editing() && p.Telegram.WaitingPassword() },
			Then: func(cx *core.Scope) core.Node { return telegramPasswordStep(cx, pg) },
		},
	)
}

func stepShell(cx *core.Scope, child core.Node) core.Node {
	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				BorderColor: ui.ColorsOf(cx).Border(),
				Borders:     core.Edges{Top: 1},
				Padding:     core.Edges{Top: 12},
			}
		},
		Children: []core.Node{child},
	}
}

func telegramCredsForm(cx *core.Scope, pg page) core.Node {
	p := pg.p
	onFocus, onBlur := pg.focusHandlers()

	apiID := pg.input(ui.Input{
		TestID: "telegramApiID", Label: "api_id", Placeholder: "如 1234567",
		Value: p.Telegram.APIIDDraft, OnChange: p.Telegram.SetAPIIDDraft,
		OnFocus: onFocus, OnBlur: onBlur,
	})
	apiHash := pg.input(ui.Input{
		TestID: "telegramApiHash", Label: "api_hash", Masked: true,
		PlaceholderFunc: func() string {
			if p.Telegram.CredsSaved() {
				return "已保存 · 输入新 api_hash 可替换"
			}
			return "api_hash"
		},
		Value: p.Telegram.APIHashDraft, OnChange: p.Telegram.SetAPIHashDraft,
		OnFocus: onFocus, OnBlur: onBlur,
	})

	idField := col(core.Style{Gap: 5, MinWidth: core.Pt(0)}, fieldLabel(cx, "api_id"), apiID)
	hashField := col(core.Style{Gap: 5, MinWidth: core.Pt(0)}, fieldLabel(cx, "api_hash"), apiHash)
	var fields core.Node
	if pg.compact {
		fields = col(core.Style{Gap: 8}, idField, hashField)
	} else {
		idField.Style.Width, idField.Style.FlexShrink = core.Pt(132), core.NoShrink
		hashField.Style.FlexGrow, hashField.Style.FlexBasis = 1, core.Pt(0)
		fields = row(core.Style{AlignItems: core.AlignStart, Gap: 10}, idField, hashField)
	}

	save := pg.button(ui.Button{
		Text: "保存凭据", Variant: ui.ButtonPrimary, TestID: "saveTelegramCreds",
		Disabled: func() bool { return strings.TrimSpace(p.Telegram.APIIDDraft()) == "" },
		OnPress:  p.Telegram.OnSaveCreds,
	})
	var actions core.Node
	if pg.compact {
		actions = save
	} else {
		actions = row(core.Style{JustifyContent: core.JustifyEnd}, save)
	}

	return col(core.Style{Gap: 10},
		fields,
		helperLine(cx, "在 my.telegram.org → API development tools 申请；两项都只存入系统钥匙串。", pg.compact),
		actions,
	)
}

func telegramCredsDone(cx *core.Scope, pg page) core.Node {
	p := pg.p
	colors := ui.ColorsOf(cx)
	sub := pg.textf(func() string {
		id := strings.TrimSpace(p.Telegram.APIIDDraft())
		if id == "" {
			id = "—"
		}
		return "api_id " + id + " · api_hash ••••••••"
	}, 11.5, core.FontWeightNormal, colors.Muted)
	sub.MaxLines = 1
	return row(core.Style{AlignItems: core.AlignCenter, Gap: 10},
		checkCircle(cx, 20),
		col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 1},
			pg.text("API 凭据已保存", 13, core.FontWeightSemibold, colors.Text),
			sub,
		),
		core.Show{When: p.Telegram.Idle, Then: func(*core.Scope) core.Node {
			return pg.button(ui.Button{
				Text: "修改", Variant: ui.ButtonGhost, TestID: "editTelegramCreds", OnPress: p.Telegram.OnEditCreds,
			})
		}},
	)
}

func telegramPhoneStep(cx *core.Scope, pg page) core.Node {
	p := pg.p
	colors := ui.ColorsOf(cx)
	onFocus, onBlur := pg.focusHandlers()

	phoneInput := pg.input(ui.Input{
		TestID: "telegramPhone", Label: "手机号", Placeholder: "+86 138 0000 0000",
		Value: p.Telegram.PhoneDraft, OnChange: p.Telegram.SetPhoneDraft,
		OnFocus: onFocus, OnBlur: onBlur,
	})
	send := pg.button(ui.Button{
		Text: "发送验证码", Variant: ui.ButtonPrimary, TestID: "telegramLoginBtn",
		Disabled: func() bool { return strings.TrimSpace(p.Telegram.PhoneDraft()) == "" },
		OnPress:  p.Telegram.OnStartLogin,
	})
	qr := pg.button(ui.Button{
		Text: "扫码登录", Variant: ui.ButtonSecondary, Icon: lucide.QrCode,
		TestID: "telegramQRLoginBtn", OnPress: p.Telegram.OnStartQRLogin,
	})
	form := col(core.Style{Gap: 8},
		fieldLabel(cx, "手机号"),
		inlineControl(cx, pg.compact, phoneInput, send),
		helperLine(cx, "含国家区号；验证码发送到 Telegram 已登录设备。", pg.compact),
		row(core.Style{Gap: 8}, qr),
	)

	phoneLabel := pg.textf(func() string {
		if strings.TrimSpace(p.Telegram.PhoneDraft()) == "" {
			return "已填写"
		}
		return p.Telegram.PhoneDraft()
	}, 11.5, core.FontWeightNormal, colors.Muted)
	done := row(core.Style{AlignItems: core.AlignCenter, Gap: 10},
		checkCircle(cx, 20),
		col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 1},
			pg.text("手机号", 13, core.FontWeightSemibold, colors.Text),
			phoneLabel,
		),
	)

	return stepShell(cx, core.Show{
		When: p.Telegram.Idle,
		Then: func(*core.Scope) core.Node { return form },
		Else: func(*core.Scope) core.Node {
			if strings.TrimSpace(p.Telegram.PhoneDraft()) == "" {
				return core.View{}
			}
			return done
		},
	})
}

func telegramQRStep(cx *core.Scope, pg page) core.Node {
	p := pg.p
	colors := ui.ColorsOf(cx)
	qrNode := core.Dynamic(func(cx *core.Scope) core.Node {
		data := p.Telegram.QRImage()
		if data == "" {
			return pg.text("正在生成登录二维码…", 12.5, core.FontWeightNormal, colors.Muted)
		}
		return core.View{
			StyleFunc: func() core.Style {
				return core.Style{
					Padding: core.All(10), CornerRadius: 12,
					Background: cx.Palette().Surface, AlignSelf: core.AlignCenter,
				}
			},
			Children: []core.Node{
				ui.Image{
					Source: core.Src(data), TestID: "telegramQRImage", Label: "Telegram 登录二维码",
					ResizeMode: core.Contain, AspectRatio: 1,
					Style: core.Style{Width: core.Pt(200), Height: core.Pt(200)},
				},
			},
		}
	})
	return stepShell(cx, col(core.Style{Gap: 10, AlignItems: core.AlignCenter},
		qrNode,
		helperLine(cx, "打开 Telegram → 设置 → 设备 → 关联设备，扫描二维码登录；二维码过期会自动刷新。", pg.compact),
	))
}

func telegramCodeStep(cx *core.Scope, pg page) core.Node {
	p := pg.p
	onFocus, onBlur := pg.focusHandlers()
	input := pg.input(ui.Input{
		TestID: "telegramCode", Label: "验证码", Placeholder: "输入 Telegram 验证码",
		Value: p.Telegram.CodeDraft, OnChange: p.Telegram.SetCodeDraft,
		OnFocus: onFocus, OnBlur: onBlur,
	})
	submit := pg.button(ui.Button{
		Text: "提交验证码", Variant: ui.ButtonPrimary, TestID: "submitTelegramCode",
		Disabled: func() bool { return strings.TrimSpace(p.Telegram.CodeDraft()) == "" },
		OnPress:  p.Telegram.OnSubmitCode,
	})
	return stepShell(cx, col(core.Style{Gap: 8},
		fieldLabel(cx, "验证码"),
		inlineControl(cx, pg.compact, input, submit),
		helperLine(cx, "输入 Telegram 中收到的登录验证码；登录期间可随时取消。", pg.compact),
	))
}

func telegramPasswordStep(cx *core.Scope, pg page) core.Node {
	p := pg.p
	onFocus, onBlur := pg.focusHandlers()
	input := pg.input(ui.Input{
		TestID: "telegramPassword", Label: "两步验证密码", Masked: true, Placeholder: "两步验证密码",
		Value: p.Telegram.PassDraft, OnChange: p.Telegram.SetPassDraft,
		OnFocus: onFocus, OnBlur: onBlur,
	})
	submit := pg.button(ui.Button{
		Text: "提交密码", Variant: ui.ButtonPrimary, TestID: "submitTelegramPassword",
		Disabled: func() bool { return strings.TrimSpace(p.Telegram.PassDraft()) == "" },
		OnPress:  p.Telegram.OnSubmitPassword,
	})
	return stepShell(cx, col(core.Style{Gap: 8},
		fieldLabel(cx, "两步验证密码"),
		inlineControl(cx, pg.compact, input, submit),
		helperLine(cx, "该账号开启了两步验证；密码只用于本次登录，不落盘。", pg.compact),
	))
}

func telegramExportCard(cx *core.Scope, pg page) core.Node {
	p := pg.p
	colors := ui.ColorsOf(cx)

	pathText := pg.textf(p.Telegram.PathText, 11.5, core.FontWeightNormal, colors.Muted)
	pathText.Style.LineHeight = 16
	pathText.MaxLines = 2

	info := row(core.Style{AlignItems: core.AlignCenter, Gap: 11, FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)},
		iconTile(cx, lucide.FolderOpen, 32),
		col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 1},
			pg.text("Telegram 导出 JSON", 13, core.FontWeightSemibold, colors.Text),
			pathText,
		),
	)
	pick := pg.button(ui.Button{
		Text: "选择文件…", Variant: ui.ButtonSecondary, Icon: lucide.FolderOpen,
		TestID: "pickTelegram", OnPress: p.Telegram.OnPickExport,
	})
	var fileRow core.Node
	if pg.compact {
		fileRow = col(core.Style{Gap: 10}, info, pick)
	} else {
		fileRow = row(core.Style{AlignItems: core.AlignCenter, Gap: 11}, info, pick)
	}

	return pg.groupCard(
		fileRow,
		helperLine(cx, "直连不可用时可导入 tdl 导出的 JSON；导入成功后才记住路径，环境变量 COLLECT_TELEGRAM_EXPORT 可覆盖。", pg.compact),
	)
}
