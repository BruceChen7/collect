package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"collect/internal/sources/rss"
	settingsui "collect/internal/ui/settings"
)

type feedSettings struct {
	URL          string `json:"url"`
	Title        string `json:"title,omitempty"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
}

type youtubePlaylistSetting struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Count   int    `json:"count,omitempty"`
	Enabled bool   `json:"enabled"`
}

type settings struct {
	TelegramExportPath     string                   `json:"telegram_export_path"`
	TelegramAPIID          int                      `json:"telegram_api_id,omitempty"`
	TelegramSyncCursor     int                      `json:"telegram_sync_cursor,omitempty"`
	TelegramSyncSeeded     bool                     `json:"telegram_sync_seeded,omitempty"`
	Feeds                  []feedSettings           `json:"feeds,omitempty"`
	FeedsSeeded            bool                     `json:"feeds_seeded,omitempty"`
	RSSPollIntervalMinutes int                      `json:"rss_poll_interval_minutes,omitempty"`
	SyncWorkerURL          string                   `json:"sync_worker_url,omitempty"`
	YouTubeCustomClientID  string                   `json:"youtube_custom_client_id,omitempty"`
	YouTubeLikedChosen     bool                     `json:"youtube_liked_chosen,omitempty"`
	YouTubeLiked           bool                     `json:"youtube_liked,omitempty"`
	YouTubePlaylists       []youtubePlaylistSetting `json:"youtube_playlists,omitempty"`
}

func feedSettingsFromSource(f rss.Feed) feedSettings {
	return feedSettings{URL: f.URL, Title: f.Title, ETag: f.ETag, LastModified: f.LastModified}
}

func sourceFeedFromSettings(f feedSettings) rss.Feed {
	return rss.Feed{URL: f.URL, Title: f.Title, ETag: f.ETag, LastModified: f.LastModified}
}

func (a *app) reloadFeedsFromDisk() error {
	s, err := loadSettings(filepath.Join(a.cx.DataDir(), "settings.json"))
	if err != nil {
		return err
	}
	a.cfg.Feeds = append([]feedSettings(nil), s.Feeds...)
	a.cfg.FeedsSeeded = s.FeedsSeeded
	if a.feedsSig != nil {
		a.feedsSig.Set(append([]feedSettings(nil), s.Feeds...))
	}
	return nil
}

var settingsMu sync.Mutex

func updateSettingsFile(path string, mut func(*settings)) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	s, err := loadSettings(path)
	if err != nil {
		return err
	}
	mut(&s)
	return saveSettings(path, s)
}

func (a *app) updateSettings(mut func(*settings)) error {
	return updateSettingsFile(filepath.Join(a.cx.DataDir(), "settings.json"), mut)
}

func loadSettings(path string) (settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return settings{}, nil
		}
		return settings{}, err
	}
	var s settings
	if err := json.Unmarshal(data, &s); err != nil {
		return settings{}, err
	}
	return s, nil
}

func saveSettings(path string, s settings) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if _, err := f.Write(data); err != nil {
		return fail(err)
	}
	if err := f.Chmod(0o600); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func pickToken(env, secret string) string {
	if v := strings.TrimSpace(env); v != "" {
		return v
	}
	return strings.TrimSpace(secret)
}

func pickTelegramPath(env, saved string) string {
	if v := strings.TrimSpace(env); v != "" {
		return v
	}
	return strings.TrimSpace(saved)
}

func (a *app) openSettings() {
	a.syncUpdateAuto()
	a.tokenDraft.Set("")
	a.tgEditingCreds.Set(false)
	if a.compact != nil && a.compact.Get() {
		a.settingsPane.Set(settingsui.PaneOverview)
	}
	a.settingsOpen.Set(true)
	a.syncURLDraft.Set(a.cfg.SyncWorkerURL)
	a.syncKeyDraft.Set("")
	a.refreshTokenState()
	a.refreshTelegramState()
	a.refreshYouTubeState()
	a.refreshSyncState()
}

func (a *app) closeSettings() {
	a.tokenDraft.Set("")
	a.tgEditingCreds.Set(false)
	a.tgCodeDraft.Set("")
	a.tgPassDraft.Set("")
	a.rssURLDraft.Set("")
	a.rssTitleDraft.Set("")
	a.syncKeyDraft.Set("")
	a.editing.Set(false)
	a.settingsOpen.Set(false)
}

func (a *app) setFeedback(msg string) {
	a.status.Set(msg)
	a.settingsMsg.Set(msg)
	a.settingsMsgPane.Set("")
}

func (a *app) setPaneFeedback(pane, msg string) {
	a.status.Set(msg)
	a.settingsMsg.Set(msg)
	a.settingsMsgPane.Set(pane)
}

func (a *app) setRaindropFeedback(msg string) {
	a.setPaneFeedback(settingsui.PaneRaindrop, msg)
}

func (a *app) setTelegramFeedback(msg string) {
	a.setPaneFeedback(settingsui.PaneTelegram, msg)
}

func (a *app) setTelegramSyncFeedback(msg string) {
	if a.settingsMsgPane.Get() != settingsui.PaneTelegram {
		return
	}
	if !strings.HasPrefix(a.settingsMsg.Get(), "Telegram 同步完成：") {
		return
	}
	a.setPaneFeedback(settingsui.PaneTelegram, msg)
}

func (a *app) setRSSFeedFeedback(msg string) {
	a.status.Set(msg)
	a.rssFeedMsg.Set(msg)
}

func (a *app) setRSSIntervalFeedback(msg string) {
	a.status.Set(msg)
	a.rssIntervalMsg.Set(msg)
}

func parsePollInterval(text string) (int, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 || n > 10080 {
		return 0, fmt.Errorf("invalid interval %q", text)
	}
	return n, nil
}
