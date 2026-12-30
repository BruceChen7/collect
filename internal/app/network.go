package app

const rssLaunchSyncCooldownMinutes = 15

func (a *app) meteredNetwork() bool {
	return a.cx.Env().Network().Expensive
}

func (a *app) canBackgroundFetch() bool {
	n := a.cx.Env().Network()
	return n.Online && !n.Expensive
}

func (a *app) rssAutoIntervalMinutes() int {
	if a.cfg.RSSPollIntervalMinutes > 0 {
		return a.cfg.RSSPollIntervalMinutes
	}
	return rssLaunchSyncCooldownMinutes
}

func (a *app) onBackgroundNetworkAvailable() {
	if !a.canBackgroundFetch() {
		return
	}
	if autoRSSOnLaunch {
		a.syncRSS(true)
	}
	a.startRSSEnrichment()
	a.startXPreviewEnrichment()
	if autoYouTubeSyncOnLaunch {
		a.tryAutoSyncYouTube()
	}
	a.startTelegramThumbPrefetch()
}
