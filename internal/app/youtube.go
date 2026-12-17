package app

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"collect/internal/model"
	"collect/internal/sources/youtube"
	settingsui "collect/internal/ui/settings"
)

var autoYouTubeSyncOnLaunch = true

var errYouTubeNotAuthorized = errors.New("未找到 YouTube 授权")

type ytCallbackResult struct {
	code string
	err  string
}

type ytAuthOutcome struct {
	errText   string
	status    string
	token     youtube.Token
	channel   string
	listed    bool
	playlists []youtube.Playlist
	listErr   error
}

type ytSyncResult struct {
	auto       bool
	status     string
	err        error
	partialErr error
	token      youtube.Token
	channel    string
	items      []model.Item
}

func (a *app) setYouTubeFeedback(msg string) {
	a.setPaneFeedback(settingsui.PaneYouTube, msg)
}

func (a *app) refreshYouTubeState() {
	a.ytStateSeq++
	seq := a.ytStateSeq
	customID := a.cfg.YouTubeCustomClientID
	cx := a.cx
	go func() {
		customSecret, _, _ := cx.Secrets().Get(secretYouTubeCustomClientSecret)
		refresh, _, _ := cx.Secrets().Get(secretYouTubeRefreshToken)
		clientID, _ := resolveYouTubeClient(customID, customSecret)
		hasClient := clientID != ""
		hasRefresh := strings.TrimSpace(refresh) != ""
		cx.Post(func() {
			if seq != a.ytStateSeq {
				return
			}
			v := a.ytView.Get()
			v.CustomSaved = strings.TrimSpace(customID) != ""
			v.Liked = a.cfg.youtubeLikedValue()
			v.Playlists = append([]youtubePlaylistSetting(nil), a.cfg.YouTubePlaylists...)
			if !v.waiting() && !v.Busy && v.Status != settingsui.YouTubeStatusExpired {
				v.Status = initialYouTubeStatus(hasRefresh, hasClient)
				if v.Status != settingsui.YouTubeStatusConnected {
					v.Channel = ""
				}
				v.Error = ""
			}
			a.ytView.Set(v)
			a.tryAutoSyncYouTube()
		})
	}()
}

func (a *app) tryAutoSyncYouTube() {
	if !autoYouTubeSyncOnLaunch {
		return
	}
	v := a.ytView.Get()
	if !v.connected() || a.ytAutoSynced || v.Busy {
		return
	}
	a.ytAutoSynced = true
	a.syncYouTube(true)
}

func (a *app) connectYouTube() {
	v := a.ytView.Get()
	if v.waiting() || v.Busy {
		return
	}
	if v.Status == settingsui.YouTubeStatusNeedsClient {
		a.setYouTubeFeedback("YouTube 未配置 OAuth 客户端：请在「高级：使用自己的 OAuth 客户端」填入 Client ID 与 Client Secret。")
		return
	}
	customID := a.cfg.YouTubeCustomClientID
	cx := a.cx
	go func() {
		customSecret, _, _ := cx.Secrets().Get(secretYouTubeCustomClientSecret)
		clientID, clientSecret := resolveYouTubeClient(customID, customSecret)
		cx.Post(func() { a.startYouTubeAuth(clientID, clientSecret) })
	}()
}

func (a *app) startYouTubeAuth(clientID, clientSecret string) {
	v := a.ytView.Get()
	if v.waiting() {
		return
	}
	if clientID == "" || clientSecret == "" {
		a.setYouTubeFeedback("YouTube 连接失败：未配置 OAuth 客户端。请填写「高级：自定义 OAuth 客户端」。")
		return
	}
	pkce, err := youtube.NewPKCE()
	if err != nil {
		a.setYouTubeFeedback("YouTube 连接失败：" + err.Error())
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		a.setYouTubeFeedback("YouTube 连接失败：无法监听本机回调端口：" + err.Error())
		return
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		ln.Close()
		a.setYouTubeFeedback("YouTube 连接失败：无法取得本机回调端口。")
		return
	}
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/callback", addr.Port)
	authURL := youtube.BuildAuthURL(clientID, redirectURI, pkce)

	resultCh := make(chan ytCallbackResult, 1)
	var once sync.Once
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("state") != pkce.State {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, callbackPage("授权校验失败", "state 不匹配，请回到 Collect 重新发起连接。"))
			return
		}
		res := ytCallbackResult{code: q.Get("code"), err: q.Get("error")}
		accepted := false
		once.Do(func() {
			accepted = true
			resultCh <- res
			close(resultCh)
		})
		if !accepted {
			_, _ = io.WriteString(w, callbackPage("已处理", "这次授权回调已经处理过了，可以关闭此页面。"))
			return
		}
		if res.err != "" {
			_, _ = io.WriteString(w, callbackPage("授权未完成", "Google 返回："+res.err+"。可以关闭此页面回到 Collect。"))
			return
		}
		_, _ = io.WriteString(w, callbackPage("授权完成", "可以关闭此页面回到 Collect。"))
	})
	srv := &http.Server{Handler: handler}

	a.ytAuthSeq++
	seq := a.ytAuthSeq
	prev := v.Status
	a.ytPrevStatus = prev
	ctx, cancel := context.WithCancel(context.Background())
	a.ytAuthCancel = cancel
	v.Status = settingsui.YouTubeStatusWaiting
	v.Error = ""
	a.ytView.Set(v)
	a.setYouTubeFeedback("已在浏览器打开 Google 授权页，请完成只读授权；完成后会自动回到 Collect。")
	go srv.Serve(ln)
	a.cx.OpenURL(authURL, func(opened bool) {
		if opened {
			return
		}
		a.cx.Post(func() {
			if seq != a.ytAuthSeq {
				return
			}
			a.setYouTubeFeedback("无法打开系统浏览器；请检查浏览器后点「取消」再重试。")
		})
	})

	cx := a.cx
	go func() {
		defer srv.Close()
		defer ln.Close()
		waitCtx, waitCancel := context.WithTimeout(ctx, 5*time.Minute)
		defer waitCancel()
		var res ytCallbackResult
		select {
		case <-waitCtx.Done():
			cx.Post(func() {
				a.applyYouTubeAuthOutcome(seq, ytAuthOutcome{errText: "YouTube 授权超时或已取消。", status: prev})
			})
			return
		case res = <-resultCh:
		}
		if res.err != "" {
			cx.Post(func() {
				a.applyYouTubeAuthOutcome(seq, ytAuthOutcome{errText: "授权未完成：" + res.err, status: prev})
			})
			return
		}
		httpClient := &http.Client{Timeout: 30 * time.Second}
		tok, err := youtube.ExchangeCode(waitCtx, httpClient, clientID, clientSecret, redirectURI, res.code, pkce.Verifier)
		if err != nil {
			cx.Post(func() {
				a.applyYouTubeAuthOutcome(seq, ytAuthOutcome{errText: "YouTube 连接失败：" + err.Error(), status: prev})
			})
			return
		}
		if strings.TrimSpace(tok.RefreshToken) == "" {
			cx.Post(func() {
				a.applyYouTubeAuthOutcome(seq, ytAuthOutcome{errText: "YouTube 连接失败：Google 未返回 refresh token，请撤销该应用的访问权限后重试。", status: prev})
			})
			return
		}
		if err := cx.Secrets().Set(secretYouTubeRefreshToken, tok.RefreshToken); err != nil {
			msg := "YouTube 连接失败：保存授权到系统钥匙串失败：" + err.Error()
			if errors.Is(err, core.ErrSecretsUnavailable) {
				msg = "YouTube 连接失败：当前平台没有安全存储，无法保存授权（" + err.Error() + "）。"
			}
			cx.Post(func() {
				a.applyYouTubeAuthOutcome(seq, ytAuthOutcome{errText: msg, status: prev})
			})
			return
		}
		client := &youtube.Client{AccessToken: tok.AccessToken, HTTP: httpClient}
		channel, _, chErr := client.OwnChannel(waitCtx)
		playlists, plErr := client.ListOwnPlaylists(waitCtx)
		listErr := chErr
		if listErr == nil {
			listErr = plErr
		}
		cx.Post(func() {
			a.applyYouTubeAuthOutcome(seq, ytAuthOutcome{
				token:     tok,
				channel:   channel,
				listed:    plErr == nil,
				playlists: playlists,
				listErr:   listErr,
			})
		})
	}()
}

func (a *app) cancelYouTubeAuth() {
	v := a.ytView.Get()
	if !v.waiting() {
		return
	}
	a.ytAuthSeq++
	if a.ytAuthCancel != nil {
		a.ytAuthCancel()
		a.ytAuthCancel = nil
	}
	status := a.ytPrevStatus
	if status == "" || status == settingsui.YouTubeStatusWaiting {
		status = settingsui.YouTubeStatusNeedsAuth
	}
	v.Status = status
	v.Error = ""
	a.ytView.Set(v)
	a.setYouTubeFeedback("已取消 YouTube 授权。")
}

func (a *app) applyYouTubeAuthOutcome(seq int, out ytAuthOutcome) {
	if seq != a.ytAuthSeq {
		return
	}
	a.ytAuthCancel = nil
	v := a.ytView.Get()
	if out.errText != "" {
		status := out.status
		if status == "" || status == settingsui.YouTubeStatusWaiting {
			status = settingsui.YouTubeStatusNeedsAuth
		}
		v.Status = status
		v.Error = out.errText
		a.ytView.Set(v)
		a.setYouTubeFeedback(out.errText)
		return
	}
	a.ytAccessToken = out.token.AccessToken
	a.ytAccessExpiry = out.token.ExpiresAt
	v.Status = settingsui.YouTubeStatusConnected
	v.Channel = out.channel
	v.Error = ""
	v.Busy = false
	if out.listed {
		merged := mergeYouTubePlaylists(a.cfg.YouTubePlaylists, out.playlists)
		a.cfg.YouTubePlaylists = merged
		v.Playlists = append([]youtubePlaylistSetting(nil), merged...)
	}
	if !a.cfg.YouTubeLikedChosen {
		a.cfg.YouTubeLikedChosen = true
		a.cfg.YouTubeLiked = true
	}
	v.Liked = a.cfg.youtubeLikedValue()
	a.ytView.Set(v)

	likedChosen, likedVal := a.cfg.YouTubeLikedChosen, a.cfg.YouTubeLiked
	playlists := append([]youtubePlaylistSetting(nil), a.cfg.YouTubePlaylists...)
	cx := a.cx
	go func() {
		err := a.updateSettings(func(s *settings) {
			s.YouTubeLikedChosen = likedChosen
			s.YouTubeLiked = likedVal
			s.YouTubePlaylists = playlists
		})
		if err != nil {
			cx.Post(func() { a.setYouTubeFeedback("YouTube 设置保存失败：" + err.Error()) })
		}
	}()
	if out.listErr != nil {
		a.setYouTubeFeedback("YouTube 已连接，但列出播放列表失败：" + out.listErr.Error())
	} else {
		a.setYouTubeFeedback("YouTube 已连接，正在同步收藏…")
	}
	a.tryAutoSyncYouTube()
}

func (a *app) disconnectYouTube() {
	v := a.ytView.Get()
	if v.waiting() {
		a.cancelYouTubeAuth()
	}
	customID := a.cfg.YouTubeCustomClientID
	cx := a.cx
	a.ytAccessToken, a.ytAccessExpiry = "", time.Time{}
	a.ytAutoSynced = false
	go func() {
		err := cx.Secrets().Delete(secretYouTubeRefreshToken)
		customSecret, _, _ := cx.Secrets().Get(secretYouTubeCustomClientSecret)
		clientID, _ := resolveYouTubeClient(customID, customSecret)
		hasClient := clientID != ""
		cx.Post(func() {
			if err != nil {
				a.setYouTubeFeedback("断开 YouTube 连接失败：" + err.Error())
				return
			}
			cur := a.ytView.Get()
			cur.Status = initialYouTubeStatus(false, hasClient)
			cur.Channel = ""
			cur.Error = ""
			cur.Busy = false
			a.ytView.Set(cur)
			a.setYouTubeFeedback("已断开 YouTube 连接，已入库条目保留。")
		})
	}()
}

func (a *app) toggleYouTubeLiked(checked bool) {
	v := a.ytView.Get()
	v.Liked = checked
	a.ytView.Set(v)
	a.cfg.YouTubeLiked = checked
	a.cfg.YouTubeLikedChosen = true
	a.persistYouTubeSelection()
}

func (a *app) toggleYouTubePlaylist(id string, checked bool) {
	v := a.ytView.Get()
	playlists := append([]youtubePlaylistSetting(nil), v.Playlists...)
	for i := range playlists {
		if playlists[i].ID == id {
			playlists[i].Enabled = checked
		}
	}
	v.Playlists = playlists
	a.ytView.Set(v)
	a.cfg.YouTubePlaylists = append([]youtubePlaylistSetting(nil), playlists...)
	a.persistYouTubeSelection()
}

func (a *app) persistYouTubeSelection() {
	liked, chosen := a.cfg.YouTubeLiked, a.cfg.YouTubeLikedChosen
	playlists := append([]youtubePlaylistSetting(nil), a.cfg.YouTubePlaylists...)
	cx := a.cx
	go func() {
		err := a.updateSettings(func(s *settings) {
			s.YouTubeLiked = liked
			s.YouTubeLikedChosen = chosen
			s.YouTubePlaylists = playlists
		})
		if err != nil {
			cx.Post(func() { a.setYouTubeFeedback("YouTube 设置保存失败：" + err.Error()) })
		}
	}()
}

func (a *app) toggleYouTubeCustomEdit() {
	a.ytEditingCustom.Set(!a.ytEditingCustom.Get())
}

func (a *app) saveYouTubeCustomClient() {
	id := strings.TrimSpace(a.ytCustomIDDraft.Get())
	secret := strings.TrimSpace(a.ytCustomSecretDraft.Get())
	if id == "" || secret == "" {
		a.setYouTubeFeedback("保存自定义 OAuth 客户端失败：Client ID 与 Client Secret 都不能为空。")
		return
	}
	cx := a.cx
	go func() {
		err := cx.Secrets().Set(secretYouTubeCustomClientSecret, secret)
		cx.Post(func() {
			if err != nil {
				msg := "保存自定义 OAuth 客户端失败：" + err.Error()
				if errors.Is(err, core.ErrSecretsUnavailable) {
					msg += "（当前平台没有安全存储。）"
				}
				a.setYouTubeFeedback(msg)
				return
			}
			a.cfg.YouTubeCustomClientID = id
			a.ytCustomIDDraft.Set("")
			a.ytCustomSecretDraft.Set("")
			a.ytEditingCustom.Set(false)
			go func() {
				if err := a.updateSettings(func(s *settings) { s.YouTubeCustomClientID = id }); err != nil {
					cx.Post(func() {
						a.setYouTubeFeedback("自定义 OAuth 客户端已生效，但持久化失败：" + err.Error())
					})
				}
			}()
			a.setYouTubeFeedback("已保存自定义 OAuth 客户端凭据。")
			a.refreshYouTubeState()
		})
	}()
}

func (a *app) clearYouTubeCustomClient() {
	cx := a.cx
	go func() {
		err := cx.Secrets().Delete(secretYouTubeCustomClientSecret)
		cx.Post(func() {
			if err != nil {
				a.setYouTubeFeedback("清除自定义 OAuth 客户端失败：" + err.Error())
				return
			}
			a.cfg.YouTubeCustomClientID = ""
			a.ytEditingCustom.Set(false)
			go func() { _ = a.updateSettings(func(s *settings) { s.YouTubeCustomClientID = "" }) }()
			a.setYouTubeFeedback("已清除自定义 OAuth 客户端，将使用内置客户端。")
			a.refreshYouTubeState()
		})
	}()
}

func (a *app) syncYouTube(auto bool) {
	v := a.ytView.Get()
	if v.Busy {
		if !auto {
			a.setYouTubeFeedback("YouTube 同步已在进行中。")
		}
		return
	}
	if v.waiting() {
		if !auto {
			a.setYouTubeFeedback("YouTube 授权进行中，完成后再同步。")
		}
		return
	}
	if v.Status == settingsui.YouTubeStatusNeedsClient || v.Status == settingsui.YouTubeStatusNeedsAuth {
		if !auto {
			a.setYouTubeFeedback("YouTube 未连接：在「设置 → YouTube」点「连接 YouTube」后即可同步。")
		}
		return
	}
	liked, playlists := v.enabledSelection()
	if !liked && len(playlists) == 0 {
		if !auto {
			a.setYouTubeFeedback("YouTube 未选择要同步的收藏列表：在「设置 → YouTube」勾选点赞视频或播放列表。")
		}
		return
	}
	v.Busy = true
	a.ytView.Set(v)
	if !auto {
		a.setStatus("正在同步 YouTube…")
	}
	cx := a.cx
	customID := a.cfg.YouTubeCustomClientID
	accessToken := a.ytAccessToken
	accessExpiry := a.ytAccessExpiry
	channel := v.Channel
	go func() {
		httpClient := &http.Client{Timeout: 30 * time.Second}
		fail := func(status string, err error) {
			a.applyYouTubeSyncResult(ytSyncResult{auto: auto, status: status, err: err})
		}
		customSecret, _, _ := cx.Secrets().Get(secretYouTubeCustomClientSecret)
		refreshTok, ok, secErr := cx.Secrets().Get(secretYouTubeRefreshToken)
		if secErr != nil || !ok || strings.TrimSpace(refreshTok) == "" {
			cx.Post(func() { fail(settingsui.YouTubeStatusNeedsAuth, errYouTubeNotAuthorized) })
			return
		}
		clientID, clientSecret := resolveYouTubeClient(customID, customSecret)
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		tok := youtube.Token{AccessToken: accessToken}
		needRefresh := strings.TrimSpace(accessToken) == "" || (!accessExpiry.IsZero() && time.Until(accessExpiry) < time.Minute)
		if needRefresh {
			newTok, err := youtube.RefreshToken(ctx, httpClient, clientID, clientSecret, refreshTok)
			if err != nil {
				status := settingsui.YouTubeStatusConnected
				if errors.Is(err, youtube.ErrAuthExpired) {
					status = settingsui.YouTubeStatusExpired
				}
				cx.Post(func() { fail(status, err) })
				return
			}
			tok = newTok
		}
		client := &youtube.Client{AccessToken: tok.AccessToken, HTTP: httpClient}
		out := fetchYouTubeLists(ctx, client, liked, playlists)
		if errors.Is(out.err, youtube.ErrUnauthorized) {
			newTok, err := youtube.RefreshToken(ctx, httpClient, clientID, clientSecret, refreshTok)
			if err != nil {
				status := settingsui.YouTubeStatusConnected
				if errors.Is(err, youtube.ErrAuthExpired) {
					status = settingsui.YouTubeStatusExpired
				}
				cx.Post(func() { fail(status, err) })
				return
			}
			tok = newTok
			client = &youtube.Client{AccessToken: tok.AccessToken, HTTP: httpClient}
			out = fetchYouTubeLists(ctx, client, liked, playlists)
		}
		if out.err != nil {
			cx.Post(func() { fail(settingsui.YouTubeStatusConnected, out.err) })
			return
		}
		items := youtube.MapItems(out.lists, time.Now())
		if out.channel == "" {
			out.channel = channel
		}
		cx.Post(func() {
			a.applyYouTubeSyncResult(ytSyncResult{
				auto: auto, token: tok, channel: out.channel, items: items, partialErr: out.partial,
			})
		})
	}()
}

type ytFetchOutcome struct {
	lists   []youtube.FetchedList
	channel string
	err     error
	partial error
}

func fetchYouTubeLists(ctx context.Context, client *youtube.Client, liked bool, playlists []youtubePlaylistSetting) ytFetchOutcome {
	var out ytFetchOutcome
	if liked {
		title, likedID, err := client.OwnChannel(ctx)
		if err != nil {
			out.err = err
			return out
		}
		out.channel = title
		if likedID == "" {
			likedID = "LL"
		}
		items, err := client.ListPlaylistItems(ctx, likedID)
		if err != nil {
			out.err = err
			return out
		}
		out.lists = append(out.lists, youtube.FetchedList{
			Ref:   youtube.ListRef{PlaylistID: likedID, Title: youtube.LikedTitle, Liked: true},
			Items: items,
		})
	}
	for _, pl := range playlists {
		if !pl.Enabled {
			continue
		}
		items, err := client.ListPlaylistItems(ctx, pl.ID)
		if err != nil {
			if errors.Is(err, youtube.ErrUnauthorized) {
				out.err = err
				return out
			}
			if out.partial == nil {
				out.partial = err
			}
			continue
		}
		out.lists = append(out.lists, youtube.FetchedList{
			Ref:   youtube.ListRef{PlaylistID: pl.ID, Title: pl.Title},
			Items: items,
		})
	}
	return out
}

func (a *app) applyYouTubeSyncResult(res ytSyncResult) {
	v := a.ytView.Get()
	v.Busy = false
	if res.token.AccessToken != "" {
		a.ytAccessToken = res.token.AccessToken
		a.ytAccessExpiry = res.token.ExpiresAt
	}
	if res.err != nil {
		if res.status != "" {
			v.Status = res.status
		}
		v.Error = res.err.Error()
		if res.status == settingsui.YouTubeStatusExpired || errors.Is(res.err, youtube.ErrAuthExpired) {
			v.Status = settingsui.YouTubeStatusExpired
			a.ytAccessToken, a.ytAccessExpiry = "", time.Time{}
		}
		a.ytView.Set(v)
		a.setYouTubeFeedback(youtubeSyncErrorText(res.err))
		return
	}
	added := a.st.Upsert(res.items)
	a.refresh()
	v.Status = settingsui.YouTubeStatusConnected
	v.Error = ""
	if res.channel != "" {
		v.Channel = res.channel
	}
	a.ytView.Set(v)
	msg := fmt.Sprintf("YouTube 同步完成：共 %d 条，新增 %d 条。", len(res.items), added)
	if res.partialErr != nil {
		msg += " 部分列表失败：" + res.partialErr.Error()
	}
	if !res.auto || added > 0 || res.partialErr != nil {
		a.setYouTubeFeedback(msg)
	}
}

func youtubeSyncErrorText(err error) string {
	if errors.Is(err, youtube.ErrAuthExpired) {
		return "YouTube 授权已过期或已撤销，请在「设置 → YouTube」重新连接 Google 账号（已入库条目保留）。"
	}
	if errors.Is(err, errYouTubeNotAuthorized) {
		return "YouTube 未授权：请在「设置 → YouTube」连接 Google 账号。"
	}
	return "YouTube 同步失败：" + err.Error()
}

func mergeYouTubePlaylists(existing []youtubePlaylistSetting, listed []youtube.Playlist) []youtubePlaylistSetting {
	enabled := make(map[string]bool, len(existing))
	for _, p := range existing {
		enabled[p.ID] = p.Enabled
	}
	out := make([]youtubePlaylistSetting, 0, len(listed))
	for _, p := range listed {
		title := strings.TrimSpace(p.Title)
		if title == "" {
			title = p.ID
		}
		out = append(out, youtubePlaylistSetting{
			ID:      p.ID,
			Title:   title,
			Count:   p.ItemCount,
			Enabled: enabled[p.ID],
		})
	}
	return out
}

func callbackPage(title, body string) string {
	return "<!doctype html><html><head><meta charset=\"utf-8\"><title>" + html.EscapeString(title) + "</title></head>" +
		"<body style=\"font-family:-apple-system,system-ui,sans-serif;padding:40px;line-height:1.6\">" +
		"<h1 style=\"font-size:20px\">" + html.EscapeString(title) + "</h1><p>" + html.EscapeString(body) + "</p></body></html>"
}

func (a *app) youtubeSettingsView() settingsui.YouTubeView {
	v := a.ytView.Get()
	rows := make([]settingsui.YouTubePlaylistRow, 0, len(v.Playlists))
	for _, p := range v.Playlists {
		rows = append(rows, settingsui.YouTubePlaylistRow{ID: p.ID, Title: p.Title, Count: p.Count, Enabled: p.Enabled})
	}
	label, tone := v.pill()
	editing := a.ytEditingCustom.Get()
	if v.Status == settingsui.YouTubeStatusNeedsClient {
		editing = true
	}
	return settingsui.YouTubeView{
		Status:        v.Status,
		Title:         v.title(),
		RailStatus:    v.railStatus(),
		StatusText:    v.statusText(),
		PillLabel:     label,
		PillTone:      tone,
		Channel:       v.Channel,
		Liked:         v.Liked,
		Playlists:     rows,
		CanConnect:    v.canConnect(),
		Waiting:       v.waiting(),
		Connected:     v.connected(),
		Busy:          v.Busy,
		EditingCustom: editing,
		CustomSaved:   v.CustomSaved,
	}
}
