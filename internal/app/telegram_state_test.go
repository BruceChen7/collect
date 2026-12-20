package app

import (
	"testing"
)

func TestTelegramAccountState(t *testing.T) {
	cases := []struct {
		name          string
		account       telegramAccount
		stateText     string
		title         string
		rail          string
		showLoginForm bool
		loggedIn      bool
	}{
		{
			name:          "empty",
			account:       telegramAccount{step: tgStepIdle},
			stateText:     "先保存 api_id/api_hash，再用手机号登录。",
			title:         "未连接",
			rail:          "未登录",
			showLoginForm: true,
		},
		{
			name:          "creds only",
			account:       telegramAccount{credsSaved: true, apiID: 123, step: tgStepIdle},
			stateText:     "api 凭据已保存。填手机号开始登录，验证码会发到你的 Telegram。",
			title:         "未连接",
			rail:          "未登录",
			showLoginForm: true,
		},
		{
			name:          "waiting qr",
			account:       telegramAccount{credsSaved: true, apiID: 123, step: tgStepQR},
			stateText:     "登录进行中：用已登录的 Telegram 扫描二维码。",
			title:         "等待扫码",
			rail:          "等待扫码",
			showLoginForm: true,
		},
		{
			name:          "waiting code",
			account:       telegramAccount{credsSaved: true, apiID: 123, step: tgStepCode},
			stateText:     "登录进行中：等待输入 Telegram 验证码。",
			title:         "等待验证码",
			rail:          "等待验证码",
			showLoginForm: true,
		},
		{
			name:          "waiting password",
			account:       telegramAccount{credsSaved: true, apiID: 123, step: tgStepPassword},
			stateText:     "登录进行中：等待输入两步验证密码。",
			title:         "等待两步验证",
			rail:          "等待两步验证",
			showLoginForm: true,
		},
		{
			name:          "logged in",
			account:       telegramAccount{sessionSaved: true, credsSaved: true, apiID: 123, step: tgStepIdle},
			stateText:     "已登录：同步时增量补齐 Saved Messages（打开 App 也会自动补齐一次）。",
			title:         "已登录",
			rail:          "已登录",
			showLoginForm: false,
			loggedIn:      true,
		},
		{
			name:          "logged in done step",
			account:       telegramAccount{sessionSaved: true, credsSaved: true, apiID: 123, step: tgStepDone},
			stateText:     "已登录：同步时增量补齐 Saved Messages（打开 App 也会自动补齐一次）。",
			title:         "已登录",
			rail:          "已登录",
			showLoginForm: false,
			loggedIn:      true,
		},
		{
			name:          "session without creds",
			account:       telegramAccount{sessionSaved: true, step: tgStepIdle},
			stateText:     "已登录会话存在，但 api_id/api_hash 不完整；请在下方补全并保存。",
			title:         "已登录",
			rail:          "已登录",
			showLoginForm: true,
			loggedIn:      true,
		},
		{
			name:          "api id without hash",
			account:       telegramAccount{apiID: 123, step: tgStepIdle},
			stateText:     "api_id 已保存，但读不到 api_hash（系统钥匙串中未找到或无法访问）；请重新填写 api_hash 并保存。",
			title:         "未连接",
			rail:          "未登录",
			showLoginForm: true,
		},
		{
			name:          "authorized without saved session",
			account:       telegramAccount{authorized: true, step: tgStepIdle},
			stateText:     "已登录会话存在，但 api_id/api_hash 不完整；请在下方补全并保存。",
			title:         "未连接",
			rail:          "未登录",
			showLoginForm: true,
			loggedIn:      true,
		},
		{
			name:          "authorized with creds but no saved session",
			account:       telegramAccount{authorized: true, credsSaved: true, apiID: 123, step: tgStepDone},
			stateText:     "已登录：同步时增量补齐 Saved Messages（打开 App 也会自动补齐一次）。",
			title:         "未连接",
			rail:          "已登录",
			showLoginForm: false,
			loggedIn:      true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.account.stateText(); got != tc.stateText {
				t.Fatalf("stateText = %q, want %q", got, tc.stateText)
			}
			if got := tc.account.title(); got != tc.title {
				t.Fatalf("title = %q, want %q", got, tc.title)
			}
			if got := tc.account.railStatus(); got != tc.rail {
				t.Fatalf("railStatus = %q, want %q", got, tc.rail)
			}
			if got := tc.account.showLoginForm(); got != tc.showLoginForm {
				t.Fatalf("showLoginForm = %v, want %v", got, tc.showLoginForm)
			}
			if got := tc.account.loggedIn(); got != tc.loggedIn {
				t.Fatalf("loggedIn = %v, want %v", got, tc.loggedIn)
			}
		})
	}
}

func TestTelegramOpStateBlocks(t *testing.T) {
	cases := []struct {
		name string
		op   telegramOpState
		busy bool
		want bool
	}{
		{name: "idle", op: telegramOpState{}, want: false},
		{name: "busy import", op: telegramOpState{}, busy: true, want: true},
		{name: "sync running", op: telegramOpState{kind: tgOpSync, cancel: func() {}}, want: true},
		{name: "login running", op: telegramOpState{kind: tgOpLogin, cancel: func() {}, login: &telegramLogin{}}, want: true},
		{name: "cancel only", op: telegramOpState{cancel: func() {}}, want: true},
		{name: "login only", op: telegramOpState{login: &telegramLogin{}}, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.op.blocks(tc.busy); got != tc.want {
				t.Fatalf("blocks = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTelegramOpPlanLogout(t *testing.T) {
	cases := []struct {
		name string
		op   telegramOpState
		want logoutAction
	}{
		{name: "idle", op: telegramOpState{}, want: logoutStart},
		{name: "busy import falls through to begin", op: telegramOpState{}, want: logoutStart},
		{name: "sync running", op: telegramOpState{kind: tgOpSync, cancel: func() {}}, want: logoutCancelThenStart},
		{name: "login running", op: telegramOpState{kind: tgOpLogin, cancel: func() {}, login: &telegramLogin{}}, want: logoutCancelThenStart},
		{name: "logout running", op: telegramOpState{kind: tgOpLogout, cancel: func() {}}, want: logoutAlreadyRunning},
		{name: "unknown active kind", op: telegramOpState{kind: "other", cancel: func() {}}, want: logoutBlocked},
		{name: "kind without running callbacks starts logout", op: telegramOpState{kind: tgOpSync}, want: logoutStart},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.op.planLogout(); got != tc.want {
				t.Fatalf("planLogout = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTelegramOpTransitions(t *testing.T) {
	cancelled := 0
	loginCancelled := 0
	login := &telegramLogin{cancel: func() { loginCancelled++ }}
	op := telegramOpState{}
	op.begin(tgOpLogin, func() { cancelled++ })
	op.setLogin(login)
	if !op.blocks(false) {
		t.Fatal("started op should block")
	}
	op.cancelLogin()
	if loginCancelled != 1 || cancelled != 0 {
		t.Fatalf("live cancelLogin calls = %d/%d, want 1/0", loginCancelled, cancelled)
	}
	op.requestCancelAndLogout()
	if cancelled != 1 || loginCancelled != 2 {
		t.Fatalf("cancel calls = %d/%d, want 1/2", cancelled, loginCancelled)
	}
	if !op.pendingLogout {
		t.Fatal("pendingLogout should be set")
	}
	if !op.finish() {
		t.Fatal("finish should report pending logout")
	}
	if op.blocks(false) || op.pendingLogout {
		t.Fatalf("op not cleared after finish: %+v", op)
	}
	if op.finish() {
		t.Fatal("second finish should not report pending logout")
	}
	op.cancelLogin()
	if loginCancelled != 2 {
		t.Fatalf("nil login cancel should be a no-op, got %d calls", loginCancelled)
	}
	op.begin(tgOpSync, nil)
	if op.finish() {
		t.Fatal("finish without pending logout should return false")
	}
}

func TestTelegramCursor(t *testing.T) {
	unseeded := telegramCursor{}
	if !unseeded.needsSeed() || unseeded.watermark() != 0 {
		t.Fatalf("unseeded cursor = %+v", unseeded)
	}
	seededZero := unseeded.seededAt(0)
	if seededZero.needsSeed() || seededZero.watermark() != 0 {
		t.Fatalf("seeded zero cursor = %+v", seededZero)
	}
	seededN := seededZero.advanced(42)
	if seededN.needsSeed() || seededN.watermark() != 42 {
		t.Fatalf("advanced cursor = %+v", seededN)
	}
	persisted := telegramCursor{value: 7, seeded: true}
	if persisted.needsSeed() || persisted.watermark() != 7 {
		t.Fatalf("persisted cursor = %+v", persisted)
	}
}
