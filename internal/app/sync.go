package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"collect/internal/model"
	"collect/internal/sources/raindrop"
	"collect/internal/sources/rss"
	"collect/internal/sources/telegram"
)

func (a *app) syncAll() {
	a.syncRaindrop()
	a.syncRSS(false)
	a.syncTelegram()
	if a.ytView.Get().connected() {
		a.syncYouTube(false)
	}
}

func (a *app) syncRaindrop() {
	if a.sourceIsBusy(model.SourceRaindrop) {
		return
	}
	a.setSourceBusy(model.SourceRaindrop, true)
	a.setStatus("正在同步 Raindrop…")
	cx := a.cx
	go func() {
		token, tokenErr := a.resolveRaindropToken()
		if token == "" {
			cx.Post(func() {
				a.setSourceBusy(model.SourceRaindrop, false)
				if errors.Is(tokenErr, core.ErrSecretsUnavailable) {
					a.setStatus("Raindrop 未同步：当前平台没有安全存储，请用环境变量 RAINDROP_TOKEN 启动后点同步。")
					return
				}
				a.setStatus("Raindrop 未同步：在「设置」里填 Test token 存入钥匙串，或在启动环境设置 RAINDROP_TOKEN 后点同步。")
			})
			return
		}
		items, err := (&raindrop.Raindrop{Token: token}).Sync(context.Background())
		added := 0
		if err == nil {
			added = a.st.Upsert(items)
		}
		cx.Post(func() {
			a.setSourceBusy(model.SourceRaindrop, false)
			if err != nil {
				a.setStatus("Raindrop 同步失败：" + err.Error())
				return
			}
			a.refresh()
			a.setStatus(fmt.Sprintf("Raindrop 同步完成：共 %d 条，新增 %d 条。", len(items), added))
		})
	}()
}

var defaultFeeds = []rss.Feed{
	{URL: "https://hnrss.org/frontpage", Title: "Hacker News"},
	{URL: "https://github.com/nsgo-dev/nsgo/releases.atom", Title: "NSGo Releases"},
}

type feedValidators struct {
	etag         string
	lastModified string
}

const (
	rssFetchWorkers = 8
	rssFeedTimeout  = 45 * time.Second
)

type rssFeedResult struct {
	items     []model.Item
	validator feedValidators
	ok        bool
	err       error
}

func fetchRSSFeeds(adapter *rss.RSS, snapshot []feedSettings) ([]model.Item, map[string]feedValidators, map[string]bool, error) {
	results := make([]rssFeedResult, len(snapshot))
	jobs := make(chan int, len(snapshot))
	for i := range snapshot {
		jobs <- i
	}
	close(jobs)
	workers := rssFetchWorkers
	if workers > len(snapshot) {
		workers = len(snapshot)
	}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				state := sourceFeedFromSettings(snapshot[i])
				ctx, cancel := context.WithTimeout(context.Background(), rssFeedTimeout)
				items, err := adapter.Fetch(ctx, &state)
				cancel()
				if err != nil {
					results[i].err = err
					continue
				}
				results[i].items = items
				results[i].validator = feedValidators{etag: state.ETag, lastModified: state.LastModified}
				results[i].ok = true
			}
		}()
	}
	wg.Wait()
	var all []model.Item
	validators := make(map[string]feedValidators, len(snapshot))
	failed := make(map[string]bool)
	var firstErr error
	for i, res := range results {
		if !res.ok {
			failed[snapshot[i].URL] = true
			if firstErr == nil {
				firstErr = res.err
			}
			continue
		}
		validators[snapshot[i].URL] = res.validator
		all = append(all, res.items...)
	}
	return all, validators, failed, firstErr
}

func rssPollDue(last time.Time, intervalMinutes int, now time.Time) bool {
	if intervalMinutes <= 0 {
		return false
	}
	if last.IsZero() {
		return true
	}
	return now.Sub(last) >= time.Duration(intervalMinutes)*time.Minute
}

func (a *app) rssPollLoop(done <-chan struct{}) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			a.cx.Post(func() {
				if a.rssPoll.due(a.cfg.RSSPollIntervalMinutes, time.Now()) {
					a.syncRSS(true)
				}
			})
		}
	}
}

func (a *app) setRSSBusy(on bool) {
	a.setSourceBusy(model.SourceRSS, on)
}

func (a *app) syncRSS(auto bool) {
	snapshot := append([]feedSettings(nil), a.feedsSig.Get()...)
	if len(snapshot) == 0 {
		if !auto {
			a.setFeedback("RSS 未同步：还没有订阅，在「设置」里添加或导入 OPML。")
		}
		return
	}
	if a.sourceIsBusy(model.SourceRSS) {
		if !auto {
			a.setFeedback("RSS 同步已在进行中。")
		}
		return
	}
	a.setRSSBusy(true)
	a.rssPoll.mark(time.Now())
	if !auto {
		a.setStatus("正在轮询 RSS…")
	}
	cx := a.cx
	go func() {
		adapter := &rss.RSS{HTTP: &http.Client{Timeout: 30 * time.Second}}
		all, validators, failed, firstErr := fetchRSSFeeds(adapter, snapshot)
		containers := make(map[string]string)
		for _, it := range all {
			url := strings.TrimSpace(it.FeedURL)
			if url == "" || strings.TrimSpace(it.Container) == "" {
				continue
			}
			if _, ok := containers[url]; !ok {
				containers[url] = it.Container
			}
		}
		settingsErr := a.updateSettings(func(s *settings) {
			for i := range s.Feeds {
				url := s.Feeds[i].URL
				if v, ok := validators[url]; ok {
					s.Feeds[i].ETag = v.etag
					s.Feeds[i].LastModified = v.lastModified
					if container := strings.TrimSpace(containers[url]); container != "" {
						s.Feeds[i].Container = container
					}
					s.Feeds[i].ConsecutiveFailures = 0
					continue
				}
				if failed[url] {
					s.Feeds[i].ConsecutiveFailures++
				}
			}
		})
		cx.Post(func() {
			a.setRSSBusy(false)
			persistFailed := settingsErr != nil
			var reloadErr error
			if settingsErr == nil {
				reloadErr = a.reloadFeedsFromDisk()
				persistFailed = reloadErr != nil
			} else {
				_ = a.reloadFeedsFromDisk()
			}
			failures := len(failed)
			if len(all) == 0 && failures == len(snapshot) && firstErr != nil {
				msg := "RSS 轮询失败：" + firstErr.Error()
				if settingsErr != nil {
					msg += "（订阅状态未持久化：" + settingsErr.Error() + "）"
				}
				a.setFeedback(msg)
				return
			}
			subscribed := make(map[string]bool, len(snapshot))
			for _, f := range a.feedsSig.Get() {
				subscribed[f.URL] = true
			}
			kept := all[:0]
			for _, it := range all {
				if it.FeedURL == "" || subscribed[it.FeedURL] {
					kept = append(kept, it)
				}
			}
			all = kept
			added := a.st.Upsert(all)
			a.refresh()
			a.startRSSEnrichment()
			msg := fmt.Sprintf("RSS 轮询完成：抓到 %d 条，新增 %d 条（无新内容时为 0）。", len(all), added)
			if failures > 0 {
				msg += fmt.Sprintf(" 其中 %d 个订阅失败。", failures)
			}
			if settingsErr != nil {
				msg += "但订阅状态未持久化：" + settingsErr.Error()
			} else if reloadErr != nil {
				msg += "但订阅列表未刷新：" + reloadErr.Error()
			}
			if !auto || persistFailed || added > 0 || failures > 0 {
				a.setFeedback(msg)
			}
		})
	}()
}

func (a *app) syncTelegram() {
	if a.telegramLoggedIn() {
		a.syncTelegramLive()
		return
	}
	path := pickTelegramPath(os.Getenv("COLLECT_TELEGRAM_EXPORT"), a.cfg.TelegramExportPath)
	if path == "" {
		a.setFeedback("Telegram 未同步：在「设置」里登录 Telegram 账号后点同步增量补齐 Saved Messages，或用 tdl 导出 JSON 后在设置里选择导出文件导入。")
		return
	}
	a.importTelegramFile(path, nil)
}

func (a *app) importTelegramFile(path string, onSuccess func(string)) {
	if a.tgOp.blocks(a.sourceIsBusy(model.SourceTelegram)) {
		a.setFeedback("Telegram 同步/导入已在进行中。")
		return
	}
	a.setStatus("正在导入 Telegram 导出文件…")
	a.setSourceBusy(model.SourceTelegram, true)
	cx := a.cx
	go func() {
		items, err := (telegram.TelegramImport{Path: path}).Import(context.Background())
		added := 0
		if err == nil {
			added = a.st.Upsert(items)
		}
		cx.Post(func() { a.finishTelegramImport(items, added, err, onSuccess) })
	}()
}

func (a *app) importTelegramBytes(data []byte, onSuccess func(string)) {
	if a.tgOp.blocks(a.sourceIsBusy(model.SourceTelegram)) {
		a.setFeedback("Telegram 同步/导入已在进行中。")
		return
	}
	a.setStatus("正在导入 Telegram 导出文件…")
	a.setSourceBusy(model.SourceTelegram, true)
	cx := a.cx
	go func() {
		items, err := telegram.ParseTelegramExport(data)
		added := 0
		if err == nil {
			added = a.st.Upsert(items)
		}
		cx.Post(func() { a.finishTelegramImport(items, added, err, onSuccess) })
	}()
}

func (a *app) finishTelegramImport(items []model.Item, added int, err error, onSuccess func(string)) {
	a.setSourceBusy(model.SourceTelegram, false)
	a.refreshTelegramState()
	if err != nil {
		a.setFeedback("Telegram 导入失败：" + err.Error())
		return
	}
	a.refresh()
	a.startXPreviewEnrichment()
	msg := fmt.Sprintf("Telegram 导入完成：共 %d 条，新增 %d 条。", len(items), added)
	a.setFeedback(msg)
	if onSuccess != nil {
		onSuccess(msg)
	}
}
