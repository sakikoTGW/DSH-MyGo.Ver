package app

import (
	"context"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The onboarding surface's geometry comes from DesktopOnboarding.module.css; these
// tests pin the numbers the Go layout derives from it at the window size the desktop
// opens with (1448x838, main.go), so a later edit that drifts from the CSS fails
// here instead of in a screenshot.

const (
	onboardingTestWidth  = 1448
	onboardingTestHeight = 838
)

// newOnboardingTestView renders the surface once at the desktop's window size: the
// first build sees a window of 0x0, and the runtime lays it out and rebuilds.
func newOnboardingTestView(t *testing.T, a *desktop) *ui.Tester {
	t.Helper()
	view := ui.NewTester(a.view, onboardingTestWidth, onboardingTestHeight)
	view.Frame()
	return view
}

func newOnboardingTestDesktop(t *testing.T, step int) *desktop {
	t.Helper()
	// DSH_MYGO_ONBOARDING opens the surface for a preview, which is how these tests
	// reach it without a signed-in account and a live runtime.
	a := &desktop{ctx: context.Background(), stateDir: t.TempDir(), expanded: map[string]bool{}, onboardingPreview: true}
	a.storedOnboarding()
	a.onboardingStep = step
	return a
}

func requireRectNear(t *testing.T, name string, got ui.Rect, wantX, wantY, wantW, wantH float32) {
	t.Helper()
	const tolerance = 2
	close := func(got, want float32) bool { return math.Abs(float64(got-want)) <= tolerance }
	if !close(got.X, wantX) || !close(got.Y, wantY) || !close(got.W, wantW) || !close(got.H, wantH) {
		t.Errorf("%s at %.1f,%.1f %.1fx%.1f, want %.1f,%.1f %.1fx%.1f",
			name, got.X, got.Y, got.W, got.H, wantX, wantY, wantW, wantH)
	}
}

func onboardingButtonBounds(t *testing.T, view *ui.Tester, name string) ui.Rect {
	t.Helper()
	info, ok := view.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no button %q on the surface", name)
	}
	return info.Bounds
}

// TestOnboardingWelcomeLayout checks the welcome page's copy column and start
// action: clamp(64px, 41.667vw - 300px, 200px) from the left, 520px wide
// (DesktopOnboarding.module.css lines 73-80), a 240x44 start action 60px below the
// paragraph (lines 82-86, 312-320).
func TestOnboardingWelcomeLayout(t *testing.T) {
	a := newOnboardingTestDesktop(t, onboardingWelcomeStep)
	view := newOnboardingTestView(t, a)
	start := onboardingButtonBounds(t, view, "开始设置")
	if math.Abs(float64(start.X)-200) > 2 {
		t.Errorf("copy column left at %.1f, want clamp()'s 200px", start.X)
	}
	if start.W != 240 || start.H != 44 {
		t.Errorf("start action %.1fx%.1f, want 240x44", start.W, start.H)
	}
	// The footer appears from the credit page on (DesktopOnboarding.tsx line 115).
	if _, ok := view.AccessByRole(ui.RoleButton, "跳过"); ok {
		t.Error("the skip action showed on the welcome page")
	}
}

// TestOnboardingPurposeCards checks the purpose page: the content is min(843px, the
// page width) wide and top calc(50% - 188.5px) (lines 126-138); two 413px cards 17px
// apart, each 222px tall (lines 142, 154-156).
func TestOnboardingPurposeCards(t *testing.T) {
	a := newOnboardingTestDesktop(t, onboardingPurposeStep)
	view := newOnboardingTestView(t, a)
	const (
		contentLeft = (1448 - 843) / 2.0 // 302.5
		contentTop  = 838/2.0 - 188.5    // 230.5
		copyHeight  = 39 + 16 + 22       // h1 line, subtitle margin and line
		cardsTop    = contentTop + copyHeight + 48
		cardWidth   = (843 - 17) / 2.0 // 413
	)
	office := onboardingButtonBounds(t, view, "办公与创作")
	requireRectNear(t, "office card", office, contentLeft, cardsTop, cardWidth, 222)
	development := onboardingButtonBounds(t, view, "代码与开发")
	requireRectNear(t, "development card", development, contentLeft+cardWidth+17, cardsTop, cardWidth, 222)
	if _, ok := view.AccessByRole(ui.RoleButton, "继续"); ok {
		t.Error("the continue action showed before a purpose was chosen")
	}
	view.Click("办公与创作")
	if _, ok := view.AccessByRole(ui.RoleButton, "继续"); !ok {
		t.Error("the continue action did not appear after a choice")
	}
	if a.onboardingPurpose != "office" {
		t.Errorf("purpose = %q, want office", a.onboardingPurpose)
	}
	// Both cards are independently selectable, recorded as "both"
	// (OnboardingPurposeStep.tsx lines 19-25).
	view.Click("代码与开发")
	if a.onboardingPurpose != "both" {
		t.Errorf("purpose = %q, want both", a.onboardingPurpose)
	}
	if stored := a.storedOnboarding(); stored.Purpose != "both" {
		t.Errorf("stored purpose = %q, want both", stored.Purpose)
	}
}

// TestOnboardingProcessCards checks the process page: content at most 1130px wide
// (line 136), three 366px cards 16px apart in a 225px row (lines 141-143), each 222px
// tall; the primary action is 100px below the cards (line 231).
func TestOnboardingProcessCards(t *testing.T) {
	a := newOnboardingTestDesktop(t, onboardingProcessStep)
	view := newOnboardingTestView(t, a)
	const (
		contentLeft = (1448 - 1130) / 2.0 // 159
		contentTop  = 838/2.0 - 188.5     // 230.5
		cardWidth   = (1130 - 32) / 3.0   // 366
		cardsTop    = contentTop + 39 + 16 + 22 + 48 + 1.5
	)
	compact := onboardingButtonBounds(t, view, "聚焦结果")
	requireRectNear(t, "compact card", compact, contentLeft, cardsTop, cardWidth, 222)
	standard := onboardingButtonBounds(t, view, "关键细节")
	requireRectNear(t, "standard card", standard, contentLeft+cardWidth+16, cardsTop, cardWidth, 222)
	detailed := onboardingButtonBounds(t, view, "完整过程")
	requireRectNear(t, "detailed card", detailed, contentLeft+2*(cardWidth+16), cardsTop, cardWidth, 222)
	view.Click("完整过程")
	enter := onboardingButtonBounds(t, view, "进入应用")
	requireRectNear(t, "enter action", enter, contentLeft+(1130-240)/2, cardsTop+222+100, 240, 44)
	if a.onboardingProcessMode != "detailed" {
		t.Errorf("process = %q, want detailed", a.onboardingProcessMode)
	}
}

// TestOnboardingCreditColumns checks the credit page's two columns: 594px of artwork
// and 400px of copy, the gap clamp(32px, (100vw - 994px) / 3, 164px), the pair 5px
// above the middle (lines 104-117).
func TestOnboardingCreditColumns(t *testing.T) {
	a := newOnboardingTestDesktop(t, onboardingCreditStep)
	view := newOnboardingTestView(t, a)
	gap := float32(1448-994) / 3 // 151.33
	copyLeft := (float32(1448) - (994 + gap)) / 2 / 1
	copyLeft += 594 + gap
	// The preview stands in for the signed-in funded account the official surface
	// requires (onboarding-state.ts lines 203-207), so the funded pair shows:
	// 继续 primary, then 去充值 outline (OnboardingCreditStep.tsx lines 28-31).
	primary := onboardingButtonBounds(t, view, "继续")
	requireRectNear(t, "credit action", primary, copyLeft, primary.Y, 160, 44)
	topUp := onboardingButtonBounds(t, view, "去充值")
	requireRectNear(t, "funded top-up", topUp, copyLeft+160+24, primary.Y, 160, 44)
	if _, ok := view.AccessByRole(ui.RoleButton, "下一步"); ok {
		t.Error("the later action showed on the funded page")
	}
}

func TestOnboardingCreditActionsFitMinimumWindow(t *testing.T) {
	for _, test := range []struct {
		name, locale string
		unfunded     bool
		labels       []string
	}{
		{name: "funded Chinese", locale: "zh-CN", labels: []string{"继续", "去充值"}},
		{name: "unfunded Chinese", locale: "zh-CN", unfunded: true, labels: []string{"去充值", "下一步"}},
		{name: "funded English", locale: "en", labels: []string{"Continue", "Add credits"}},
		{name: "unfunded English", locale: "en", unfunded: true, labels: []string{"Add credits", "Next"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := newOnboardingTestDesktop(t, onboardingCreditStep)
			if test.unfunded {
				a.account.view = &accountView{Status: "credential-stored"}
				a.account.balances = &accountBalances{Status: "ready", Value: []accountWallet{{Currency: "CNY", Balance: "0"}}}
			}
			view := ui.NewTester(a.view, 520, 600)
			view.SetLocale(test.locale)
			view.Frame()
			for _, label := range test.labels {
				r := onboardingButtonBounds(t, view, label)
				if r.X < 0 || r.Y < 40 || r.W <= 0 || r.H <= 0 || r.X+r.W > 520 || r.Y+r.H > 600 {
					t.Errorf("%s action is clipped at 520x600: %+v", label, r)
				}
			}
			if test.name == "funded Chinese" {
				if output := os.Getenv("DSH_AUDIT_ONBOARDING_CREDIT_SCREENSHOT"); output != "" {
					if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
						t.Fatal(err)
					}
					file, err := os.Create(output)
					if err != nil {
						t.Fatal(err)
					}
					if err := png.Encode(file, view.Image()); err != nil {
						_ = file.Close()
						t.Fatal(err)
					}
					if err := file.Close(); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestOnboardingRechargeUsesPlatformTopUpURL(t *testing.T) {
	a := newOnboardingTestDesktop(t, onboardingCreditStep)
	a.onboardingPreview = false
	a.account.view = &accountView{}
	a.account.view.Links.UsageURL = "https://platform.deepseek.com/usage"
	a.account.view.Links.TopUpURL = "https://platform.deepseek.com/top_up?source=desktop"

	if got := a.accountTopUpURL(); got != a.account.view.Links.TopUpURL {
		t.Fatalf("top-up URL = %q, want the Platform top-up destination", got)
	}
	if !a.onboardingRechargeAvailable() {
		t.Fatal("the onboarding recharge action is disabled with a top-up URL")
	}

	a.account.view.Links.TopUpURL = ""
	if got := a.accountTopUpURL(); got != "" {
		t.Fatalf("top-up URL fell back to the usage page: %q", got)
	}
	if a.onboardingRechargeAvailable() {
		t.Fatal("the onboarding recharge action is enabled without a top-up URL")
	}
}

// TestOnboardingCreditUnfundedActions pins the other branch of the pair: no credit
// shows 去充值 first and 下一步 second, and 下一步 warns before leaving a ready but
// empty balance (OnboardingCreditStep.tsx lines 28-31; DesktopOnboarding.tsx
// lines 95-99).
func TestOnboardingCreditUnfundedActions(t *testing.T) {
	a := newOnboardingTestDesktop(t, onboardingCreditStep)
	a.account.view = &accountView{Status: "credential-stored"}
	a.account.view.Links.UsageURL = "https://example.com/usage"
	a.account.balances = &accountBalances{Status: "ready", Value: []accountWallet{{Currency: "CNY", Balance: "0"}}}
	view := newOnboardingTestView(t, a)
	gap := float32(1448-994) / 3 // 151.33
	copyLeft := (float32(1448) - (994 + gap)) / 2
	copyLeft += 594 + gap
	topUp := onboardingButtonBounds(t, view, "去充值")
	later := onboardingButtonBounds(t, view, "下一步")
	requireRectNear(t, "unfunded top-up", topUp, copyLeft, topUp.Y, 160, 44)
	requireRectNear(t, "unfunded later", later, copyLeft+160+24, topUp.Y, 160, 44)
	if _, ok := view.AccessByRole(ui.RoleButton, "继续"); ok {
		t.Error("the continue action showed without credit")
	}
	view.Click("下一步")
	if got := a.onboardingConfirmation(); got != onboardingConfirmationCredit {
		t.Fatalf("confirmation = %q, want the credit warning before continuing setup", got)
	}
	view.Click("我知道了")
	if a.onboardingStep != onboardingPurposeStep || a.welcomeDismissed {
		t.Fatalf("credit confirmation exited setup: step=%d dismissed=%v", a.onboardingStep, a.welcomeDismissed)
	}
	view.Click("代码与开发")
	view.Click("继续")
	if a.onboardingStep != onboardingProcessStep {
		t.Fatalf("development selection reached step %d, want the process page", a.onboardingStep)
	}
	view.Click("完整过程")
	enter := onboardingButtonBounds(t, view, "进入应用")
	if enter.W != 240 || enter.H != 44 {
		t.Errorf("enter action %.1fx%.1f, want the 240x44 primary action", enter.W, enter.H)
	}
	view.Click("进入应用")
	// A preview walks the four pages without spending the introduction
	// (onboardingActive's preview branch restarts at the welcome page), so the
	// stored progress stays untouched. The completion path that waits for the
	// Host's accepted settings is TestOnboardingCompletionWaitsForAcceptedPreferences.
	if got := a.readOnboardingProgress(); got.Step == "done" || got.Completion != "" {
		t.Fatalf("preview spent the introduction: %+v", got)
	}
	if a.onboardingStep != onboardingWelcomeStep {
		t.Fatalf("preview reached step %d, want the walk to restart at welcome", a.onboardingStep)
	}
}

// TestOnboardingNavigation checks the bottom band: bottom clamp(24px, 7.61vh, 70px),
// width min(calc(100% - 2 * var(--page-padding)), 1200px) (lines 235-244), the back
// action 16px/32px at weight 300 (line 247).
func TestOnboardingNavigation(t *testing.T) {
	a := newOnboardingTestDesktop(t, onboardingCreditStep)
	view := newOnboardingTestView(t, a)
	bottom := clampFloat(24, 838*0.0761, 70) // 63.77
	back := onboardingButtonBounds(t, view, "上一步")
	if math.Abs(float64(back.X)-124) > 2 {
		t.Errorf("back action left at %.1f, want the 1200px band's 124", back.X)
	}
	if want := float32(838) - bottom - 32; math.Abs(float64(back.Y-want)) > 2 {
		t.Errorf("back action top at %.1f, want %.1f", back.Y, want)
	}
	if back.H != 32 {
		t.Errorf("back action %v high, want the 32px line box", back.H)
	}
	skip := onboardingButtonBounds(t, view, "跳过")
	if math.Abs(float64(skip.X+skip.W)-(124+1200)) > 2 {
		t.Errorf("skip action right at %.1f, want the band's right edge 1324", skip.X+skip.W)
	}
}

// TestOnboardingBackAndSkip walks the corners: back returns one page, and skip
// asks for confirmation before completing the introduction
// (DesktopOnboarding.tsx lines 115-123; OnboardingConfirmation.tsx lines 21-33).
func TestOnboardingBackAndSkip(t *testing.T) {
	a := newOnboardingTestDesktop(t, onboardingPurposeStep)
	view := newOnboardingTestView(t, a)
	view.Click("上一步")
	if a.onboardingStep != onboardingCreditStep {
		t.Fatalf("back left the surface on step %d, want credit", a.onboardingStep)
	}
	// The credit skip warns about credits instead (see the test below), and its
	// close control leaves the flow where it was.
	view.Click("跳过")
	if got := a.onboardingConfirmation(); got != onboardingConfirmationCreditSkip {
		t.Fatalf("the credit page opened %q, want %q", got, onboardingConfirmationCreditSkip)
	}
	view.Click("关闭")
	if stored := *a.storedOnboarding(); stored.Step == "done" {
		t.Fatal("closing the confirmation completed the introduction")
	}
	if a.onboardingStep != onboardingCreditStep {
		t.Errorf("closing the confirmation moved to step %d", a.onboardingStep)
	}
	a.onboardingStep = onboardingPurposeStep
	a.recordOnboardingStep()
	view.Frame()
	view.Click("跳过")
	if a.onboardingStep == onboardingDone || a.welcomeDismissed {
		t.Fatal("skip completed the introduction without its confirmation")
	}
	if got := a.onboardingConfirmation(); got != onboardingConfirmationSkip {
		t.Fatalf("confirmation = %q, want %q", got, onboardingConfirmationSkip)
	}
	// The dialog's outlined action keeps the setup: nothing is recorded.
	if !view.HasText("跳过设置？") {
		t.Error("the skip confirmation did not show its title")
	}
	view.Click("继续设置")
	if got := a.onboardingConfirmation(); got != "" {
		t.Errorf("confirmation = %q after continuing the setup, want closed", got)
	}
	if a.onboardingStep != onboardingPurposeStep {
		t.Errorf("continuing the setup moved to step %d", a.onboardingStep)
	}
	if stored := *a.storedOnboarding(); stored.Step == "done" {
		t.Fatal("continuing the setup completed the introduction")
	}
	// Its filled action enters the application, which completes as skipped.
	view.Frame()
	view.Click("跳过")
	view.Click("进入应用")
	if !a.welcomeDismissed {
		t.Fatal("the confirmed skip did not dismiss the start page")
	}
	stored := *a.storedOnboarding()
	if stored.Step != "done" || stored.Completion != "skipped" || stored.Process != "standard" ||
		stored.Usage != "compact" || stored.DeveloperTools {
		t.Errorf("skipped progress = %+v, want done/standard/compact without developer tools", stored)
	}
	if got := a.onboardingConfirmation(); got != "" {
		t.Errorf("confirmation = %q after completing, want closed", got)
	}
	// A preview run keeps the surface on screen, restarting at the first page.
	if a.onboardingStep != onboardingWelcomeStep || !a.onboardingActive() {
		t.Errorf("preview left the surface on step %d", a.onboardingStep)
	}
}

// TestOnboardingCreditSkipConfirmation pins the credit page's own dialog: its skip
// warns about credits with the top-up actions instead of the setup ones
// (OnboardingConfirmation.tsx lines 21-32, DesktopOnboarding.tsx line 117).
func TestOnboardingCreditSkipConfirmation(t *testing.T) {
	a := newOnboardingTestDesktop(t, onboardingCreditStep)
	view := newOnboardingTestView(t, a)
	view.Click("跳过")
	// The credit kind answers with the understands/top-up pair, not the setup one
	// (kind 'credit-skip' takes the credit branch of the component).
	if got := a.onboardingConfirmation(); got != onboardingConfirmationCreditSkip {
		t.Fatalf("confirmation = %q, want %q", got, onboardingConfirmationCreditSkip)
	}
	if !view.HasText("暂时跳过充值？") {
		t.Error("the credit confirmation did not show its title")
	}
	if !view.HasText("我知道了") {
		t.Error("the credit confirmation did not offer the understands action")
	}
	view.Click("我知道了")
	stored := *a.storedOnboarding()
	if stored.Step != "done" || stored.Completion != "skipped" {
		t.Errorf("progress = %+v, want a skipped completion", stored)
	}
}

// TestOnboardingProgressPersists covers the restart the introduction must survive:
// the choices and the done marker reach the state directory, and a new desktop reads
// them instead of opening the surface again.
func TestOnboardingProgressPersists(t *testing.T) {
	first := newOnboardingHostTestDesktop(t, onboardingPurposeStep)
	dir := first.stateDir
	first.onboardingPurpose = "development"
	first.recordOnboardingStep()
	first.onboardingStep = onboardingProcessStep
	first.onboardingProcessMode = "detailed"
	first.recordOnboardingStep()
	first.finishOnboarding(false)
	requireOnboardingIncomplete(t, first)
	acceptOnboardingSettings(t, first, "ui-chat", `{"transcriptView":"detailed","performanceUsage":"detailed"}`)
	acceptOnboardingSettings(t, first, "ui-settings", `{"enabled":true}`)

	stored := first.readOnboardingProgress()
	if stored.Step != "done" || stored.Completion != "completed" || stored.Purpose != "development" ||
		stored.Process != "detailed" || stored.Usage != "detailed" || !stored.DeveloperTools {
		t.Fatalf("stored progress = %+v, want a completed development run", stored)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "onboarding-preferences.json")); err != nil || len(raw) == 0 {
		t.Fatalf("progress file: %v", err)
	}
	second := &desktop{ctx: context.Background(), stateDir: dir, expanded: map[string]bool{}}
	if second.onboardingActive() {
		t.Error("the second launch opened the introduction again")
	}
	if second.onboardingStep != onboardingDone {
		t.Errorf("second launch at step %d, want done", second.onboardingStep)
	}
	if second.onboardingPurpose != "development" || second.onboardingProcessMode != "detailed" {
		t.Errorf("second launch choices = %q/%q", second.onboardingPurpose, second.onboardingProcessMode)
	}
}

// TestOnboardingOfficeCompletesWithCompactProcess pins the office path: choosing
// office completes the introduction without the process page, keeping the compact
// process (DesktopOnboarding.tsx lines 100-103, onboarding-state.ts finish()).
func TestOnboardingOfficeCompletesWithCompactProcess(t *testing.T) {
	a := newOnboardingHostTestDesktop(t, onboardingPurposeStep)
	a.onboardingPurpose = "office"
	a.recordOnboardingStep()
	a.finishOnboarding(false)
	requireOnboardingIncomplete(t, a)
	acceptOnboardingSettings(t, a, "ui-chat", `{"transcriptView":"compact","performanceUsage":"compact"}`)
	acceptOnboardingSettings(t, a, "ui-settings", `{"enabled":false}`)
	stored := a.readOnboardingProgress()
	if stored.Process != "compact" || stored.Usage != "compact" || stored.DeveloperTools {
		t.Errorf("office progress = %+v, want compact without developer tools", stored)
	}
}

// TestOnboardingPreviewDoesNotPersist keeps DSH_MYGO_ONBOARDING runs from spending
// the introduction a machine has not seen yet.
func TestOnboardingPreviewDoesNotPersist(t *testing.T) {
	dir := t.TempDir()
	a := &desktop{ctx: context.Background(), stateDir: dir, expanded: map[string]bool{}, onboardingPreview: true}
	a.onboardingStep = onboardingCreditStep
	a.onboardingPurpose = "office"
	a.recordOnboardingStep()
	a.finishOnboarding(true)
	if _, err := os.Stat(filepath.Join(dir, "onboarding-preferences.json")); !os.IsNotExist(err) {
		t.Fatalf("a preview run wrote progress: %v", err)
	}
}

// TestOnboardingScreenshots writes each page as a PNG when DSH_MYGO_ONBOARDING_SHOTS
// names a directory: visual evidence beside the measured geometry, because the
// surface has no browser to screenshot.
func TestOnboardingScreenshots(t *testing.T) {
	dir := os.Getenv("DSH_MYGO_ONBOARDING_SHOTS")
	if dir == "" {
		t.Skip("set DSH_MYGO_ONBOARDING_SHOTS to a directory to write page captures")
	}
	cases := []struct {
		name string
		step int
	}{
		{"1-welcome", onboardingWelcomeStep},
		{"2-credit", onboardingCreditStep},
		{"3-purpose", onboardingPurposeStep},
		{"4-process", onboardingProcessStep},
	}
	write := func(t *testing.T, name string, a *desktop) {
		t.Helper()
		view := newOnboardingTestView(t, a)
		path := filepath.Join(dir, "onboarding-"+name+".png")
		file, err := os.Create(path)
		if err != nil {
			t.Fatalf("create %s: %v", path, err)
		}
		err = png.Encode(file, view.Image())
		file.Close()
		if err != nil {
			t.Fatalf("encode %s: %v", path, err)
		}
		t.Logf("wrote %s", path)
	}
	for _, test := range cases {
		for _, theme := range []string{"dark", "light"} {
			a := newOnboardingTestDesktop(t, test.step)
			a.settings.theme = theme
			if test.step >= onboardingPurposeStep {
				a.onboardingPurpose = "development"
				a.onboardingProcessMode = "detailed"
			}
			name := test.name
			if theme == "light" {
				name += "-light"
			}
			write(t, name, a)
		}
	}
	// The states a reader can only see: the selected cards with their file-type
	// rows and sweeping borders, the two confirmations, and the English pages.
	selected := newOnboardingTestDesktop(t, onboardingPurposeStep)
	selected.settings.theme = "dark"
	selected.onboardingPurpose = "both"
	write(t, "5-purpose-selected", selected)
	selectedLight := newOnboardingTestDesktop(t, onboardingPurposeStep)
	selectedLight.settings.theme = "light"
	selectedLight.onboardingPurpose = "office"
	write(t, "5-purpose-selected-light", selectedLight)
	skip := newOnboardingTestDesktop(t, onboardingPurposeStep)
	skip.settings.theme = "dark"
	skip.openOnboardingConfirmation(onboardingConfirmationSkip)
	write(t, "6-skip-confirmation", skip)
	skipLight := newOnboardingTestDesktop(t, onboardingPurposeStep)
	skipLight.settings.theme = "light"
	skipLight.openOnboardingConfirmation(onboardingConfirmationSkip)
	write(t, "6-skip-confirmation-light", skipLight)
	credit := newOnboardingTestDesktop(t, onboardingCreditStep)
	credit.settings.theme = "dark"
	credit.openOnboardingConfirmation(onboardingConfirmationCreditSkip)
	write(t, "7-credit-confirmation", credit)
	for _, page := range []struct {
		name string
		step int
	}{{"8-welcome-en", onboardingWelcomeStep}, {"8-credit-en", onboardingCreditStep}} {
		a := newOnboardingTestDesktop(t, page.step)
		a.settings.theme = "dark"
		view := ui.NewTester(a.view, onboardingTestWidth, onboardingTestHeight)
		view.SetLocale("en")
		view.Frame()
		path := filepath.Join(dir, "onboarding-"+page.name+".png")
		file, err := os.Create(path)
		if err != nil {
			t.Fatalf("create %s: %v", path, err)
		}
		err = png.Encode(file, view.Image())
		file.Close()
		if err != nil {
			t.Fatalf("encode %s: %v", path, err)
		}
		t.Logf("wrote %s", path)
	}
}
