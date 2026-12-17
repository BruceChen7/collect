package app

import (
	"testing"

	settingsui "collect/internal/ui/settings"
)

func TestTokenViewFor(t *testing.T) {
	const (
		placeholderDesktop = "粘贴 app.raindrop.io → Settings → Integrations 的 Test token"
		placeholderCompact = "粘贴 Test token"
		placeholderSavedD  = "已保存 · 输入新 token 可替换"
		placeholderSavedC  = "已保存 · 输入新 token 替换"
	)
	cases := []struct {
		name  string
		state string
		saved bool
		draft string
		want  settingsui.TokenView
	}{
		{
			name:  "none",
			state: tokenStateNone,
			want: settingsui.TokenView{
				StatusText:         "尚未保存 token。填写后点「保存 token」存入系统钥匙串。",
				RailStatus:         "未配置",
				PillLabel:          "未保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderDesktop,
				PlaceholderCompact: placeholderCompact,
			},
		},
		{
			name:  "saved",
			state: tokenStateSaved,
			saved: true,
			want: settingsui.TokenView{
				StatusText:         "已存入系统钥匙串（不回显内容）。输入新 token 保存可替换。",
				RailStatus:         "token 已保存",
				PillLabel:          "已保存",
				PillTone:           settingsui.TokenToneAccent,
				Placeholder:        placeholderSavedD,
				PlaceholderCompact: placeholderSavedC,
				CanClear:           true,
				ShieldAccent:       true,
			},
		},
		{
			name:  "env without secret",
			state: tokenStateEnv,
			want: settingsui.TokenView{
				StatusText:         "启动环境变量 RAINDROP_TOKEN 生效中，优先于钥匙串。",
				RailStatus:         "环境变量生效中",
				PillLabel:          "环境变量生效中",
				PillTone:           settingsui.TokenToneAccent,
				Placeholder:        placeholderDesktop,
				PlaceholderCompact: placeholderCompact,
				ShieldAccent:       true,
			},
		},
		{
			name:  "env with secret",
			state: tokenStateEnv,
			saved: true,
			want: settingsui.TokenView{
				StatusText:         "启动环境变量 RAINDROP_TOKEN 生效中，优先于钥匙串；钥匙串中也有一枚已保存的 token（清除它不影响环境变量）。",
				RailStatus:         "环境变量生效中",
				PillLabel:          "环境变量生效中",
				PillTone:           settingsui.TokenToneAccent,
				Placeholder:        placeholderSavedD,
				PlaceholderCompact: placeholderSavedC,
				CanClear:           true,
				ShieldAccent:       true,
			},
		},
		{
			name:  "unavailable",
			state: tokenStateUnavailable,
			want: settingsui.TokenView{
				StatusText:         "当前平台没有可用的安全存储，token 只能走环境变量 RAINDROP_TOKEN。",
				RailStatus:         "无安全存储",
				PillLabel:          "无安全存储",
				PillTone:           settingsui.TokenToneDanger,
				Placeholder:        placeholderDesktop,
				PlaceholderCompact: placeholderCompact,
			},
		},
		{
			name:  "keychain error",
			state: tokenStateError,
			want: settingsui.TokenView{
				StatusText:         "读取系统钥匙串失败，请重试，或改用环境变量 RAINDROP_TOKEN。",
				RailStatus:         "钥匙串读取失败",
				PillLabel:          "读取失败",
				PillTone:           settingsui.TokenToneDanger,
				Placeholder:        placeholderDesktop,
				PlaceholderCompact: placeholderCompact,
			},
		},
		{
			name:  "unknown state falls back to none",
			state: "other",
			want: settingsui.TokenView{
				StatusText:         "尚未保存 token。填写后点「保存 token」存入系统钥匙串。",
				RailStatus:         "未配置",
				PillLabel:          "未保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderDesktop,
				PlaceholderCompact: placeholderCompact,
			},
		},
		{
			name:  "dirty unsaved",
			state: tokenStateNone,
			draft: "new-token",
			want: settingsui.TokenView{
				StatusText:         "尚未保存 · 点击保存后写入系统钥匙串",
				RailStatus:         "未配置",
				PillLabel:          "待保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderDesktop,
				PlaceholderCompact: placeholderCompact,
			},
		},
		{
			name:  "dirty replacing saved",
			state: tokenStateSaved,
			saved: true,
			draft: "new-token",
			want: settingsui.TokenView{
				StatusText:         "已修改 · 点击保存后替换钥匙串中的 token",
				RailStatus:         "token 已保存",
				PillLabel:          "待保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderSavedD,
				PlaceholderCompact: placeholderSavedC,
				CanClear:           true,
				ShieldAccent:       true,
			},
		},
		{
			name:  "dirty overrides unavailable tone",
			state: tokenStateUnavailable,
			draft: "new-token",
			want: settingsui.TokenView{
				StatusText:         "尚未保存 · 点击保存后写入系统钥匙串",
				RailStatus:         "无安全存储",
				PillLabel:          "待保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderDesktop,
				PlaceholderCompact: placeholderCompact,
			},
		},
		{
			name:  "whitespace draft is not dirty",
			state: tokenStateSaved,
			saved: true,
			draft: "   ",
			want: settingsui.TokenView{
				StatusText:         "已存入系统钥匙串（不回显内容）。输入新 token 保存可替换。",
				RailStatus:         "token 已保存",
				PillLabel:          "已保存",
				PillTone:           settingsui.TokenToneAccent,
				Placeholder:        placeholderSavedD,
				PlaceholderCompact: placeholderSavedC,
				CanClear:           true,
				ShieldAccent:       true,
			},
		},
		{
			name:  "none with saved flag",
			state: tokenStateNone,
			saved: true,
			want: settingsui.TokenView{
				StatusText:         "尚未保存 token。填写后点「保存 token」存入系统钥匙串。",
				RailStatus:         "未配置",
				PillLabel:          "未保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderSavedD,
				PlaceholderCompact: placeholderSavedC,
				CanClear:           true,
			},
		},
		{
			name:  "dirty over env with secret",
			state: tokenStateEnv,
			saved: true,
			draft: "new-token",
			want: settingsui.TokenView{
				StatusText:         "已修改 · 点击保存后替换钥匙串中的 token",
				RailStatus:         "环境变量生效中",
				PillLabel:          "待保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderSavedD,
				PlaceholderCompact: placeholderSavedC,
				CanClear:           true,
				ShieldAccent:       true,
			},
		},
		{
			name:  "dirty over keychain error",
			state: tokenStateError,
			draft: "new-token",
			want: settingsui.TokenView{
				StatusText:         "尚未保存 · 点击保存后写入系统钥匙串",
				RailStatus:         "钥匙串读取失败",
				PillLabel:          "待保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderDesktop,
				PlaceholderCompact: placeholderCompact,
			},
		},
		{
			name:  "unavailable with saved flag",
			state: tokenStateUnavailable,
			saved: true,
			want: settingsui.TokenView{
				StatusText:         "当前平台没有可用的安全存储，token 只能走环境变量 RAINDROP_TOKEN。",
				RailStatus:         "无安全存储",
				PillLabel:          "无安全存储",
				PillTone:           settingsui.TokenToneDanger,
				Placeholder:        placeholderSavedD,
				PlaceholderCompact: placeholderSavedC,
				CanClear:           true,
			},
		},
		{
			name:  "keychain error with saved flag",
			state: tokenStateError,
			saved: true,
			want: settingsui.TokenView{
				StatusText:         "读取系统钥匙串失败，请重试，或改用环境变量 RAINDROP_TOKEN。",
				RailStatus:         "钥匙串读取失败",
				PillLabel:          "读取失败",
				PillTone:           settingsui.TokenToneDanger,
				Placeholder:        placeholderSavedD,
				PlaceholderCompact: placeholderSavedC,
				CanClear:           true,
			},
		},
		{
			name:  "none with saved flag and dirty draft",
			state: tokenStateNone,
			saved: true,
			draft: "new-token",
			want: settingsui.TokenView{
				StatusText:         "已修改 · 点击保存后替换钥匙串中的 token",
				RailStatus:         "未配置",
				PillLabel:          "待保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderSavedD,
				PlaceholderCompact: placeholderSavedC,
				CanClear:           true,
			},
		},
		{
			name:  "saved state without saved flag",
			state: tokenStateSaved,
			want: settingsui.TokenView{
				StatusText:         "已存入系统钥匙串（不回显内容）。输入新 token 保存可替换。",
				RailStatus:         "token 已保存",
				PillLabel:          "已保存",
				PillTone:           settingsui.TokenToneAccent,
				Placeholder:        placeholderDesktop,
				PlaceholderCompact: placeholderCompact,
				ShieldAccent:       true,
			},
		},
		{
			name:  "saved state without saved flag and dirty draft",
			state: tokenStateSaved,
			draft: "new-token",
			want: settingsui.TokenView{
				StatusText:         "尚未保存 · 点击保存后写入系统钥匙串",
				RailStatus:         "token 已保存",
				PillLabel:          "待保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderDesktop,
				PlaceholderCompact: placeholderCompact,
				ShieldAccent:       true,
			},
		},
		{
			name:  "env without secret and dirty draft",
			state: tokenStateEnv,
			draft: "new-token",
			want: settingsui.TokenView{
				StatusText:         "尚未保存 · 点击保存后写入系统钥匙串",
				RailStatus:         "环境变量生效中",
				PillLabel:          "待保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderDesktop,
				PlaceholderCompact: placeholderCompact,
				ShieldAccent:       true,
			},
		},
		{
			name:  "unavailable with saved flag and dirty draft",
			state: tokenStateUnavailable,
			saved: true,
			draft: "new-token",
			want: settingsui.TokenView{
				StatusText:         "已修改 · 点击保存后替换钥匙串中的 token",
				RailStatus:         "无安全存储",
				PillLabel:          "待保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderSavedD,
				PlaceholderCompact: placeholderSavedC,
				CanClear:           true,
			},
		},
		{
			name:  "keychain error with saved flag and dirty draft",
			state: tokenStateError,
			saved: true,
			draft: "new-token",
			want: settingsui.TokenView{
				StatusText:         "已修改 · 点击保存后替换钥匙串中的 token",
				RailStatus:         "钥匙串读取失败",
				PillLabel:          "待保存",
				PillTone:           settingsui.TokenToneNeutral,
				Placeholder:        placeholderSavedD,
				PlaceholderCompact: placeholderSavedC,
				CanClear:           true,
			},
		},
		{
			name:  "whitespace draft with env state is not dirty",
			state: tokenStateEnv,
			draft: "   ",
			want: settingsui.TokenView{
				StatusText:         "启动环境变量 RAINDROP_TOKEN 生效中，优先于钥匙串。",
				RailStatus:         "环境变量生效中",
				PillLabel:          "环境变量生效中",
				PillTone:           settingsui.TokenToneAccent,
				Placeholder:        placeholderDesktop,
				PlaceholderCompact: placeholderCompact,
				ShieldAccent:       true,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tokenViewFor(tc.state, tc.saved, tc.draft); got != tc.want {
				t.Fatalf("tokenViewFor(%q, %v, %q) = %+v, want %+v", tc.state, tc.saved, tc.draft, got, tc.want)
			}
		})
	}
}
