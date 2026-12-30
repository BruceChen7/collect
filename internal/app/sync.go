package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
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
	a.syncRSSRefresh()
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
	rssFetchWorkers      = 4
	rssFeedTimeout       = 45 * time.Second
	rssAutoSyncFeedBatch = 50
)

func newRSSFeedHTTPClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 8
	tr.MaxIdleConnsPerHost = 4
	tr.MaxConnsPerHost = rssFetchWorkers
	tr.IdleConnTimeout = 30 * time.Second
	return &http.Client{Timeout: 30 * time.Second, Transport: tr}
}

var rssFeedHTTPClient = newRSSFeedHTTPClient()

type rssFeedResult struct {
	items     []model.Item
	validator feedValidators
	ok        bool
	err       error
}

type rssFeedOutcome struct {
	validator feedValidators
	failed    bool
}

func (o rssFeedOutcome) nextFailures(previous int) int {
	if o.failed {
		return previous + 1
	}
	return 0
}

func failedRSSFeedCount(outcomes map[string]rssFeedOutcome) int {
	failures := 0
	for _, outcome := range outcomes {
		if outcome.failed {
			failures++
		}
	}
	return failures
}

func rssPersistenceSuffix(settingsErr, reloadErr error) string {
	switch {
	case settingsErr != nil:
		return "但订阅状态未持久化：" + settingsErr.Error()
	case reloadErr != nil:
		return "但订阅列表未刷新：" + reloadErr.Error()
	default:
		return ""
	}
}

func rssPersistenceParenthetical(settingsErr, reloadErr error) string {
	var note string
	if settingsErr != nil {
		note += "（订阅状态未持久化：" + settingsErr.Error() + "）"
	}
	if reloadErr != nil {
		note += "（订阅列表未刷新：" + reloadErr.Error() + "）"
	}
	return note
}

func shouldReportRSSPoll(auto bool, settingsErr, reloadErr error, added, failures int) bool {
	return !auto || settingsErr != nil || reloadErr != nil || added > 0 || failures > 0
}

type rssIndexedResult struct {
	index int
	res   rssFeedResult
}

func fetchRSSFeedsEach(adapter *rss.RSS, snapshot []feedSettings, known func(string) bool, each func(index int, res rssFeedResult)) {
	jobs := make(chan int)
	results := make(chan rssIndexedResult)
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
				var (
					items []model.Item
					err   error
				)
				if known != nil {
					items, err = adapter.FetchIncremental(ctx, &state, known)
				} else {
					items, err = adapter.Fetch(ctx, &state)
				}
				cancel()
				res := rssFeedResult{err: err}
				if err == nil {
					res.items = items
					res.validator = feedValidators{etag: state.ETag, lastModified: state.LastModified}
					res.ok = true
				}
				results <- rssIndexedResult{index: i, res: res}
			}
		}()
	}
	go func() {
		for i := range snapshot {
			jobs <- i
		}
		close(jobs)
	}()
	go func() {
		wg.Wait()
		close(results)
	}()
	for r := range results {
		each(r.index, r.res)
	}
}

func fetchRSSFeeds(adapter *rss.RSS, snapshot []feedSettings) ([]model.Item, map[string]rssFeedOutcome, error) {
	results := make([]rssFeedResult, len(snapshot))
	fetchRSSFeedsEach(adapter, snapshot, nil, func(index int, res rssFeedResult) {
		results[index] = res
	})
	var all []model.Item
	outcomes := make(map[string]rssFeedOutcome, len(snapshot))
	var firstErr error
	for i, res := range results {
		if !res.ok {
			outcomes[snapshot[i].URL] = rssFeedOutcome{failed: true}
			if firstErr == nil {
				firstErr = res.err
			}
			continue
		}
		outcomes[snapshot[i].URL] = rssFeedOutcome{validator: res.validator}
		all = append(all, res.items...)
	}
	return all, outcomes, firstErr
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

func rssAutoSyncSnapshot(feeds []feedSettings) []feedSettings {
	if len(feeds) <= rssAutoSyncFeedBatch {
		return feeds
	}
	type indexedFeed struct {
		index int
		feed  feedSettings
	}
	ordered := make([]indexedFeed, len(feeds))
	for i, f := range feeds {
		ordered[i] = indexedFeed{index: i, feed: f}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i].feed.LastSyncedAt, ordered[j].feed.LastSyncedAt
		if !a.Equal(b) {
			return a.Before(b)
		}
		return ordered[i].index < ordered[j].index
	})
	out := make([]feedSettings, 0, rssAutoSyncFeedBatch)
	for _, o := range ordered[:rssAutoSyncFeedBatch] {
		out = append(out, o.feed)
	}
	return out
}

type rssSyncOptions struct {
	auto  bool
	batch bool
}

func (a *app) syncRSS(auto bool) {
	a.syncRSSWith(rssSyncOptions{auto: auto, batch: auto})
}

func (a *app) syncRSSRefresh() {
	a.syncRSSWith(rssSyncOptions{batch: true})
}

func (a *app) syncRSSWith(opts rssSyncOptions) {
	if opts.auto {
		if !a.canBackgroundFetch() {
			return
		}
		if !a.rssPoll.due(a.rssAutoIntervalMinutes(), time.Now()) {
			return
		}
	}
	snapshot := append([]feedSettings(nil), a.feedsSig.Get()...)
	if len(snapshot) == 0 {
		if !opts.auto {
			a.setFeedback("RSS 未同步：还没有订阅，在「设置」里添加或导入 OPML。")
		}
		return
	}
	totalFeeds := len(snapshot)
	if opts.batch {
		snapshot = rssAutoSyncSnapshot(snapshot)
	}
	if a.sourceIsBusy(model.SourceRSS) {
		if !opts.auto {
			a.setFeedback("RSS 同步已在进行中。")
		}
		return
	}
	syncStarted := time.Now()
	a.setRSSBusy(true)
	a.rssPoll.mark(syncStarted)
	if !opts.auto {
		a.setStatus("正在轮询 RSS…")
	}
	cx := a.cx
	go func() {
		adapter := &rss.RSS{HTTP: rssFeedHTTPClient}
		known := func(externalID string) bool { return a.st.HasItem(model.SourceRSS, externalID) }
		outcomes := make(map[string]rssFeedOutcome, len(snapshot))
		containers := make(map[string]string)
		var firstErr error
		fetched, kept, added := 0, 0, 0
		fetchRSSFeedsEach(adapter, snapshot, known, func(index int, res rssFeedResult) {
			url := snapshot[index].URL
			if !res.ok {
				outcomes[url] = rssFeedOutcome{failed: true}
				if firstErr == nil {
					firstErr = res.err
				}
				return
			}
			outcomes[url] = rssFeedOutcome{validator: res.validator}
			fetched += len(res.items)
			for _, it := range res.items {
				if strings.TrimSpace(it.Container) != "" {
					if feedURL := strings.TrimSpace(it.FeedURL); feedURL != "" {
						if _, ok := containers[feedURL]; !ok {
							containers[feedURL] = it.Container
						}
					}
					break
				}
			}
			keptItems, addedItems := a.commitRSSFeedItems(res.items)
			kept += keptItems
			added += addedItems
		})
		settingsErr := a.updateSettings(func(s *settings) {
			s.RSSLastSyncAt = syncStarted
			for i := range s.Feeds {
				url := s.Feeds[i].URL
				outcome, ok := outcomes[url]
				if !ok {
					continue
				}
				s.Feeds[i].LastSyncedAt = syncStarted
				s.Feeds[i].ConsecutiveFailures = outcome.nextFailures(s.Feeds[i].ConsecutiveFailures)
				if outcome.failed {
					continue
				}
				s.Feeds[i].ETag = outcome.validator.etag
				s.Feeds[i].LastModified = outcome.validator.lastModified
				if container := strings.TrimSpace(containers[url]); container != "" {
					s.Feeds[i].Container = container
				}
			}
		})
		cx.Post(func() {
			a.setRSSBusy(false)
			a.cfg.RSSLastSyncAt = syncStarted
			var reloadErr error
			if settingsErr == nil {
				reloadErr = a.reloadFeedsFromDisk()
			}
			failures := failedRSSFeedCount(outcomes)
			if fetched == 0 && failures == len(snapshot) && firstErr != nil {
				msg := "RSS 轮询失败：" + firstErr.Error() + rssPersistenceParenthetical(settingsErr, reloadErr)
				a.setFeedback(msg)
				return
			}
			a.refresh()
			a.startRSSEnrichment()
			msg := fmt.Sprintf("RSS 轮询完成：抓到 %d 条，新增 %d 条（无新内容时为 0）。", kept, added)
			if failures > 0 {
				msg += fmt.Sprintf(" 其中 %d 个订阅失败。", failures)
			}
			if len(snapshot) < totalFeeds {
				msg += fmt.Sprintf(" 本次轮转刷新 %d/%d 个订阅（优先最久未同步）。", len(snapshot), totalFeeds)
			}
			msg += rssPersistenceSuffix(settingsErr, reloadErr)
			if shouldReportRSSPoll(opts.auto, settingsErr, reloadErr, added, failures) {
				a.setFeedback(msg)
			}
		})
	}()
}

func (a *app) commitRSSFeedItems(items []model.Item) (kept, added int) {
	if len(items) == 0 {
		return 0, 0
	}
	a.rssSubMu.Lock()
	defer a.rssSubMu.Unlock()
	filtered := items[:0]
	for _, it := range items {
		if it.FeedURL == "" || a.rssFeedSubs[it.FeedURL] {
			filtered = append(filtered, it)
		}
	}
	return len(filtered), a.st.Upsert(filtered)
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
