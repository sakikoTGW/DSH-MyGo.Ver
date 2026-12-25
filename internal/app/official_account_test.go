package app

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestOfficialAccountSuccessfulLoginQueuesDefaultModelInitialization(t *testing.T) {
	a := accountTestDesktop()
	// Account detail reads are unrelated to the model initializer; no project
	// Host exists yet, so the initializer must wait for that connection.
	a.account.call = func(string, string, []any, func(json.RawMessage, error)) {}
	a.acceptAccount(json.RawMessage(`{"status":"signed-out","attempt":{"id":"login","phase":"committing"}}`))
	succeeded := json.RawMessage(`{"status":"credential-stored","attempt":{"id":"login","phase":"succeeded"}}`)
	a.acceptAccount(succeeded)
	if !a.settings.modelsInitializePending {
		t.Fatal("successful login lost the official default-model initialization before the project Host connected")
	}
	a.acceptAccount(json.RawMessage(`{"status":"signed-out"}`))
	if a.settings.modelsInitializePending {
		t.Fatal("sign-out retained a previous login's default-model initialization")
	}
	a.acceptAccount(succeeded)
	a.settings.modelsInitializePending = false
	a.acceptAccount(succeeded)
	if a.settings.modelsInitializePending {
		t.Fatal("repeated succeeded account frames initialized the default model again")
	}
}

func TestAccountBalanceDisplayKeepsPlatformDecimalPrecision(t *testing.T) {
	for _, tc := range []struct{ value, want string }{
		{"0", "¥0.00"}, {"0.001", "<¥0.01"}, {"0.01", "¥0.01"},
		{"12.349", "¥12.34"}, {"-0.001", "-¥0.01"}, {"-12.345", "-¥12.35"},
		{"9007199254740993.129", "¥9,007,199,254,740,993.12"},
	} {
		if got := formatAccountBalance(tc.value, "¥"); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.value, got, tc.want)
		}
	}
}
func TestAccountStateKeepsSafeAuthorizationAttempt(t *testing.T) {
	var view accountView
	if err := json.Unmarshal([]byte(`{"status":"signed-out","links":{"usageUrl":"https://platform.deepseek.com/usage","topUpUrl":"https://platform.deepseek.com/top_up"},"attempt":{"id":"local-attempt","phase":"waiting-browser","authorizeUrl":"https://platform.deepseek.com/oauth/authorize?state=local-state","expiresAt":12345678}}`), &view); err != nil {
		t.Fatal(err)
	}
	if !accountAttemptActive(&view) || view.Attempt.AuthorizeURL == "" || view.Attempt.ID != "local-attempt" {
		t.Fatalf("authorization state missing: %+v", view)
	}
	view.Attempt.Phase = "cancelled"
	if accountAttemptActive(&view) {
		t.Fatal("cancelled authorization still waiting")
	}
	view.Attempt.Phase = "committing"
	if !accountAttemptActive(&view) {
		t.Fatal("commit must remain an active attempt")
	}
}
func TestTeamBoardTracksFullOfficialProjection(t *testing.T) {
	var meta sessionMeta
	meta.apply(json.RawMessage(`{"type":"projection-baseline","projections":{"asOfSeq":4,"values":{"agentTeam":{"members":[{"id":"lead","name":"lead","role":"lead","phase":"active"},{"id":"peer","name":"reviewer","role":"teammate","phase":"active"}],"tasks":[{"id":"task-1","revision":3,"subject":"Review implementation","description":"Check real persistence","status":"in_progress","blockedBy":[],"writeScopes":["internal/dsh"],"ownerName":"reviewer","ready":true,"writeScopeWarnings":[]}]}}}}`))
	if meta.Team == nil || len(meta.Team.Tasks) != 1 || len(meta.Team.Members) != 2 {
		t.Fatalf("roster/board missing: %+v", meta.Team)
	}
	task := meta.Team.Tasks[0]
	if task.OwnerName != "reviewer" || task.Revision != 3 || task.Status != "in_progress" || len(task.WriteScopes) != 1 {
		t.Fatalf("board data truncated: %+v", task)
	}
	meta.apply(json.RawMessage(`{"type":"projection","seq":5,"key":"agentTeam","value":{"members":[{"id":"lead","name":"lead","role":"lead","phase":"active"}],"tasks":[]}}`))
	if len(meta.Team.Tasks) != 0 || len(meta.Team.Members) != 1 {
		t.Fatal("team replacement retained deleted rows")
	}
}

// accountTestDesktop is the window-less shell the account tests drive. Its
// bridge is a fake accountCall, as desktop.adminCall's callback contract; the
// client metadata is fixed because the live locale waits for the app's main loop.
func accountTestDesktop() *desktop {
	a := &desktop{welcomeDismissed: true}
	a.account.metadata = func() map[string]any { return map[string]any{"locale": "zh-CN"} }
	return a
}

// accountTestBridge answers the account service from replies keyed by method.
func accountTestBridge(t *testing.T, a *desktop, replies map[string]func() (json.RawMessage, error)) *[]string {
	t.Helper()
	calls := []string{}
	a.account.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		calls = append(calls, service+"/"+method)
		reply, ok := replies[method]
		if !ok {
			t.Fatalf("unexpected bridge call %s/%s", service, method)
		}
		raw, err := reply()
		done(raw, err)
	}
	return &calls
}

// A1: the 设置 row carries the settings launcher's shortcut seat. The official
// AccountMenu renders settingsShortcut on that row
// (ui-settings-account/src/client/AccountMenu.tsx:70-71); the desktop profile binds
// primary+ (ui-settings-general/src/client/index.ts:220-221), which the
// Windows window shows as Ctrl+,.
func TestOfficialAccountSettingsRowShowsShortcutSeat(t *testing.T) {
	a := accountTestDesktop()
	if got := accountSettingsShortcut(a); got != "Ctrl+," {
		t.Fatalf("settings shortcut seat = %q, want %q", got, "Ctrl+,")
	}
	test := ui.NewTester(a.view, 1024, 768)
	if test.HasText(accountSettingsShortcut(a)) {
		t.Fatal("the settings shortcut shows before the account menu opens")
	}
	if err := test.Click("账号菜单"); err != nil {
		t.Fatalf("account menu trigger: %v; texts: %q", err, test.Texts())
	}
	if !test.HasText(accountSettingsShortcut(a)) {
		t.Fatalf("the 设置 row shows no shortcut; texts: %q", test.Texts())
	}
	// The account footer is the sole settings launcher; its seat lives inside
	// the "账号选项" panel: prove the shortcut sits at that panel's trailing edge
	// and on the same row band as the menu row above 意见反馈.
	panel, ok := test.Find("账号选项")
	if !ok {
		t.Fatalf("the account menu panel is missing; texts: %q", test.Texts())
	}
	shortcut, ok := test.Find(accountSettingsShortcut(a))
	if !ok {
		t.Fatalf("the shortcut label is missing; texts: %q", test.Texts())
	}
	if shortcut.X < panel.X || shortcut.X+shortcut.W > panel.X+panel.W {
		t.Fatalf("the shortcut leaves the account menu: panel %+v shortcut %+v", panel, shortcut)
	}
	// .shortcut takes margin-inline-start: auto, so its trailing edge sits on the
	// row's padding edge: the card's 4px (Menu.module.css:11) plus the signed-out
	// row's 10px (AccountMenu.module.css:26).
	if want := panel.X + panel.W - accountMenuCardPadding - accountMenuSignedOutRow.padX; math.Abs(float64(shortcut.X+shortcut.W-want)) > 1 {
		t.Fatalf("the shortcut's trailing edge = %v; want the row's padding edge %v (panel %+v shortcut %+v)",
			shortcut.X+shortcut.W, want, panel, shortcut)
	}
	feedback, ok := test.Find("意见反馈")
	if !ok {
		t.Fatalf("the 意见反馈 row is missing; texts: %q", test.Texts())
	}
	// 设置 is the row immediately above 意见反馈 on the menu's row pitch: no list
	// gap (Menu.module.css:14) and no separator between the two (AccountMenu.tsx
	// lists the three actions with no separator entry).
	rowTop := feedback.Y - accountMenuSignedOutRow.height
	if shortcut.Y < rowTop || shortcut.Y+shortcut.H > feedback.Y {
		t.Fatalf("the shortcut is not on the 设置 row above 意见反馈: feedback %+v shortcut %+v", feedback, shortcut)
	}
}

// A2: a rejected startSignIn owns the dialog's failure state, with the
// platform failure copy and a clickable 重试; retrying starts a fresh attempt.
func TestOfficialAccountStartSignInFailureAllowsRetry(t *testing.T) {
	a := accountTestDesktop()
	startCalls := 0
	replies := map[string]func() (json.RawMessage, error){
		"startSignIn": func() (json.RawMessage, error) {
			startCalls++
			if startCalls == 1 {
				return nil, fmt.Errorf("管理运行时尚未初始化。")
			}
			return json.RawMessage(`{"status":"signed-out","attempt":{"id":"attempt-2","phase":"waiting-browser"}}`), nil
		},
	}
	accountTestBridge(t, a, replies)
	a.beginSignIn()
	if !a.account.loginOpen {
		t.Fatal("a failed startSignIn closed the dialog")
	}
	dialog := a.accountLoginDialog()
	if dialog.waiting || !dialog.failed {
		t.Fatalf("a failed startSignIn stayed on 等待登录: %+v", dialog)
	}
	if dialog.title != "登录失败" || dialog.description != "操作未完成，请重试" {
		t.Fatalf("failure copy: title %q description %q", dialog.title, dialog.description)
	}
	if dialog.primary != "重试" || dialog.primaryDisabled || dialog.secondary != "取消" || dialog.secondaryDisabled {
		t.Fatalf("failure actions: %+v", dialog)
	}
	a.beginSignIn()
	if startCalls != 2 {
		t.Fatalf("重试 did not start a new attempt: %d startSignIn calls", startCalls)
	}
	dialog = a.accountLoginDialog()
	if !dialog.waiting || dialog.failed || dialog.title != "等待登录" || !dialog.primaryDisabled {
		t.Fatalf("retry did not reach the waiting state: %+v", dialog)
	}
}

// A2: a failed attempt reports the platform failure copy, and a no-response
// attempt reports the network copy instead, both with 重试 and 取消.
func TestOfficialAccountFailedAttemptShowsRetryCopy(t *testing.T) {
	for _, tc := range []struct{ name, state, want string }{
		{"platform failure", `{"status":"signed-out","attempt":{"id":"a1","phase":"failed"}}`, "操作未完成，请重试"},
		{"network failure", `{"status":"signed-out","attempt":{"id":"a1","phase":"failed","errorCode":"no-response"}}`, "操作未完成，可能是网络异常，请检查你的网络状况后重试"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := accountTestDesktop()
			a.acceptAccount(json.RawMessage(tc.state))
			dialog := a.accountLoginDialog()
			if dialog.waiting || !dialog.failed {
				t.Fatalf("failed attempt stayed on 等待登录: %+v", dialog)
			}
			if dialog.title != "登录失败" || dialog.description != tc.want {
				t.Fatalf("failure copy: title %q description %q", dialog.title, dialog.description)
			}
			if dialog.primary != "重试" || dialog.primaryDisabled {
				t.Fatalf("retry is not clickable: %+v", dialog)
			}
			if dialog.secondary != "取消" || dialog.secondaryDisabled {
				t.Fatalf("cancel is not clickable: %+v", dialog)
			}
		})
	}
}

// A2: 取消 means cancel the live attempt and close, refuse while the attempt
// commits, and close directly when the dialog only shows a failure.
func TestOfficialAccountCancelStates(t *testing.T) {
	t.Run("active attempt cancels then closes", func(t *testing.T) {
		a := accountTestDesktop()
		cancelled := ""
		a.account.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
			if service != "account" || method != "cancelSignIn" || len(args) != 1 {
				t.Fatalf("unexpected bridge call %s/%s %v", service, method, args)
			}
			cancelled, _ = args[0].(string)
			done(json.RawMessage(`{"status":"signed-out"}`), nil)
		}
		a.acceptAccount(json.RawMessage(`{"status":"signed-out","attempt":{"id":"attempt-1","phase":"waiting-browser","authorizeUrl":"https://platform.deepseek.com/oauth/authorize?state=local"}}`))
		a.account.loginOpen = true
		a.cancelSignIn(true)
		if cancelled != "attempt-1" {
			t.Fatalf("cancelSignIn got %q, want attempt-1", cancelled)
		}
		if a.account.loginOpen {
			t.Fatal("取消 left the waiting dialog open")
		}
	})
	t.Run("committing attempt refuses to cancel", func(t *testing.T) {
		a := accountTestDesktop()
		a.account.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
			t.Fatalf("cancelSignIn must not run while committing: %s", method)
		}
		a.acceptAccount(json.RawMessage(`{"status":"signed-out","attempt":{"id":"attempt-1","phase":"committing"}}`))
		a.account.loginOpen = true
		a.cancelSignIn(true)
		if !a.account.loginOpen {
			t.Fatal("取消 closed the dialog while the attempt was committing")
		}
		if a.account.busy {
			t.Fatal("a refused cancel left the dialog busy")
		}
	})
	t.Run("failure closes without a bridge call", func(t *testing.T) {
		a := accountTestDesktop()
		a.account.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
			t.Fatalf("取消 in the failure state must not call the bridge: %s", method)
		}
		a.account.loginOpen = true
		a.account.error = "管理运行时尚未初始化。"
		a.cancelSignIn(true)
		if a.account.loginOpen {
			t.Fatal("取消 left the failure dialog open")
		}
	})
}

// A2/A3: the rendered dialog replaces 等待登录 with 登录失败 and its two
// actions; the close button stays a plain labeled button, so resting on it
// draws no tooltip outside the panel. The waiting copy keeps its inline link.
func TestOfficialAccountSignInDialogFailureAndTooltip(t *testing.T) {
	const authorizeURL = "https://platform.deepseek.com/oauth/authorize?state=local"
	previousOpener := externalURLNative
	var openedURLs []string
	externalURLNative = func(target string) error {
		openedURLs = append(openedURLs, target)
		return nil
	}
	defer func() { externalURLNative = previousOpener }()
	a := accountTestDesktop()
	a.stateDir = t.TempDir()
	a.account.loaded = true
	a.account.loginOpen = true
	a.account.error = "与设置服务的连接已断开，请重试。"
	replies := map[string]func() (json.RawMessage, error){
		"startSignIn": func() (json.RawMessage, error) {
			return json.RawMessage(`{"status":"signed-out","attempt":{"id":"attempt-2","phase":"waiting-browser"}}`), nil
		},
		"cancelSignIn": func() (json.RawMessage, error) {
			return json.RawMessage(`{"status":"signed-out"}`), nil
		},
	}
	accountTestBridge(t, a, replies)
	test := ui.NewTester(a.view, 1024, 768)
	test.SetLocale("zh-CN")
	if !test.HasText("登录失败") || !test.HasText("操作未完成，请重试") {
		t.Fatalf("failure dialog copy missing; texts: %q", test.Texts())
	}
	if test.HasText("等待登录") {
		t.Fatalf("failure dialog still shows 等待登录; texts: %q", test.Texts())
	}
	if !test.HasText("重试") || !test.HasText("取消") {
		t.Fatalf("failure dialog actions missing; texts: %q", test.Texts())
	}
	// SignInDialog.tsx gives its close a glyph and an accessible name only. A
	// tooltip here would draw outside the panel's top edge, so resting on the
	// button must not add a second 关闭登录 label.
	close, ok := test.Find("关闭登录")
	if !ok {
		t.Fatalf("the dialog close button is missing; texts: %q", test.Texts())
	}
	test.Move(close.X+close.W/2, close.Y+close.H/2)
	test.Advance(2 * time.Second)
	nameShown := 0
	for _, text := range test.Texts() {
		if text == "关闭登录" {
			nameShown++
		}
	}
	if nameShown != 1 {
		t.Fatalf("the close button drew a tooltip outside the dialog: %d labels", nameShown)
	}
	// A browser that refused to open leaves the attempt waiting; the failure
	// copy takes over but the copy-link row stays, and 重试 cancels the live
	// attempt before starting the next one (SignInDialog.tsx retry).
	order := []string{}
	replies["cancelSignIn"] = func() (json.RawMessage, error) {
		order = append(order, "cancel")
		return json.RawMessage(`{"status":"signed-out"}`), nil
	}
	replies["startSignIn"] = func() (json.RawMessage, error) {
		order = append(order, "start")
		return json.RawMessage(`{"status":"signed-out","attempt":{"id":"attempt-2","phase":"waiting-browser"}}`), nil
	}
	a.acceptAccount(json.RawMessage(`{"status":"signed-out","attempt":{"id":"attempt-4","phase":"waiting-browser","authorizeUrl":"https://platform.deepseek.com/oauth/authorize?state=local"}}`))
	if len(openedURLs) != 1 || openedURLs[0] != authorizeURL {
		t.Fatalf("first authorization browser requests = %q, want [%q]", openedURLs, authorizeURL)
	}
	a.account.error = "无法自动打开浏览器，请点“复制登录链接”手动打开。"
	test.Frame()
	if !test.HasText("登录失败") || !test.HasText("操作未完成，请重试") {
		t.Fatalf("the browser failure lost the failure copy; texts: %q", test.Texts())
	}
	if !test.HasText("复制登录链接") {
		t.Fatalf("the browser failure lost the copy link; texts: %q", test.Texts())
	}
	if !test.HasText("重试") || !test.HasText("取消") {
		t.Fatalf("the browser failure lost its actions; texts: %q", test.Texts())
	}
	if err := test.Click("重试"); err != nil {
		t.Fatalf("重试: %v; texts: %q", err, test.Texts())
	}
	if len(order) != 2 || order[0] != "cancel" || order[1] != "start" {
		t.Fatalf("重试 did not cancel the live attempt first: %v", order)
	}
	if !test.HasText("等待登录") || test.HasText("登录失败") {
		t.Fatalf("重试 did not reach the waiting state; texts: %q", test.Texts())
	}
	if !test.HasText("请在浏览器中继续") {
		t.Fatalf("the waiting primary is missing; texts: %q", test.Texts())
	}
	// The waiting state keeps browserPrompt + the inline copy link.
	a.account.copied = ""
	a.acceptAccount(json.RawMessage(`{"status":"signed-out","attempt":{"id":"attempt-3","phase":"waiting-browser","authorizeUrl":"https://platform.deepseek.com/oauth/authorize?state=local"}}`))
	if len(openedURLs) != 2 || openedURLs[1] != authorizeURL {
		t.Fatalf("waiting authorization browser requests = %q, want [%q %q]", openedURLs, authorizeURL, authorizeURL)
	}
	test.Frame()
	if !test.HasText("没有自动打开新页面？") || !test.HasText("复制登录链接") {
		t.Fatalf("the waiting copy link is missing; texts: %q", test.Texts())
	}
	if err := test.Click("取消"); err != nil {
		t.Fatalf("取消: %v; texts: %q", err, test.Texts())
	}
	if a.account.loginOpen {
		t.Fatal("取消 left the waiting dialog open")
	}
}

// accountMenuOpen clicks the sidebar foot's account launcher and returns the
// tester with the card's box: the "账号选项" column is the official Menu
// primitive's list.
func accountMenuOpen(t *testing.T, a *desktop) (*ui.Tester, ui.Rect) {
	t.Helper()
	test := ui.NewTester(a.view, 1024, 768)
	if err := test.Click("账号菜单"); err != nil {
		t.Fatalf("account menu trigger: %v; texts: %q", err, test.Texts())
	}
	panel, ok := test.Find("账号选项")
	if !ok {
		t.Fatalf("the account menu panel is missing; texts: %q", test.Texts())
	}
	return test, panel
}

// accountMenuBox finds the element showing or labeled label. A menu row's label
// is the row button's accessible name, so the first box carrying a row's text is
// the row itself, not the label run inside it.
func accountMenuBox(t *testing.T, test *ui.Tester, label string) ui.Rect {
	t.Helper()
	box, ok := test.Find(label)
	if !ok {
		t.Fatalf("%q is missing; texts: %q", label, test.Texts())
	}
	return box
}

// A4: the signed-out account card is the official Menu primitive's list with the
// signed-out launcher's row override (AccountMenu.module.css:16-30): a 4px card
// inset, no row gap, and 40px rows of 14/22 at 8px/10px padding inside the
// list's 144px floor (Menu.module.css:34). ui.NewTester reports boxes only, so
// the card's paint-only numbers — the 16px radius (MenuSurface.module.css:1-4,
// base.css:21) and its prominent elevation — are pinned at the constants the
// painter reads.
func TestOfficialAccountMenuSignedOutGeometry(t *testing.T) {
	a := accountTestDesktop()
	test, panel := accountMenuOpen(t, a)
	if panel.W != accountMenuWidth {
		t.Fatalf("the card is %v wide; want the list's %v floor (Menu.module.css:34)", panel.W, accountMenuWidth)
	}
	// The sidebar foot draws its own 设置 row, so the card's rows are read from
	// the two labels only it shows; its 设置 row is the band above 意见反馈 on the
	// same pitch.
	feedback := accountMenuBox(t, test, "意见反馈")
	login := accountMenuBox(t, test, "登录")
	rows := []ui.Rect{feedback, login}
	for _, row := range rows {
		if row.H != accountMenuSignedOutRow.height {
			t.Fatalf("a signed-out row is %v high; want AccountMenu.module.css:24's %v", row.H, accountMenuSignedOutRow.height)
		}
		if row.X-panel.X != accountMenuCardPadding || row.W != panel.W-2*accountMenuCardPadding {
			t.Fatalf("a row is inset %v and %v wide in a %v card; want the list's %v inset (Menu.module.css:11)", row.X-panel.X, row.W, panel.W, accountMenuCardPadding)
		}
	}
	// The list's gap is 0 (Menu.module.css:14) and AccountMenu.tsx lists the three
	// actions without a separator, so the pitch is exactly one row.
	if pitch := login.Y - feedback.Y; pitch != accountMenuSignedOutRow.height {
		t.Fatalf("row pitch = %v; want the %v row with no gap or separator", pitch, accountMenuSignedOutRow.height)
	}
	// Three rows stacked from the card's 4px inset.
	if want := 2*accountMenuCardPadding + 3*accountMenuSignedOutRow.height; panel.H != want {
		t.Fatalf("the card is %v high; want %v (twice the %v padding plus three rows)", panel.H, want, accountMenuCardPadding)
	}
	if want := panel.Y + accountMenuCardPadding + accountMenuSignedOutRow.height; feedback.Y != want {
		t.Fatalf("the middle row starts at %v; want %v (4px inset plus one row)", feedback.Y, want)
	}
	// .shortcut .shortcutKeys is 11/16 in --dsw-alias-label-caption
	// (Menu.module.css:319-323).
	shortcut := accountMenuBox(t, test, accountSettingsShortcut(a))
	if shortcut.H != accountMenuShortcutLineHeight {
		t.Fatalf("the shortcut is %v high; want the primitive's %v line (Menu.module.css:322)", shortcut.H, accountMenuShortcutLineHeight)
	}
	if accountMenuCardRadius != 16 || accountMenuRowRadius != 12 || accountMenuCardGap != 0 || accountMenuIconSize != 14 {
		t.Fatalf("paint-only menu numbers drifted from the primitive: radius %v/%v gap %v icon %v; want 16 (base.css:21), 12 (base.css:20), 0 (Menu.module.css:14), 14 (Menu.module.css:288)",
			accountMenuCardRadius, accountMenuRowRadius, accountMenuCardGap, accountMenuIconSize)
	}
}

// A4: the signed-in card uses the primitive's plain .item rows: 34px high
// (Menu.module.css:210), 6px/8px padding and a 13/20 label (:211,216-217) on the
// same 144px card, with the signed-out override's 40px rows (AccountMenu.module.css:24)
// reserved for the signed-out card.
func TestOfficialAccountMenuSignedInGeometry(t *testing.T) {
	a := accountTestDesktop()
	a.account.call = func(service, method string, args []any, done func(json.RawMessage, error)) {}
	a.acceptAccount(json.RawMessage(`{"status":"credential-stored","links":{"usageUrl":"https://platform.deepseek.com/usage","topUpUrl":"https://platform.deepseek.com/top_up"}}`))
	test, panel := accountMenuOpen(t, a)
	if panel.W != accountMenuWidth {
		t.Fatalf("the card is %v wide; want the list's %v floor (Menu.module.css:34)", panel.W, accountMenuWidth)
	}
	// The sidebar foot draws its own 设置 row, so the card's rows are read from
	// the two labels only it shows.
	feedback := accountMenuBox(t, test, "意见反馈")
	signOut := accountMenuBox(t, test, "退出登录")
	for _, row := range []ui.Rect{feedback, signOut} {
		if row.H != accountMenuPrimitiveRow.height {
			t.Fatalf("a signed-in row is %v high; want .item's %v (Menu.module.css:210)", row.H, accountMenuPrimitiveRow.height)
		}
		if row.X-panel.X != accountMenuCardPadding || row.W != panel.W-2*accountMenuCardPadding {
			t.Fatalf("a row is inset %v and %v wide in a %v card; want the list's %v inset (Menu.module.css:11)", row.X-panel.X, row.W, panel.W, accountMenuCardPadding)
		}
	}
	if pitch := signOut.Y - feedback.Y; pitch != accountMenuPrimitiveRow.height {
		t.Fatalf("row pitch = %v; want the %v row with no gap", pitch, accountMenuPrimitiveRow.height)
	}
	if want := 2*accountMenuCardPadding + 3*accountMenuPrimitiveRow.height; panel.H != want {
		t.Fatalf("the card is %v high; want %v (twice the %v padding plus three rows)", panel.H, want, accountMenuCardPadding)
	}
}

// A4: a disabled row keeps its box but never activates, as the official
// .item:disabled does (Menu.module.css:278-282); 登录 is the signed-out card's
// disabled row while the account state loads.
func TestOfficialAccountMenuDisabledRowIgnoresClicks(t *testing.T) {
	a := accountTestDesktop()
	calls := []string{}
	a.account.loading = true
	a.account.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		calls = append(calls, service+"/"+method)
	}
	test, _ := accountMenuOpen(t, a)
	login := accountMenuBox(t, test, "登录")
	test.ClickAt(login.X+login.W/2, login.Y+login.H/2)
	if len(calls) != 0 {
		t.Fatalf("a disabled row reached the bridge: %v", calls)
	}
	if a.account.loginOpen {
		t.Fatal("a disabled 登录 row opened the sign-in dialog")
	}
	if !test.HasText("登录") {
		t.Fatalf("the disabled row disappeared; texts: %q", test.Texts())
	}
}
