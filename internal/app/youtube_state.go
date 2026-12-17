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

type youtubeStatusMeta struct {
	rail  string
	title string
	pill  string
	tone  settingsui.TokenTone
}

var youtubeStatusMetas = map[string]youtubeStatusMeta{
	settingsui.YouTubeStatusNeedsClient: {rail: "未配置", title: "未配置 OAuth 客户端", pill: "未配置", tone: settingsui.TokenToneDanger},
	settingsui.YouTubeStatusNeedsAuth:   {rail: "未连接", title: "未连接", pill: "未连接", tone: settingsui.TokenToneNeutral},
	settingsui.YouTubeStatusWaiting:     {rail: "等待授权", title: "等待浏览器授权…", pill: "等待授权", tone: settingsui.TokenToneNeutral},
	settingsui.YouTubeStatusConnected:   {rail: "已连接", title: "已连接", pill: "已连接", tone: settingsui.TokenToneAccent},
	settingsui.YouTubeStatusExpired:     {rail: "需重连", title: "授权已过期", pill: "授权过期", tone: settingsui.TokenToneDanger},
}

func youtubeStatusMetaFor(status string) youtubeStatusMeta {
	if m, ok := youtubeStatusMetas[status]; ok {
		return m
	}
	return youtubeStatusMetas[settingsui.YouTubeStatusNeedsAuth]
}

func normalizeYouTubeAuthStatus(status string) string {
	if status == "" || status == settingsui.YouTubeStatusWaiting {
		return settingsui.YouTubeStatusNeedsAuth
	}
	return status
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
	return youtubeStatusMetaFor(v.Status).rail
}

func (v youtubeView) title() string {
	return youtubeStatusMetaFor(v.Status).title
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
	m := youtubeStatusMetaFor(v.Status)
	return m.pill, m.tone
}
