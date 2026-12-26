package app

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"collect/internal/sources/rss"
)

func validFeedURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (a *app) addFeed() {
	urlStr := strings.TrimSpace(a.rssURLDraft.Get())
	title := strings.TrimSpace(a.rssTitleDraft.Get())
	if urlStr == "" {
		return
	}
	if !validFeedURL(urlStr) {
		a.setRSSFeedFeedback("RSS 订阅无效：请输入 http/https 订阅地址。")
		return
	}
	for _, f := range a.feedsSig.Get() {
		if f.URL == urlStr {
			a.setRSSFeedFeedback("已订阅过：" + urlStr)
			return
		}
	}
	newFeed := feedSettings{URL: urlStr, Title: title}
	cx := a.cx
	go func() {
		added := false
		err := a.updateSettings(func(s *settings) {
			for _, f := range s.Feeds {
				if f.URL == urlStr {
					return
				}
			}
			s.Feeds = append(s.Feeds, newFeed)
			added = true
		})
		if err == nil && added {
			a.st.RecordFeedSubscribe(newFeed.URL, newFeed.Title)
		}
		cx.Post(func() {
			if err != nil {
				a.setRSSFeedFeedback("添加订阅失败：" + err.Error())
				return
			}
			if rerr := a.reloadFeedsFromDisk(); rerr != nil {
				a.setRSSFeedFeedback("添加订阅失败：" + rerr.Error())
				return
			}
			if !added {
				a.setRSSFeedFeedback("已订阅过：" + urlStr)
				return
			}
			a.rssURLDraft.Set("")
			a.rssTitleDraft.Set("")
			a.setRSSFeedFeedback("已添加订阅：" + urlStr)
		})
	}()
}

func (a *app) deleteFeed(feedURL string) {
	var feed feedSettings
	for _, f := range a.feedsSig.Get() {
		if f.URL == feedURL {
			feed = f
			break
		}
	}
	cx := a.cx
	go func() {
		removed := false
		err := a.updateSettings(func(s *settings) {
			kept := s.Feeds[:0]
			for _, f := range s.Feeds {
				if f.URL == feedURL {
					removed = true
					continue
				}
				kept = append(kept, f)
			}
			s.Feeds = kept
		})
		if err == nil && removed {
			a.rssSubMu.Lock()
			delete(a.rssFeedSubs, feedURL)
			a.rssSubMu.Unlock()
			a.st.RecordFeedUnsubscribe(feedURL)
		}
		cx.Post(func() {
			if err != nil {
				a.setRSSFeedFeedback("删除订阅失败：" + err.Error())
				return
			}
			a.rssSubMu.Lock()
			rerr := a.reloadFeedsFromDiskLocked()
			removedItems := a.st.DeleteRSSFeed(feedURL, feed.Title, feed.Container)
			a.rssSubMu.Unlock()
			if removedItems > 0 {
				a.refresh()
				a.reconcileSelection()
			}
			if rerr != nil {
				a.setRSSFeedFeedback("删除订阅失败：" + rerr.Error())
				return
			}
			a.setRSSFeedFeedback("已删除订阅：" + feedURL)
		})
	}()
}

func (a *app) importFeeds(feeds []rss.Feed) {
	cx := a.cx
	go func() {
		added := 0
		duplicate := 0
		invalid := 0
		var addedFeeds []feedSettings
		err := a.updateSettings(func(s *settings) {
			seen := make(map[string]bool, len(s.Feeds))
			for _, f := range s.Feeds {
				seen[f.URL] = true
			}
			for _, f := range feeds {
				trimmed := strings.TrimSpace(f.URL)
				if !validFeedURL(trimmed) {
					invalid++
					continue
				}
				if seen[trimmed] {
					duplicate++
					continue
				}
				seen[trimmed] = true
				f.URL = trimmed
				f.Title = strings.TrimSpace(f.Title)
				fs := feedSettingsFromSource(f)
				s.Feeds = append(s.Feeds, fs)
				addedFeeds = append(addedFeeds, fs)
				added++
			}
		})
		if err == nil {
			for _, f := range addedFeeds {
				a.st.RecordFeedSubscribe(f.URL, f.Title)
			}
		}
		cx.Post(func() {
			if err != nil {
				a.setRSSFeedFeedback("OPML 导入失败：" + err.Error())
				return
			}
			if rerr := a.reloadFeedsFromDisk(); rerr != nil {
				a.setRSSFeedFeedback("OPML 导入失败：" + rerr.Error())
				return
			}
			a.setRSSFeedFeedback(fmt.Sprintf("OPML 导入完成：新增 %d 条，重复跳过 %d 条，无效 %d 条。", added, duplicate, invalid))
		})
	}()
}

func (a *app) importOPMLBytes(data []byte) {
	cx := a.cx
	go func() {
		feeds, err := rss.ParseOPML(data)
		cx.Post(func() {
			if err != nil {
				a.setRSSFeedFeedback("OPML 导入失败：" + err.Error())
				return
			}
			a.importFeeds(feeds)
		})
	}()
}

func (a *app) importOPMLFile(path string) {
	cx := a.cx
	go func() {
		data, err := os.ReadFile(path)
		if err != nil {
			cx.Post(func() { a.setRSSFeedFeedback("OPML 导入失败：读取所选文件失败：" + err.Error()) })
			return
		}
		feeds, err := rss.ParseOPML(data)
		cx.Post(func() {
			if err != nil {
				a.setRSSFeedFeedback("OPML 导入失败：" + err.Error())
				return
			}
			a.importFeeds(feeds)
		})
	}()
}

func (a *app) pickOPML() {
	cx := a.cx
	cx.PickFiles(core.PickFilesOptions{
		Title:  "选择 OPML 文件",
		Button: "选择",
		Types:  []string{".opml", ".xml"},
	}, func(files []core.File, err error) {
		if err != nil {
			msg := "选择文件失败：" + err.Error()
			cx.Post(func() { a.setRSSFeedFeedback(msg) })
			return
		}
		if len(files) == 0 {
			return
		}
		f := files[0]
		if f.Temporary {
			rc, err := f.Open()
			if err != nil {
				msg := "OPML 导入失败：读取所选文件失败：" + err.Error()
				cx.Post(func() { a.setRSSFeedFeedback(msg) })
				return
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				msg := "OPML 导入失败：读取所选文件失败：" + err.Error()
				cx.Post(func() { a.setRSSFeedFeedback(msg) })
				return
			}
			cx.Post(func() { a.importOPMLBytes(data) })
			return
		}
		if f.Path == "" {
			msg := "OPML 导入失败：所选文件没有可读路径。"
			cx.Post(func() { a.setRSSFeedFeedback(msg) })
			return
		}
		path := f.Path
		cx.Post(func() { a.importOPMLFile(path) })
	})
}

func (a *app) saveRSSInterval() {
	text := strings.TrimSpace(a.rssIntervalDraft.Get())
	minutes, err := parsePollInterval(text)
	if err != nil {
		a.setRSSIntervalFeedback("RSS 定时轮询保存失败：间隔必须是 0 或正整数分钟。")
		return
	}
	cx := a.cx
	go func() {
		err := a.updateSettings(func(s *settings) {
			s.RSSPollIntervalMinutes = minutes
		})
		cx.Post(func() {
			if err != nil {
				a.setRSSIntervalFeedback("RSS 定时轮询保存失败：" + err.Error())
				return
			}
			a.cfg.RSSPollIntervalMinutes = minutes
			a.rssIntervalDraft.Set(strconv.Itoa(minutes))
			if minutes == 0 {
				a.setRSSIntervalFeedback("RSS 定时轮询已关闭。")
				return
			}
			a.setRSSIntervalFeedback("RSS 定时轮询已设为每 " + strconv.Itoa(minutes) + " 分钟。")
		})
	}()
}

func (a *app) exportOPML() {
	snapshot := append([]feedSettings(nil), a.feedsSig.Get()...)
	feeds := make([]rss.Feed, 0, len(snapshot))
	for _, f := range snapshot {
		feeds = append(feeds, sourceFeedFromSettings(f))
	}
	cx := a.cx
	cx.SaveFile(core.SaveOptions{Name: "collect-subscriptions.opml", MIME: "text/x-opml", Data: rss.BuildOPML(feeds)}, func(saved bool, path string, err error) {
		cx.Post(func() {
			switch {
			case err != nil:
				a.setRSSFeedFeedback("导出 OPML 失败：" + err.Error())
			case !saved:
				a.setRSSFeedFeedback("已取消导出 OPML。")
			case path != "":
				a.setRSSFeedFeedback("OPML 已导出：" + path)
			default:
				a.setRSSFeedFeedback("OPML 导出完成。")
			}
		})
	})
}

func feedSyncSeeds(feeds []feedSettings) map[string]string {
	out := make(map[string]string, len(feeds))
	for _, f := range feeds {
		if url := strings.TrimSpace(f.URL); url != "" {
			out[url] = strings.TrimSpace(f.Title)
		}
	}
	return out
}

func (a *app) reconcileSyncedFeeds() (bool, error) {
	states := a.st.SyncFeedStates()
	var removed []feedSettings
	var finalFeeds []feedSettings
	changed := false
	err := a.updateSettings(func(s *settings) {
		kept := make([]feedSettings, 0, len(s.Feeds))
		seen := make(map[string]bool, len(s.Feeds))
		for _, f := range s.Feeds {
			if st, ok := states[f.URL]; ok {
				if !st.Subscribed {
					removed = append(removed, f)
					changed = true
					continue
				}
				if st.Title != "" && st.Title != f.Title {
					f.Title = st.Title
					changed = true
				}
			}
			seen[f.URL] = true
			kept = append(kept, f)
		}
		var addURLs []string
		for url, st := range states {
			if st.Subscribed && !seen[url] {
				addURLs = append(addURLs, url)
			}
		}
		sort.Strings(addURLs)
		for _, url := range addURLs {
			kept = append(kept, feedSettings{URL: url, Title: states[url].Title})
			changed = true
		}
		s.Feeds = kept
		finalFeeds = append([]feedSettings(nil), kept...)
	})
	if err != nil {
		return false, err
	}
	a.rssSubMu.Lock()
	a.rssFeedSubs = feedSubscriptionSet(finalFeeds)
	for _, f := range removed {
		a.st.DeleteRSSFeed(f.URL, f.Title, f.Container)
	}
	a.rssSubMu.Unlock()
	return changed, nil
}
