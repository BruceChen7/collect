package app

import (
	"strings"

	settingsui "collect/internal/ui/settings"
)

type youtubeView struct {
	Status      string
	Channel     string
	Error       string
	Liked       bool
	Playlists   []youtubePlaylistSetting
	Busy        bool
	CustomSaved bool
}

func initialYouTubeStatus(hasRefreshToken, hasClient bool) string {
	if !hasClient {
		return settingsui.YouTubeStatusNeedsClient
	}
	if hasRefreshToken {
		return settingsui.YouTubeStatusConnected
	}
	return settingsui.YouTubeStatusNeedsAuth
}

func initialYouTubeView(cfg settings) youtubeView {
	return youtubeView{
		Status:      initialYouTubeStatus(false, builtinYouTubeConfigured()),
		Liked:       cfg.youtubeLikedValue(),
		Playlists:   append([]youtubePlaylistSetting(nil), cfg.YouTubePlaylists...),
		CustomSaved: strings.TrimSpace(cfg.YouTubeCustomClientID) != "",
	}
}

func (s settings) youtubeLikedValue() bool {
	if !s.YouTubeLikedChosen {
		return true
	}
	return s.YouTubeLiked
}

func (v youtubeView) waiting() bool {
	return v.Status == settingsui.YouTubeStatusWaiting
}

func (v youtubeView) connected() bool {
	return v.Status == settingsui.YouTubeStatusConnected
}

func (v youtubeView) canConnect() bool {
	return v.Status == settingsui.YouTubeStatusNeedsAuth || v.Status == settingsui.YouTubeStatusExpired
}

func (v youtubeView) enabledSelection() (bool, []youtubePlaylistSetting) {
	var out []youtubePlaylistSetting
	for _, p := range v.Playlists {
		if p.Enabled {
			out = append(out, p)
		}
	}
	return v.Liked, out
}

func (v youtubeView) railStatus() string {
	switch v.Status {
	case settingsui.YouTubeStatusConnected:
		return "已连接"
	case settingsui.YouTubeStatusWaiting:
		return "等待授权"
	case settingsui.YouTubeStatusExpired:
		return "需重连"
	case settingsui.YouTubeStatusNeedsClient:
		return "未配置"
	default:
		return "未连接"
	}
}

func (v youtubeView) title() string {
	switch v.Status {
	case settingsui.YouTubeStatusConnected:
		return "已连接"
	case settingsui.YouTubeStatusWaiting:
		return "等待浏览器授权…"
	case settingsui.YouTubeStatusExpired:
		return "授权已过期"
	case settingsui.YouTubeStatusNeedsClient:
		return "未配置 OAuth 客户端"
	default:
		return "未连接"
	}
}

func (v youtubeView) statusText() string {
	switch v.Status {
	case settingsui.YouTubeStatusConnected:
		if strings.TrimSpace(v.Channel) != "" {
			return "已连接频道「" + strings.TrimSpace(v.Channel) + "」：启动时自动补一次，也可从侧栏「同步 YouTube」手动同步。只读 youtube.readonly，仅拉取点赞视频与勾选的自建播放列表。"
		}
		return "已连接 Google 账号：启动时自动补一次，也可从侧栏「同步 YouTube」手动同步。只读 youtube.readonly，仅拉取点赞视频与勾选的自建播放列表。"
	case settingsui.YouTubeStatusWaiting:
		return "正在等待浏览器授权：已在系统浏览器打开 Google 授权页，完成后自动回到 Collect。若浏览器没有弹出，点「取消」后重试。"
	case settingsui.YouTubeStatusExpired:
		return "授权已过期或已被撤销（invalid_grant）：点「重新连接 Google 账号」重新授权即可继续同步，已入库条目保留。"
	case settingsui.YouTubeStatusNeedsClient:
		return "未配置 OAuth 客户端：请在下方「高级：使用自己的 OAuth 客户端」填入 Client ID 与 Client Secret，或使用注入了内置客户端的发布构建。"
	default:
		return "未连接：点「连接 YouTube」在系统浏览器用 Google 账号完成只读授权（youtube.readonly）。首次会看到「Google 未验证此应用」提示，点「高级 → 继续」即可。"
	}
}

func (v youtubeView) pill() (string, settingsui.TokenTone) {
	switch v.Status {
	case settingsui.YouTubeStatusConnected:
		return "已连接", settingsui.TokenToneAccent
	case settingsui.YouTubeStatusWaiting:
		return "等待授权", settingsui.TokenToneNeutral
	case settingsui.YouTubeStatusExpired:
		return "授权过期", settingsui.TokenToneDanger
	case settingsui.YouTubeStatusNeedsClient:
		return "未配置", settingsui.TokenToneDanger
	default:
		return "未连接", settingsui.TokenToneNeutral
	}
}
