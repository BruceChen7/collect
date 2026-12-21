package app

import "context"

type tgStep string

const (
	tgStepIdle     tgStep = "idle"
	tgStepQR       tgStep = "qr"
	tgStepCode     tgStep = "code"
	tgStepPassword tgStep = "password"
	tgStepDone     tgStep = "done"
)

func (s tgStep) idle() bool            { return s == tgStepIdle }
func (s tgStep) waitingQR() bool       { return s == tgStepQR }
func (s tgStep) waitingCode() bool     { return s == tgStepCode }
func (s tgStep) waitingPassword() bool { return s == tgStepPassword }

type telegramAccount struct {
	sessionSaved bool
	authorized   bool
	credsSaved   bool
	apiID        int
	step         tgStep
}

func (acc telegramAccount) loggedIn() bool {
	return acc.sessionSaved || acc.authorized
}

func (acc telegramAccount) showLoginForm() bool {
	return !acc.loggedIn() || !acc.credsSaved
}

func (acc telegramAccount) stateText() string {
	if acc.loggedIn() && acc.credsSaved {
		return "已登录：同步时增量补齐 Saved Messages（打开 App 也会自动补齐一次）。"
	}
	switch {
	case acc.step.waitingQR():
		return "登录进行中：用已登录的 Telegram 扫描二维码。"
	case acc.step.waitingCode():
		return "登录进行中：等待输入 Telegram 验证码。"
	case acc.step.waitingPassword():
		return "登录进行中：等待输入两步验证密码。"
	}
	if acc.credsSaved {
		return "api 凭据已保存。填手机号开始登录，验证码会发到你的 Telegram。"
	}
	if acc.apiID > 0 {
		return "api_id 已保存，但读不到 api_hash（系统钥匙串中未找到或无法访问）；请重新填写 api_hash 并保存。"
	}
	if acc.loggedIn() {
		return "已登录会话存在，但 api_id/api_hash 不完整；请在下方补全并保存。"
	}
	return "先保存 api_id/api_hash，再用手机号登录。"
}

func (acc telegramAccount) stepStatus() string {
	switch {
	case acc.step.waitingQR():
		return "等待扫码"
	case acc.step.waitingCode():
		return "等待验证码"
	case acc.step.waitingPassword():
		return "等待两步验证"
	default:
		return ""
	}
}

func (acc telegramAccount) title() string {
	if status := acc.stepStatus(); status != "" {
		return status
	}
	if acc.sessionSaved {
		return "已登录"
	}
	return "未连接"
}

func (acc telegramAccount) railStatus() string {
	if status := acc.stepStatus(); status != "" {
		return status
	}
	if acc.sessionSaved || !acc.showLoginForm() {
		return "已登录"
	}
	return "未登录"
}

type tgOpKind string

const (
	tgOpNone   tgOpKind = ""
	tgOpLogin  tgOpKind = "login"
	tgOpLogout tgOpKind = "logout"
	tgOpSync   tgOpKind = "sync"
	tgOpDelete tgOpKind = "delete"
)

type telegramOpState struct {
	kind          tgOpKind
	cancel        context.CancelFunc
	login         *telegramLogin
	pendingLogout bool
}

func (o telegramOpState) running() bool {
	return o.cancel != nil || o.login != nil
}

func (o telegramOpState) blocks(busyTelegram bool) bool {
	return busyTelegram || o.running()
}

func (o telegramOpState) blocksThumb() bool {
	if o.login != nil {
		return true
	}
	return o.kind != tgOpNone && o.kind != tgOpSync
}

func (o *telegramOpState) begin(kind tgOpKind, cancel context.CancelFunc) {
	o.kind = kind
	o.cancel = cancel
}

func (o *telegramOpState) setLogin(login *telegramLogin) {
	o.login = login
}

func (o *telegramOpState) cancelLogin() {
	if o.login != nil {
		o.login.cancel()
	}
}

func (o *telegramOpState) finish() (runPendingLogout bool) {
	o.cancel = nil
	o.kind = tgOpNone
	o.login = nil
	if o.pendingLogout {
		o.pendingLogout = false
		return true
	}
	return false
}

type logoutAction int

const (
	logoutStart logoutAction = iota
	logoutCancelThenStart
	logoutAlreadyRunning
	logoutBlocked
)

func (o telegramOpState) planLogout() logoutAction {
	switch {
	case o.kind == tgOpLogout:
		return logoutAlreadyRunning
	case o.running():
		if o.kind == tgOpSync || o.kind == tgOpLogin {
			return logoutCancelThenStart
		}
		return logoutBlocked
	default:
		return logoutStart
	}
}

func (o *telegramOpState) requestCancelAndLogout() {
	if o.cancel != nil {
		o.cancel()
	}
	if o.login != nil && o.login.cancel != nil {
		o.login.cancel()
	}
	o.pendingLogout = true
}

type telegramCursor struct {
	value  int
	seeded bool
}

func (c telegramCursor) needsSeed() bool { return !c.seeded }

func (c telegramCursor) watermark() int { return c.value }

func (c telegramCursor) seededAt(value int) telegramCursor {
	return telegramCursor{value: value, seeded: true}
}

func (c telegramCursor) advanced(value int) telegramCursor {
	return c.seededAt(value)
}
