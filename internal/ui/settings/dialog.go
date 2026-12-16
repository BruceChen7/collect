package settings

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/ui/kit"
)

type FeedRow struct {
	URL   string
	Title string
}

type TokenProps struct {
	Draft     func() string
	SetDraft  func(string)
	StateText func() string
	Saved     func() bool
	OnSave    func()
	OnClear   func()
}

type TelegramProps struct {
	StateText        func() string
	ShowLoginForm    func() bool
	APIIDDraft       func() string
	SetAPIIDDraft    func(string)
	APIHashDraft     func() string
	SetAPIHashDraft  func(string)
	PhoneDraft       func() string
	SetPhoneDraft    func(string)
	CodeDraft        func() string
	SetCodeDraft     func(string)
	PassDraft        func() string
	SetPassDraft     func(string)
	Idle             func() bool
	WaitingCode      func() bool
	WaitingPassword  func() bool
	SessionSaved     func() bool
	PathText         func() string
	OnSaveCreds      func()
	OnStartLogin     func()
	OnSubmitCode     func()
	OnSubmitPassword func()
	OnCancelLogin    func()
	OnLogout         func()
	OnPickExport     func()
}

type RSSProps struct {
	Feeds            func() []FeedRow
	URLDraft         func() string
	SetURLDraft      func(string)
	TitleDraft       func() string
	SetTitleDraft    func(string)
	IntervalDraft    func() string
	SetIntervalDraft func(string)
	OnAdd            func()
	OnDelete         func(string)
	OnPickOPML       func()
	OnExportOPML     func()
	OnSaveInterval   func()
}

type Props struct {
	Open         func() bool
	OnOpenChange func(bool, base.Reason)
	Message      func() string
	OnClose      func()
	SetEditing   func(bool)
	Token        TokenProps
	Telegram     TelegramProps
	RSS          RSSProps
}

func Dialog(cx *core.Scope, p Props) core.Node {
	colors := ui.ColorsOf(cx)
	return ui.Dialog{
		TestID:       "settingsDialog",
		Title:        "设置",
		Description:  "凭据只存系统钥匙串，不写入普通存储；环境变量仅作开发覆盖，优先于钥匙串。",
		Open:         p.Open,
		OnOpenChange: p.OnOpenChange,
		Children: []core.Node{
			ui.ScrollView{
				TestID:       "settingsScroll",
				ContentStyle: core.Style{Gap: 12},
				Children: []core.Node{
					core.Show{
						When: func() bool { return p.Message() != "" },
						Then: func(*core.Scope) core.Node {
							return kit.Txtf(cx, func() string { return p.Message() }, 12, core.FontWeightNormal, colors.Muted)
						},
					},
					kit.Txt(cx, "Raindrop Test token", 13, core.FontWeightSemibold, colors.Text),
					ui.Input{
						TestID:      "raindropToken",
						Masked:      true,
						Placeholder: "粘贴 app.raindrop.io → Settings → Integrations 的 Test token",
						Value:       p.Token.Draft,
						OnChange:    p.Token.SetDraft,
						OnFocus:     func() { p.SetEditing(true) },
						OnBlur:      func() { p.SetEditing(false) },
					},
					kit.Txtf(cx, p.Token.StateText, 12, core.FontWeightNormal, colors.Muted),
					core.Show{
						When: p.Token.Saved,
						Then: func(*core.Scope) core.Node {
							return ui.Button{
								Text: "清除已保存的 token", Variant: ui.ButtonGhost, TestID: "clearToken",
								OnPress: p.Token.OnClear,
							}
						},
					},
					core.View{Style: core.Style{Height: core.Pt(10)}},
					kit.Txt(cx, "Telegram 账号", 13, core.FontWeightSemibold, colors.Text),
					kit.Txtf(cx, p.Telegram.StateText, 12, core.FontWeightNormal, colors.Muted),
					core.Show{
						When: p.Telegram.ShowLoginForm,
						Then: func(*core.Scope) core.Node {
							return kit.Col(core.Style{Gap: 6},
								ui.Input{
									TestID:      "telegramApiID",
									Placeholder: "api_id（my.telegram.org → API development tools 申请）",
									Value:       p.Telegram.APIIDDraft,
									OnChange:    p.Telegram.SetAPIIDDraft,
									OnFocus:     func() { p.SetEditing(true) },
									OnBlur:      func() { p.SetEditing(false) },
								},
								ui.Input{
									TestID:      "telegramApiHash",
									Masked:      true,
									Placeholder: "api_hash",
									Value:       p.Telegram.APIHashDraft,
									OnChange:    p.Telegram.SetAPIHashDraft,
									OnFocus:     func() { p.SetEditing(true) },
									OnBlur:      func() { p.SetEditing(false) },
								},
								ui.Button{
									Text: "保存 api 凭据", Variant: ui.ButtonSecondary, TestID: "saveTelegramCreds",
									Disabled: func() bool { return strings.TrimSpace(p.Telegram.APIIDDraft()) == "" },
									OnPress:  p.Telegram.OnSaveCreds,
								},
								ui.Input{
									TestID:      "telegramPhone",
									Placeholder: "手机号（含国家区号，如 +8613800000000）",
									Value:       p.Telegram.PhoneDraft,
									OnChange:    p.Telegram.SetPhoneDraft,
									OnFocus:     func() { p.SetEditing(true) },
									OnBlur:      func() { p.SetEditing(false) },
								},
								core.Show{
									When: p.Telegram.Idle,
									Then: func(*core.Scope) core.Node {
										return ui.Button{
											Text: "开始登录（发送验证码）", Variant: ui.ButtonSecondary, Icon: lucide.Send,
											TestID:   "telegramLoginBtn",
											Disabled: func() bool { return strings.TrimSpace(p.Telegram.PhoneDraft()) == "" },
											OnPress:  p.Telegram.OnStartLogin,
										}
									},
								},
								core.Show{
									When: p.Telegram.WaitingCode,
									Then: func(*core.Scope) core.Node {
										return kit.Col(core.Style{Gap: 6},
											ui.Input{
												TestID:      "telegramCode",
												Placeholder: "Telegram 验证码",
												Value:       p.Telegram.CodeDraft,
												OnChange:    p.Telegram.SetCodeDraft,
												OnFocus:     func() { p.SetEditing(true) },
												OnBlur:      func() { p.SetEditing(false) },
											},
											ui.Button{
												Text: "提交验证码", Variant: ui.ButtonPrimary, TestID: "submitTelegramCode",
												Disabled: func() bool { return strings.TrimSpace(p.Telegram.CodeDraft()) == "" },
												OnPress:  p.Telegram.OnSubmitCode,
											},
										)
									},
								},
								core.Show{
									When: p.Telegram.WaitingPassword,
									Then: func(*core.Scope) core.Node {
										return kit.Col(core.Style{Gap: 6},
											ui.Input{
												TestID:      "telegramPassword",
												Masked:      true,
												Placeholder: "两步验证密码",
												Value:       p.Telegram.PassDraft,
												OnChange:    p.Telegram.SetPassDraft,
												OnFocus:     func() { p.SetEditing(true) },
												OnBlur:      func() { p.SetEditing(false) },
											},
											ui.Button{
												Text: "提交密码", Variant: ui.ButtonPrimary, TestID: "submitTelegramPassword",
												Disabled: func() bool { return strings.TrimSpace(p.Telegram.PassDraft()) == "" },
												OnPress:  p.Telegram.OnSubmitPassword,
											},
										)
									},
								},
								core.Show{
									When: func() bool { return !p.Telegram.Idle() },
									Then: func(*core.Scope) core.Node {
										return ui.Button{
											Text: "取消登录", Variant: ui.ButtonGhost, TestID: "cancelTelegramLogin",
											OnPress: p.Telegram.OnCancelLogin,
										}
									},
								},
							)
						},
					},
					core.Show{
						When: p.Telegram.SessionSaved,
						Then: func(*core.Scope) core.Node {
							return ui.Button{
								Text: "退出 Telegram 登录", Variant: ui.ButtonGhost, TestID: "telegramLogout",
								OnPress: p.Telegram.OnLogout,
							}
						},
					},
					core.View{Style: core.Style{Height: core.Pt(8)}},
					kit.Txt(cx, "或用导出文件导入（兜底）", 13, core.FontWeightSemibold, colors.Text),
					kit.Txtf(cx, p.Telegram.PathText, 12, core.FontWeightNormal, colors.Muted),
					ui.Button{
						Text: "选择导出文件…", Variant: ui.ButtonSecondary, Icon: lucide.FolderOpen,
						TestID:  "pickTelegram",
						OnPress: p.Telegram.OnPickExport,
					},
					core.View{Style: core.Style{Height: core.Pt(10)}},
					kit.Txt(cx, "RSS 订阅", 13, core.FontWeightSemibold, colors.Text),
					kit.Txtf(cx, func() string {
						if n := len(p.RSS.Feeds()); n > 0 {
							return fmt.Sprintf("%d 个订阅", n)
						}
						return "还没有订阅"
					}, 12, core.FontWeightNormal, colors.Muted),
					core.Each(
						p.RSS.Feeds,
						func(f FeedRow) string { return f.URL },
						func(cx2 *core.Scope, item func() FeedRow, index func() int) core.Node {
							idx := core.Untracked(cx2, index)
							return kit.RowView(core.Style{Gap: 8, AlignItems: core.AlignCenter},
								kit.Col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
									kit.Txtf(cx2, func() string {
										f := item()
										if f.Title != "" {
											return f.Title
										}
										return f.URL
									}, 12.5, core.FontWeightSemibold, colors.Text),
									core.Show{
										When: func() bool {
											f := item()
											return f.Title != "" && f.Title != f.URL
										},
										Then: func(*core.Scope) core.Node {
											return kit.Txtf(cx2, func() string { return item().URL }, 11, core.FontWeightNormal, colors.Muted)
										},
									},
								),
								core.View{Style: core.Style{FlexGrow: 1}},
								ui.Button{
									Text: "删除", Variant: ui.ButtonGhost, TestID: fmt.Sprintf("deleteFeed-%d", idx),
									OnPress: func() { p.RSS.OnDelete(item().URL) },
								},
							)
						}),
					ui.Input{
						TestID:      "newFeedURL",
						Placeholder: "feed URL，如 https://example.com/feed.xml",
						Value:       p.RSS.URLDraft,
						OnChange:    p.RSS.SetURLDraft,
						OnFocus:     func() { p.SetEditing(true) },
						OnBlur:      func() { p.SetEditing(false) },
					},
					ui.Input{
						TestID:      "newFeedTitle",
						Placeholder: "标题（可选，留空用源自身标题）",
						Value:       p.RSS.TitleDraft,
						OnChange:    p.RSS.SetTitleDraft,
						OnFocus:     func() { p.SetEditing(true) },
						OnBlur:      func() { p.SetEditing(false) },
					},
					ui.Button{
						Text: "添加订阅", Variant: ui.ButtonSecondary, TestID: "addFeedBtn",
						Disabled: func() bool { return strings.TrimSpace(p.RSS.URLDraft()) == "" },
						OnPress:  p.RSS.OnAdd,
					},
					ui.Button{
						Text: "导入 OPML…", Variant: ui.ButtonSecondary, TestID: "importOPML",
						OnPress: p.RSS.OnPickOPML,
					},
					ui.Button{
						Text: "导出 OPML", Variant: ui.ButtonSecondary, TestID: "exportOPML",
						OnPress: p.RSS.OnExportOPML,
					},
					ui.Input{
						TestID:      "rssInterval",
						Placeholder: "定时轮询间隔（分钟，0=关闭）",
						Value:       p.RSS.IntervalDraft,
						OnChange:    p.RSS.SetIntervalDraft,
						OnFocus:     func() { p.SetEditing(true) },
						OnBlur:      func() { p.SetEditing(false) },
					},
					ui.Button{
						Text: "保存轮询间隔", Variant: ui.ButtonSecondary, TestID: "saveRSSInterval",
						OnPress: p.RSS.OnSaveInterval,
					},
				},
			},
		},
		Footer: []core.Node{
			ui.Button{
				Text: "关闭", Variant: ui.ButtonSecondary, TestID: "closeSettings",
				OnPress: p.OnClose,
			},
			ui.Button{
				Text: "保存 token", Variant: ui.ButtonPrimary, TestID: "saveToken",
				Disabled: func() bool { return strings.TrimSpace(p.Token.Draft()) == "" },
				OnPress:  p.Token.OnSave,
			},
		},
	}
}
