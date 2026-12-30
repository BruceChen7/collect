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
	"time"

	"collect/internal/sources/rss"
	settingsui "collect/internal/ui/settings"
)

type feedSettings struct {
	URL                 string    `json:"url"`
	Title               string    `json:"title,omitempty"`
	Container           string    `json:"container,omitempty"`
	ETag                string    `json:"etag,omitempty"`
	LastModified        string    `json:"last_modified,omitempty"`
	ConsecutiveFailures int       `json:"consecutive_failures,omitempty"`
	LastSyncedAt        time.Time `json:"last_synced_at,omitempty"`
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
	RSSLastSyncAt          time.Time                `json:"rss_last_sync_at,omitempty"`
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

func rssFeedAliases(feeds []feedSettings) map[string][]string {
	out := make(map[string][]string, len(feeds))
	for _, f := range feeds {
		url := strings.TrimSpace(f.URL)
		if url == "" {
			continue
		}
		aliases := out[url]
		for _, title := range []string{f.Title, f.Container} {
			if title = strings.TrimSpace(title); title != "" {
				aliases = append(aliases, title)
			}
		}
		out[url] = aliases
	}
	return out
}

func feedSubscriptionSet(feeds []feedSettings) map[string]bool {
	out := make(map[string]bool, len(feeds))
	for _, f := range feeds {
		if f.URL != "" {
			out[f.URL] = true
		}
	}
	return out
}

func (a *app) reloadFeedsFromDiskLocked() error {
	s, err := loadSettings(filepath.Join(a.cx.DataDir(), "settings.json"))
	if err != nil {
		return err
	}
	a.cfg.Feeds = append([]feedSettings(nil), s.Feeds...)
	a.cfg.FeedsSeeded = s.FeedsSeeded
	if a.feedsSig != nil {
		a.feedsSig.Set(append([]feedSettings(nil), s.Feeds...))
	}
	a.rssFeedSubs = feedSubscriptionSet(s.Feeds)
	return nil
}

func (a *app) reloadFeedsFromDisk() error {
	a.rssSubMu.Lock()
	defer a.rssSubMu.Unlock()
	return a.reloadFeedsFromDiskLocked()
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
	return writeFileAtomic0600(path, data)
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
	a.setEditing(false)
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
