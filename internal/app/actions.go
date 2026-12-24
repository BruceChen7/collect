package app

import (
	"github.com/nsgo-dev/nsgo/core"
)

func (a *app) refresh() {
	a.items.Set(a.st.Items())
	a.maybeDownloadSelectedThumb()
}

func (a *app) closeDetail() {
	a.selection.Set(a.selection.Get().closeDetail())
}

func (a *app) selectKey(key string) {
	if key == "" {
		return
	}
	anchor := a.listRemovalAnchor(key)
	a.selection.Set(a.selection.Get().selectKey(key))
	a.st.MarkRead(key)
	a.refresh()
	a.keepListPlaceAfterRemoval(anchor)
	a.startRSSEnrichment()
}

func (a *app) reconcileSelection() {
	if it := a.selected.Get(); it != nil {
		if it.Key() != a.selection.Get().key {
			a.selection.Set(a.selection.Get().withKey(it.Key()))
		}
		return
	}
	a.selection.Set(selectionState{})
}

func (a *app) moveSelection(delta int) {
	vis := a.filtered.Get()
	if len(vis) == 0 {
		return
	}
	cur := -1
	for i, it := range vis {
		if it.Key() == a.selection.Get().key {
			cur = i
			break
		}
	}
	nxt := cur + delta
	if cur < 0 {
		nxt = 0
	}
	if nxt < 0 {
		nxt = 0
	}
	if nxt >= len(vis) {
		nxt = len(vis) - 1
	}
	a.selectKey(vis[nxt].Key())
}

func (a *app) toggleStar() {
	key := a.selection.Get().key
	if key == "" {
		return
	}
	anchor := a.listRemovalAnchor(key)
	a.st.ToggleStar(key)
	a.refresh()
	a.keepListPlaceAfterRemoval(anchor)
}

func (a *app) openOriginal() {
	it := a.selected.Get()
	if it == nil || it.URL == "" {
		a.status.Set("这条没有原文链接（消息 / 本地文件类条目请回来源查看）。")
		return
	}
	a.cx.OpenURL(it.URL, func(opened bool) {
		if !opened {
			a.status.Set("没有能打开该链接的应用。")
		}
	})
}

func copyLinkFeedback(url string, err error) string {
	if err != nil {
		return "复制链接失败：" + err.Error()
	}
	return "已复制链接：" + url
}

func (a *app) copySelectedLink() {
	it := a.selected.Get()
	if it == nil || it.URL == "" {
		a.setFeedback("这条没有可复制的链接（消息/本地类条目请回来源查看）。")
		return
	}
	url := it.URL
	a.cx.WriteClipboardItems([]core.ClipboardItem{{
		Representations: []core.ClipboardRepresentation{{Type: "text/plain", Data: []byte(url)}},
	}}, func(err error) {
		a.setFeedback(copyLinkFeedback(url, err))
	})
}

func (a *app) setStatus(s string) { a.status.Set(s) }

type listRemovalAnchor struct {
	key        string
	index      int
	firstShown int
	tracked    bool
}

func (a *app) listRemovalAnchor(key string) listRemovalAnchor {
	anchor := listRemovalAnchor{key: key, index: -1}
	for i, it := range a.filtered.Get() {
		if it.Key() == key {
			anchor.index = i
			break
		}
	}
	if anchor.index < 0 || a.listRef == nil {
		return anchor
	}
	if pos, ok := a.listRef.ListPosition(); ok {
		anchor.firstShown, anchor.tracked = pos.Index, true
	}
	return anchor
}

func (a *app) keepListPlaceAfterRemoval(anchor listRemovalAnchor) {
	if !anchor.tracked || anchor.index != anchor.firstShown || a.listRef == nil {
		return
	}
	list := a.filtered.Get()
	for _, it := range list {
		if it.Key() == anchor.key {
			return
		}
	}
	if anchor.index < len(list) {
		a.listRef.ScrollToIndexAt(anchor.index, 0, 0, false)
	} else if len(list) > 0 {
		a.listRef.ScrollToEnd(false)
	}
}
