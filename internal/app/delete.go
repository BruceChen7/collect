package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/model"
)

func (a *app) requestDeleteSelected() {
	it := a.selected.Get()
	if it == nil {
		return
	}
	cp := *it
	a.deleteCandidate.Set(&cp)
	a.deleteOpen.Set(true)
}

func (a *app) currentDeleteTarget() *model.Item {
	return a.deleteCandidate.Get()
}

func canDeleteTelegramRemote(it model.Item, loggedIn bool) bool {
	if it.Source != model.SourceTelegram || !loggedIn {
		return false
	}
	id, err := strconv.Atoi(strings.TrimSpace(it.ExternalID))
	return err == nil && id > 0
}

func telegramDeleteUnavailableReason(it model.Item, loggedIn bool) string {
	if !loggedIn {
		return "当前未登录 Telegram，只能删除本机副本；删除后无法恢复。"
	}
	return "该条目没有可删除的 Telegram 消息 ID，只能删除本机副本；删除后无法恢复。"
}

func (a *app) closeDeleteDialog() {
	a.deleteOpen.Set(false)
	a.deleteCandidate.Set(nil)
}

func (a *app) deleteAlert(title string, desc func() string, actions []ui.AlertAction) ui.AlertDialog {
	return ui.AlertDialog{
		Open: func() bool { return a.deleteOpen.Get() },
		OnOpenChange: func(open bool, _ base.Reason) {
			if !open {
				a.closeDeleteDialog()
			}
		},
		Title:           title,
		DescriptionFunc: desc,
		Actions:         actions,
		TestID:          "deleteDialog",
	}
}

func (a *app) deleteDialogNodes() []core.Node {
	cancel := ui.AlertAction{
		Text: "取消", Variant: ui.ButtonGhost, Role: core.AlertCancel, Default: true,
		TestID: "deleteCancel", OnPress: a.closeDeleteDialog,
	}
	generic := a.deleteAlert("删除条目", func() string {
		it := a.currentDeleteTarget()
		if it == nil {
			return ""
		}
		return "「" + it.Title + "」删除后将从本机移除，无法恢复。"
	}, []ui.AlertAction{
		cancel,
		{Text: "删除", Variant: ui.ButtonDanger, Role: core.AlertDestructive, TestID: "deleteConfirm",
			OnPress: a.deleteLocalSelected},
	})
	telegramChoice := a.deleteAlert("删除 Telegram 消息", func() string {
		it := a.currentDeleteTarget()
		if it == nil {
			return ""
		}
		return "「" + it.Title + "」\n是否同时从 Telegram 删除这条消息？\n仅删除本地：只移除 Collect 里的副本。\n同时删除 Telegram：会从 Telegram 服务端彻底删除，其他设备也会消失，无法恢复。"
	}, []ui.AlertAction{
		cancel,
		{Text: "仅删除本地", Variant: ui.ButtonSecondary, TestID: "deleteLocalOnly",
			OnPress: a.deleteLocalSelected},
		{Text: "同时删除 Telegram", Variant: ui.ButtonDanger, Role: core.AlertDestructive, TestID: "deleteLocalAndTelegram",
			OnPress: a.deleteRemoteSelected},
	})
	telegramLocalOnly := a.deleteAlert("删除条目", func() string {
		it := a.currentDeleteTarget()
		if it == nil {
			return ""
		}
		return "「" + it.Title + "」\n" + telegramDeleteUnavailableReason(*it, a.telegramLoggedIn())
	}, []ui.AlertAction{
		cancel,
		{Text: "删除", Variant: ui.ButtonDanger, Role: core.AlertDestructive, TestID: "deleteConfirm",
			OnPress: a.deleteLocalSelected},
	})
	target := func() (*model.Item, bool) {
		if !a.deleteOpen.Get() {
			return nil, false
		}
		it := a.currentDeleteTarget()
		return it, it != nil
	}
	return []core.Node{
		core.Show{
			When: func() bool {
				it, ok := target()
				return ok && it.Source != model.SourceTelegram
			},
			Then: func(*core.Scope) core.Node { return generic },
		},
		core.Show{
			When: func() bool {
				it, ok := target()
				return ok && it.Source == model.SourceTelegram && canDeleteTelegramRemote(*it, a.telegramLoggedIn())
			},
			Then: func(*core.Scope) core.Node { return telegramChoice },
		},
		core.Show{
			When: func() bool {
				it, ok := target()
				return ok && it.Source == model.SourceTelegram && !canDeleteTelegramRemote(*it, a.telegramLoggedIn())
			},
			Then: func(*core.Scope) core.Node { return telegramLocalOnly },
		},
	}
}

func (a *app) deleteLocalSelected() {
	it := a.currentDeleteTarget()
	a.closeDeleteDialog()
	if it == nil {
		return
	}
	if a.deleteLocalItem(*it) {
		a.setFeedback("已删除条目。")
	}
}

func (a *app) deleteRemoteSelected() {
	it := a.currentDeleteTarget()
	a.closeDeleteDialog()
	if it == nil {
		return
	}
	if !canDeleteTelegramRemote(*it, a.telegramLoggedIn()) {
		a.setFeedback("无法删除 Telegram 远程消息：登录状态已失效或消息 ID 无效；本地条目未删除。")
		return
	}
	a.startRemoteDelete(*it)
}

func (a *app) startRemoteDelete(it model.Item) {
	ctx, ok := a.beginTelegramOp(tgOpDelete)
	if !ok {
		return
	}
	a.setFeedback("正在从 Telegram 删除消息…")
	cx := a.cx
	apiID := a.cfg.TelegramAPIID
	sessionPath := a.telegramSessionPath()
	go func() {
		err := a.deleteTelegramMessage(ctx, apiID, sessionPath, it.ExternalID)
		cx.Post(func() {
			a.finishTelegramOp()
			if err != nil {
				if errors.Is(err, errTelegramNotLoggedIn) {
					a.invalidateTelegramSession()
					a.setFeedback("Telegram 登录会话已失效，未删除本地条目；请重新登录后再试。")
				} else {
					a.setFeedback("Telegram 消息删除失败：" + err.Error() + "；本地条目已保留。")
				}
				a.maybeDownloadSelectedThumb()
				a.startTelegramThumbPrefetch()
				return
			}
			if a.deleteLocalItem(it) {
				a.setFeedback("已从 Telegram 删除消息并移除本地条目。")
			} else {
				a.setFeedback("已从 Telegram 删除消息。")
			}
		})
	}()
}

func (a *app) deleteTelegramMessage(ctx context.Context, apiID int, sessionPath, externalID string) error {
	msgID, err := strconv.Atoi(strings.TrimSpace(externalID))
	if err != nil || msgID <= 0 {
		return errors.New("Telegram 消息 ID 无效")
	}
	if apiID <= 0 {
		return errors.New("api_id 未设置")
	}
	hash, err := a.telegramHash()
	if err != nil {
		return err
	}
	storage, err := a.telegramStorageAt(sessionPath, false)
	if err != nil {
		return err
	}
	return telegramDeleteMessages(ctx, apiID, hash, storage, []int{msgID})
}

func (a *app) deleteLocalItem(it model.Item) bool {
	if it.Source == model.SourceTelegram {
		if a.tgThumbKey == it.Key() {
			a.cancelTelegramThumb()
		}
		a.cancelTelegramPrefetch()
	}
	removed, ok := a.st.DeleteItem(it.Key())
	if !ok {
		return false
	}
	a.removeCachedMedia(removed)
	a.items.Set(a.st.Items())
	a.reconcileSelection()
	a.maybeDownloadSelectedThumb()
	if it.Source == model.SourceTelegram {
		a.startTelegramThumbPrefetch()
	}
	return true
}

func (a *app) removeCachedMedia(it model.Item) {
	if it.Source != model.SourceTelegram {
		return
	}
	mediaDir := filepath.Join(a.cx.DataDir(), "media")
	if len(it.Media) > 0 {
		local := strings.TrimSpace(it.Media[0].LocalPath)
		if local != "" && filepath.Dir(local) == mediaDir {
			_ = os.Remove(local)
		}
	}
	if msgID, err := strconv.Atoi(strings.TrimSpace(it.ExternalID)); err == nil && msgID > 0 {
		_ = os.Remove(telegramThumbPath(mediaDir, msgID))
	}
}
