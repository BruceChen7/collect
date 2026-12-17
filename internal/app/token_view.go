package app

import (
	"strings"

	settingsui "collect/internal/ui/settings"
)

func (a *app) tokenView() settingsui.TokenView {
	return tokenViewFor(a.tokenState.Get(), a.secretSaved.Get(), a.tokenDraft.Get())
}

func tokenViewFor(state string, saved bool, draft string) settingsui.TokenView {
	v := settingsui.TokenView{
		StatusText:         "尚未保存 token。填写后点「保存 token」存入系统钥匙串。",
		RailStatus:         "未配置",
		PillLabel:          "未保存",
		PillTone:           settingsui.TokenToneNeutral,
		Placeholder:        "粘贴 app.raindrop.io → Settings → Integrations 的 Test token",
		PlaceholderCompact: "粘贴 Test token",
		CanClear:           saved,
	}
	if saved {
		v.Placeholder = "已保存 · 输入新 token 可替换"
		v.PlaceholderCompact = "已保存 · 输入新 token 替换"
	}
	switch state {
	case tokenStateSaved:
		v.StatusText = "已存入系统钥匙串（不回显内容）。输入新 token 保存可替换。"
		v.RailStatus = "token 已保存"
		v.PillLabel = "已保存"
		v.PillTone = settingsui.TokenToneAccent
		v.ShieldAccent = true
	case tokenStateEnv:
		v.StatusText = "启动环境变量 RAINDROP_TOKEN 生效中，优先于钥匙串。"
		if saved {
			v.StatusText = "启动环境变量 RAINDROP_TOKEN 生效中，优先于钥匙串；钥匙串中也有一枚已保存的 token（清除它不影响环境变量）。"
		}
		v.RailStatus = "环境变量生效中"
		v.PillLabel = "环境变量生效中"
		v.PillTone = settingsui.TokenToneAccent
		v.ShieldAccent = true
	case tokenStateUnavailable:
		v.StatusText = "当前平台没有可用的安全存储，token 只能走环境变量 RAINDROP_TOKEN。"
		v.RailStatus = "无安全存储"
		v.PillLabel = "无安全存储"
		v.PillTone = settingsui.TokenToneDanger
	case tokenStateError:
		v.StatusText = "读取系统钥匙串失败，请重试，或改用环境变量 RAINDROP_TOKEN。"
		v.RailStatus = "钥匙串读取失败"
		v.PillLabel = "读取失败"
		v.PillTone = settingsui.TokenToneDanger
	}
	if strings.TrimSpace(draft) != "" {
		v.PillLabel = "待保存"
		v.PillTone = settingsui.TokenToneNeutral
		if saved {
			v.StatusText = "已修改 · 点击保存后替换钥匙串中的 token"
		} else {
			v.StatusText = "尚未保存 · 点击保存后写入系统钥匙串"
		}
	}
	return v
}
