package app

import (
	"math/big"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// First-run onboarding (packages/client/ui-settings-account's DesktopOnboarding):
// welcome -> credit -> purpose -> process on a full-window surface, with back and
// skip in the bottom corners, card choices on the last two pages, and the skip's
// confirmation over the flow.
//
// The copy comes from ui-settings-account/src/client/locales/onboarding.ts in both
// languages it ships (official_onboarding_locale.go), and the artwork follows the
// same locale. The geometry is DesktopOnboarding.module.css of the 0.2.1 sources:
// every number below cites its rule, and the CSS clamps, viewport queries and
// transforms are reproduced in Go against the window size, because MyGo lays out in
// DIPs instead of reading a stylesheet.
const (
	onboardingWelcomeStep = iota
	onboardingCreditStep
	onboardingPurposeStep
	onboardingProcessStep
	onboardingDone
)

// onboardingPalette carries the tokens the surface draws with:
// ui-theme/src/styles/design-platform.css (alias-bg-base, label-primary,
// label-secondary, label-tertiary, border-l2, border-l4, button-primary-fill and
// -hover, label-primary-foreground) and ui-theme/src/styles/onboarding.css
// (onboarding-card-fill, onboarding-secondary-fill, checkbox-border, accent).
type onboardingPalette struct {
	background     ui.Color
	labelPrimary   ui.Color
	labelSecondary ui.Color
	labelTertiary  ui.Color
	borderL2       ui.Color
	borderL3       ui.Color
	borderL4       ui.Color
	primaryFill    ui.Color
	primaryHover   ui.Color
	primaryText    ui.Color
	secondaryFill  ui.Color
	secondaryHover ui.Color
	secondaryText  ui.Color
	cardFill       ui.Color
	accent         ui.Color
	checkboxBorder ui.Color
	layer2         ui.Color
	mask           ui.Color
	interactive    ui.Color
}

var (
	// body[data-ds-dark-theme]: bg-base rgb(21,21,23), label-primary #f9fafb,
	// label-secondary #cfd3d6, label-tertiary #adb2b8, border-l2 12% white,
	// border-l3 16% white, border-l4 20% white, brand-primary #f9fafb over
	// label-primary-foreground #0f1115, bg-layer-2 rgb(44,44,46), bg-mask-1 50%
	// black, interactive-bg-hover 8% white, onboarding card fill rgb(44,44,46) at
	// 80%, secondary fill rgb(72,73,76).
	onboardingDarkPalette = onboardingPalette{
		background:     ui.Hex("#151517"),
		labelPrimary:   ui.Hex("#f9fafb"),
		labelSecondary: ui.Hex("#cfd3d6"),
		labelTertiary:  ui.Hex("#adb2b8"),
		borderL2:       ui.RGBA(255, 255, 255, 0.12),
		borderL3:       ui.RGBA(255, 255, 255, 0.16),
		borderL4:       ui.RGBA(255, 255, 255, 0.2),
		primaryFill:    ui.Hex("#f9fafb"),
		primaryHover:   ui.Hex("#ebeef2"),
		primaryText:    ui.Hex("#0f1115"),
		secondaryFill:  ui.RGBA(72, 73, 76, 1),
		secondaryHover: ui.RGBA(88, 89, 92, 1),
		secondaryText:  ui.Hex("#f9fafb"),
		cardFill:       ui.RGBA(44, 44, 46, 0.8),
		accent:         ui.RGBA(57, 100, 254, 1),
		checkboxBorder: ui.RGBA(255, 255, 255, 0.12),
		layer2:         ui.RGBA(44, 44, 46, 1),
		mask:           ui.RGBA(0, 0, 0, 0.5),
		interactive:    ui.RGBA(255, 255, 255, 0.08),
	}
	// The light theme of the same sheet: bg-base white, label-primary #0f1115,
	// label-secondary rgb(97,102,107), label-tertiary rgb(129,133,140), border-l2
	// 10% black, border-l3 12% black, brand-primary #0f1115 over white, bg-layer-2
	// white, bg-mask-1 24% black, interactive-bg-hover rgb(38,49,72) at 6%, card
	// fill white at 80%, secondary fill white, deeper hover #43454a.
	onboardingLightPalette = onboardingPalette{
		background:     ui.Hex("#ffffff"),
		labelPrimary:   ui.Hex("#0f1115"),
		labelSecondary: ui.RGBA(97, 102, 107, 1),
		labelTertiary:  ui.RGBA(129, 133, 140, 1),
		borderL2:       ui.RGBA(0, 0, 0, 0.1),
		borderL3:       ui.RGBA(0, 0, 0, 0.12),
		borderL4:       ui.RGBA(0, 0, 0, 0.16),
		primaryFill:    ui.Hex("#0f1115"),
		primaryHover:   ui.Hex("#43454a"),
		primaryText:    ui.Hex("#ffffff"),
		secondaryFill:  ui.RGBA(255, 255, 255, 1),
		secondaryHover: ui.RGBA(241, 243, 245, 1),
		secondaryText:  ui.Hex("#0f1115"),
		cardFill:       ui.RGBA(255, 255, 255, 0.8),
		accent:         ui.RGBA(57, 100, 254, 1),
		checkboxBorder: ui.RGBA(15, 17, 21, 0.2),
		layer2:         ui.RGBA(255, 255, 255, 1),
		mask:           ui.RGBA(0, 0, 0, 0.24),
		interactive:    ui.RGBA(38, 49, 72, 0.06),
	}
)

func (a *desktop) onboardingPalette() onboardingPalette {
	if a.clientTheme() == "light" {
		return onboardingLightPalette
	}
	return onboardingDarkPalette
}

// onboardingLayout is the viewport the CSS queries read: a page fills the window,
// and the media queries switch at 1100px wide, 760px and 920px high.
type onboardingLayout struct {
	width, height float32
	narrow        bool // @media (max-width: 1100px)
	short         bool // @media (max-height: 760px)
	tall          bool // @media (min-height: 920px)
}

func (a *desktop) onboardingLayout(c *ui.Context) onboardingLayout {
	bounds := c.Root().Bounds()
	return onboardingLayout{
		width:  bounds.W,
		height: bounds.H,
		narrow: bounds.W <= 1100,
		short:  bounds.H <= 760,
		tall:   bounds.H >= 920,
	}
}

func clampFloat(low, value, high float32) float32 {
	return min(max(value, low), high)
}

// pagePadding is --page-padding: clamp(40px, 8.333vw, 120px) (line 2), pinned to
// 40px below 1100px (line 291).
func (l onboardingLayout) pagePadding() float32 {
	if l.narrow {
		return 40
	}
	return clampFloat(40, l.width*0.08333, 120)
}

// contentWidth is .content's width: min(calc(100% - 2 * var(--page-padding)), 1200px)
// (line 26).
func (l onboardingLayout) contentWidth() float32 {
	return min(l.width-2*l.pagePadding(), 1200)
}

func (a *desktop) onboardingActive() bool {
	progress := a.storedOnboarding()
	a.applyOnboardingPreferences()
	if a.onboardingPreview || os.Getenv("DSH_MYGO_FORCE_ONBOARDING") == "1" {
		// A preview always walks the four pages, whatever this machine stored.
		if a.onboardingStep >= onboardingDone {
			a.onboardingStep = onboardingWelcomeStep
		}
		return true
	}
	if a.onboardingStep < 0 || a.onboardingStep >= onboardingDone || progress.Completion != "" {
		return false
	}
	// A first-run surface: signed in, nothing opened yet, not dismissed.
	return a.client != nil && !a.launchedWithProject && a.accountSignedIn() && a.sessionID == "" && !a.welcomeDismissed
}

// onboardingView is the stage: OnboardingSurface.module.css paints the whole
// window in alias-bg-base (line 7) and centers the page, which DesktopOnboarding's
// .page fills (lines 1-10). The window's own controls stay above the stage, as
// they do in the official desktop.
// Motion of the first-run flow, from DesktopOnboarding.module.css and
// DesktopOnboarding.tsx: .page enters in 100ms ease-out (line 9), every page
// button transitions colours over 120ms (line 124), .card's border and ring fade
// over 120ms (lines 166-195), and a selected card's file glyphs enter in 200ms
// (--ds-transition-duration, index.html of the flow) staggered by 30/50/62/70ms
// (lines 217-227).
var (
	onboardingPageEnter   = ui.Animation{Duration: 100 * time.Millisecond, Ease: ui.EaseOut}
	onboardingColorChange = ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseInOut}
	onboardingIconEnter   = ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseInOut}
)

// onboardingIconDelay is .iconsEntering > svg:nth-child(n)'s animation-delay
// (lines 219-222): 0, 30, 50, 62 and 70ms.
func onboardingIconDelay(index int) time.Duration {
	delays := [...]time.Duration{0, 30, 50, 62, 70}
	if index < 0 || index >= len(delays) {
		return 0
	}
	return delays[index] * time.Millisecond
}

// onboardingMotionEnabled reports whether the flow may animate. A real window
// paints frames on a clock, so the entrance and stagger run there; a headless
// render (tester, screenshots) has no clock to advance unless a test asks for it
// with onboardingMotion, which keeps those renders deterministic.
func (a *desktop) onboardingMotionEnabled() bool {
	return a.window != nil || a.onboardingMotion
}

func (a *desktop) onboardingView(c *ui.Context) {
	a.applyOnboardingPreferences()
	// A forced preview can turn the surface on while the window is still being
	// created, when the root has no size yet: laying the page out there paints
	// the copy and the artwork unpositioned until the first resize. Wait for a
	// sized root; the window invalidates again once it has one.
	if bounds := c.Root().Bounds(); bounds.W <= 0 || bounds.H <= 0 {
		return
	}
	registerOnboardingBrandFont()
	a.ensureAccount()
	// The page fades in over 100ms when a step appears (CSS line 9); the ring and
	// glyph animations below continue past that first frame.
	if a.onboardingIconsStarted == nil {
		a.onboardingIconsStarted = map[string]bool{}
		a.onboardingEnteredStep = -1
	}
	palette := a.onboardingPalette()
	layout := a.onboardingLayout(c)
	ui.Column(c).Fill().Background(palette.background).Children(func() {
		page := ui.Box(c).Fill()
		opacity := float32(1)
		if a.onboardingMotionEnabled() {
			opacity = page.AnimateTo("enter", 1, onboardingPageEnter)
			if a.onboardingEnteredStep != a.onboardingStep {
				// A new page starts at 0 and heads for 1 on the next frame, which is
				// the CSS animation's first/painted frame.
				a.onboardingEnteredStep = a.onboardingStep
				opacity = page.AnimateTo("enter", 0, onboardingPageEnter)
			}
		}
		page.Opacity(opacity).Children(func() {
			switch a.onboardingStep {
			case onboardingWelcomeStep:
				a.onboardingWelcomePage(c, layout, palette)
			case onboardingCreditStep:
				a.onboardingCreditPage(c, layout, palette)
			case onboardingPurposeStep:
				a.onboardingPurposePage(c, layout, palette)
			case onboardingProcessStep:
				a.onboardingProcessPage(c, layout, palette)
			}
			a.onboardingNavigation(c, layout, palette)
			a.onboardingSaveStatus(c, layout, palette)
		})
		a.onboardingTitlebar(c, palette)
		a.onboardingConfirmationDialog(c, palette)
	})
}

// onboardingSaveStatus is the official status row, 12px above the page bottom.
func (a *desktop) onboardingSaveStatus(c *ui.Context, layout onboardingLayout, palette onboardingPalette) {
	if a.onboardingSaveError() == "" {
		return
	}
	width := min(float32(480), layout.contentWidth())
	ui.Row(c).Absolute().Left((layout.width - width) / 2).Top(layout.height - 44).Width(width).Height(32).
		AlignItems(ui.Center).Justify(ui.Center).Gap(8).Children(func() {
		appText(c, onboardingText(c, "onboardingSaveFailed")).FontSize(14).FixedLineHeight(22).TextColor(palette.labelPrimary)
		if onboardingDialogButton(c, palette, onboardingText(c, "onboardingRetry"), false, a.onboardingBusy()) {
			a.retryOnboarding()
		}
	})
}

// onboardingTitlebar is the window's application menu over the page: the same
// 40px shell strip without the sidebar fill, because the onboarding surface paints
// the whole window in alias-bg-base (OnboardingSurface.module.css line 7) and has
// no sidebar under the caption.
func (a *desktop) onboardingTitlebar(c *ui.Context, palette onboardingPalette) {
	ui.Overlay(c, func() { a.titleStripOn(c, palette.background) })
}

// onboardingWelcomePage: the copy sits 520 wide, vertically centered, at
// clamp(64px, 41.667vw - 300px, 200px) from the left (lines 73-80); the start
// button is 240 wide, 60px below the paragraph (lines 82-86); the illustration is
// placed by lines 88-97 and the 1331x827 artwork overflows it by -67/-40.
func (a *desktop) onboardingWelcomePage(c *ui.Context, layout onboardingLayout, palette onboardingPalette) {
	width := max(0, min(float32(520), layout.contentWidth()))
	copyLeft := clampFloat(64, layout.width*0.41667-300, 200)
	if layout.narrow {
		copyLeft = (layout.width - width) / 2
	}
	ui.Column(c).Absolute().Left(copyLeft).Top(0).
		Width(width).Height(layout.height).Justify(ui.Center).Children(func() {
		onboardingHeading(c, onboardingText(c, "onboardingWelcome"), onboardingText(c, "onboardingBrand"), "", 48, palette)
		ui.Box(c).Height(24) // .heroDescription margin: 24px 0 0 (line 60)
		onboardingCopyFont(c, appText(c, onboardingText(c, "onboardingIntroduction")).
			FontSize(16).FontWeight(300).FixedLineHeight(28).TextColor(palette.labelTertiary).Width(width))
		ui.Box(c).Height(60) // .start margin: 60px 0 0 (line 85)
		if onboardingPrimaryButton(c, palette, onboardingText(c, "onboardingStart"), 240, a.onboardingBusy()) {
			a.onboardingStep = onboardingCreditStep
			a.recordOnboardingStep()
		}
	})
	if layout.narrow {
		return // The fixed-size illustration would cover the copy and actions.
	}
	left := min(layout.width*0.41667+112.5, 712.5)
	if layout.width <= 1200 {
		left = layout.width*0.73333 - 267.5 // line 283
	}
	top := clampFloat(32, layout.height*0.31608-157.65, 133.145)
	if layout.tall {
		top = layout.height/2 - 326.855 // line 287
	}
	ui.Image(c, a.onboardingArtwork(c, "onboarding-welcome")).Absolute().
		Left(left-67).Top(top-40).Size(1331, 827).Fit(ui.Contain)
}

// onboardingCreditPage: a 594px illustration and a 400px copy column, centered
// with a gap of clamp(32px, (100vw - 994px) / 3, 164px), the pair 5px above the
// middle (lines 104-117); the two actions are 160 wide each (line 117).
func (a *desktop) onboardingCreditPage(c *ui.Context, layout onboardingLayout, palette onboardingPalette) {
	gap := clampFloat(32, (layout.width-994)/3, 164)
	available := max(0, min(layout.width-2*layout.pagePadding(), 1196))
	scale := float32(1)
	if space := available - gap; space < 994 {
		scale = max(space/994, 0)
	}
	artWidth, copyWidth := 594*scale, 400*scale
	if copyWidth < 344 { // Two 160px actions and their gap take priority over artwork.
		artWidth, copyWidth = 0, min(float32(400), available)
	}
	ui.Row(c).Absolute().Left(0).Top(-5).Width(layout.width).Height(layout.height).
		AlignItems(ui.Center).Justify(ui.Center).Gap(gap).Children(func() {
		if artWidth > 0 {
			ui.Image(c, a.onboardingArtwork(c, "onboarding-recharge")).Width(artWidth).Height(artWidth * 509 / 594).Fit(ui.Contain)
		}
		ui.Column(c).Width(copyWidth).Children(func() {
			// @media (max-width: 1100px) drops .copy h1 to 26px/40px (line 293);
			// the welcome and card pages override it (lines 297, 138).
			headingSize, headingLine := float32(28), float32(48)
			if layout.narrow {
				headingSize, headingLine = 26, 40
			}
			onboardingPlainHeading(c, onboardingText(c, "onboardingCredit"), headingSize, headingLine, palette)
			ui.Box(c).Height(24)
			onboardingCopyFont(c, appText(c, onboardingText(c, "onboardingCreditDescription")).
				FontSize(16).FontWeight(300).FixedLineHeight(28).TextColor(palette.labelTertiary).Width(copyWidth))
			ui.Box(c).Height(a.onboardingCreditActionsGap(layout))
			// OnboardingCreditStep.tsx lines 28-31: a funded account continues
			// first and offers top-up second; an unfunded one tops up first and
			// may move on second. A control that cannot act is disabled rather
			// than hidden.
			funded, canRecharge := a.onboardingCreditFunded(), a.onboardingRechargeAvailable()
			renderActions := func() {
				primaryLabel, laterLabel := "onboardingContinue", "onboardingFundedTopUp"
				if !funded {
					primaryLabel, laterLabel = "onboardingTopUp", "onboardingLater"
				}
				if onboardingPrimaryButton(c, palette, onboardingText(c, primaryLabel), 160, a.onboardingBusy() || !funded && !canRecharge) {
					if funded {
						a.onboardingStep = onboardingPurposeStep
						a.recordOnboardingStep()
					} else {
						a.openOnboardingRecharge()
					}
				}
				if onboardingSecondaryButton(c, palette, onboardingText(c, laterLabel), 160, a.onboardingBusy() || funded && !canRecharge) {
					if funded {
						a.openOnboardingRecharge()
					} else {
						a.onboardingCreditLater()
					}
				}
			}
			if copyWidth < 344 {
				// Preserve both 160px targets by stacking them before the copy column
				// becomes too narrow for the official 160px + 24px + 160px row.
				ui.Column(c).Gap(12).AlignItems(ui.Center).Children(renderActions)
			} else {
				ui.Row(c).Gap(24).Children(renderActions)
			}
		})
	})
}

// onboardingCreditActionsGap is .creditActions margin-top: 60px (line 116), 32px
// on short pages (line 279).
func (a *desktop) onboardingCreditActionsGap(layout onboardingLayout) float32 {
	if layout.short {
		return 32
	}
	return 60
}

// onboardingCreditFunded is hasOnboardingCredit(account balance)
// (onboarding-balance.ts lines 10-12): purchased or granted credit above zero,
// with a pending query counting as no credit.
//
// A forced/preview surface stands in for the signed-in account the official
// onboarding only appears for; the baseline screenshots capture that account
// funded, so a preview without balance data shows the funded pair. An explicit
// balance, as a test or a later refresh supplies, is still honoured.
func (a *desktop) onboardingCreditFunded() bool {
	if a.account.balances != nil {
		return onboardingHasCredit(a.account.balances)
	}
	return a.onboardingPersistDisabled()
}

// onboardingHasCredit checks both wallet groups for positive credit, without
// converting the decimal strings through float.
func onboardingHasCredit(balances *accountBalances) bool {
	if balances == nil || balances.Status != "ready" {
		return false
	}
	for _, wallet := range append(append([]accountWallet{}, balances.Value...), balances.BonusWallets...) {
		if amount, ok := new(big.Rat).SetString(wallet.Balance); ok && amount.Sign() > 0 {
			return true
		}
	}
	return false
}

// onboardingRechargeAvailable is canRecharge: the Host supplied a top-up page
// (DesktopOnboarding.tsx line 88). The preview baseline had one, so a preview
// keeps both actions live.
func (a *desktop) onboardingRechargeAvailable() bool {
	if a.onboardingPersistDisabled() {
		return true
	}
	return a.accountTopUpURL() != ""
}

func (a *desktop) openOnboardingRecharge() {
	if a.accountTopUpURL() != "" {
		a.openPlatformPage("top-up")
	}
}

// onboardingCreditLater is OnboardingCreditStep's onLater (DesktopOnboarding.tsx
// lines 95-99): a ready balance with no credit warns before skipping the
// top-up, because no credit means no tasks; every other case moves on.
func (a *desktop) onboardingCreditLater() {
	if balances := a.account.balances; balances != nil && balances.Status == "ready" && !onboardingHasCredit(balances) {
		a.openOnboardingConfirmation(onboardingConfirmationCredit)
		return
	}
	a.onboardingStep = onboardingPurposeStep
	a.recordOnboardingStep()
}

// onboardingPurposePage: a centered column with 48px gaps, top calc(50% - 188.5px)
// (lines 126-138), at most 843px wide (line 135); two cards, 17px apart (line
// 142); the primary action sits 100px below the cards (line 231) and appears once
// a choice exists (OnboardingPurposeStep.tsx line 34).
func (a *desktop) onboardingPurposePage(c *ui.Context, layout onboardingLayout, palette onboardingPalette) {
	width := min(layout.contentWidth(), 843)
	top := layout.height/2 - 188.5
	if layout.short {
		top = layout.height / 2
		top -= 180 // line 267
	}
	ui.Column(c).Absolute().Left((layout.width - width) / 2).Top(top).Width(width).AlignItems(ui.Center).Children(func() {
		onboardingHeading(c, onboardingText(c, "onboardingPurposePrefix"), onboardingText(c, "onboardingBrand"),
			onboardingText(c, "onboardingPurposeSuffix"), 39, palette)
		ui.Box(c).Height(16) // .subtitle margin: 16px 0 0 (line 140)
		onboardingCopyFont(c, appText(c, onboardingText(c, "onboardingPurposeDescription")).
			FontSize(16).FontWeight(300).FixedLineHeight(a.onboardingSubtitleLine(layout)).TextColor(palette.labelTertiary).TextAlign(ui.Center))
		ui.Box(c).Height(48) // gap: 48px (line 130)
		ui.Row(c).Width(width).Gap(17).AlignItems(ui.Stretch).Children(func() {
			cardWidth := (width - 17) / 2
			if a.onboardingPurposeCard(c, layout, palette, cardWidth, "office", onboardingText(c, "onboardingOffice"), onboardingText(c, "onboardingOfficeDescription")) {
				a.toggleOnboardingPurpose("office")
			}
			if a.onboardingPurposeCard(c, layout, palette, cardWidth, "development", onboardingText(c, "onboardingDevelopment"), onboardingText(c, "onboardingDevelopmentDescription")) {
				a.toggleOnboardingPurpose("development")
			}
		})
		ui.Box(c).Height(a.onboardingPrimaryActionMargin(layout))
		if a.onboardingPurpose != "" {
			if onboardingPrimaryButton(c, palette, onboardingText(c, "onboardingContinue"), min(240, width), a.onboardingBusy()) {
				// The official controller completes at office work, which keeps the
				// compact process; every other choice continues to the process page
				// (DesktopOnboarding.tsx lines 100-103).
				if a.onboardingPurpose == "office" {
					a.finishOnboarding(false)
				} else {
					a.onboardingStep = onboardingProcessStep
					a.recordOnboardingStep()
				}
			}
		}
	})
}

// toggleOnboardingPurpose mirrors the official toggle: two independently
// selectable cards, both at once recorded as "both"
// (OnboardingPurposeStep.tsx lines 19-25).
func (a *desktop) toggleOnboardingPurpose(value string) {
	if a.onboardingBusy() {
		return
	}
	office := a.onboardingPurpose == "office" || a.onboardingPurpose == "both"
	development := a.onboardingPurpose == "development" || a.onboardingPurpose == "both"
	if value == "office" {
		office = !office
	} else {
		development = !development
	}
	switch {
	case office && development:
		a.onboardingPurpose = "both"
	case office:
		a.onboardingPurpose = "office"
	case development:
		a.onboardingPurpose = "development"
	default:
		a.onboardingPurpose = ""
	}
	// A card that is no longer selected replays its glyph entrance when chosen
	// again, as the official row mounts anew.
	if a.onboardingPurpose != value && a.onboardingPurpose != "both" {
		for key := range a.onboardingIconsStarted {
			if strings.HasPrefix(key, value+"-") {
				delete(a.onboardingIconsStarted, key)
			}
		}
	}
	a.recordOnboardingStep()
}

// onboardingProcessPage: the same centered column, at most 1130px wide (line 136);
// three cards 16px apart in a 225px row with 1.5px of padding (lines 141-143), each
// 222px tall (line 154).
func (a *desktop) onboardingProcessPage(c *ui.Context, layout onboardingLayout, palette onboardingPalette) {
	width := min(layout.contentWidth(), 1130)
	top := layout.height/2 - 188.5
	if layout.short {
		top = layout.height / 2
		top -= 180
	}
	ui.Column(c).Absolute().Left((layout.width - width) / 2).Top(top).Width(width).AlignItems(ui.Center).Children(func() {
		onboardingPlainHeading(c, onboardingText(c, "onboardingProcess"), 28, 39, palette)
		ui.Box(c).Height(16)
		onboardingCopyFont(c, appText(c, onboardingText(c, "onboardingProcessDescription")).
			FontSize(16).FontWeight(300).FixedLineHeight(a.onboardingSubtitleLine(layout)).TextColor(palette.labelTertiary).TextAlign(ui.Center))
		ui.Box(c).Height(48)
		cardWidth := (width - 32) / 3
		// .processCards: min-height 225px with 1.5px of block padding (line 143),
		// neither on short pages (line 275).
		cards := ui.Box(c).Width(width)
		if !layout.short {
			cards.Height(225).PaddingY(1.5)
		}
		cards.Children(func() {
			ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Stretch).Children(func() {
				if a.onboardingProcessCard(c, layout, palette, cardWidth, "compact", onboardingText(c, "onboardingCompact"), onboardingText(c, "onboardingCompactDescription"), "onboarding-compact", 40) {
					a.selectOnboardingProcess("compact")
				}
				if a.onboardingProcessCard(c, layout, palette, cardWidth, "standard", onboardingText(c, "onboardingStandard"), onboardingText(c, "onboardingStandardDescription"), "onboarding-standard", 36) {
					a.selectOnboardingProcess("standard")
				}
				if a.onboardingProcessCard(c, layout, palette, cardWidth, "detailed", onboardingText(c, "onboardingDetailed"), onboardingText(c, "onboardingDetailedDescription"), "onboarding-detailed", 36) {
					a.selectOnboardingProcess("detailed")
				}
			})
		})
		ui.Box(c).Height(a.onboardingPrimaryActionMargin(layout))
		if a.onboardingProcessMode != "" {
			if onboardingPrimaryButton(c, palette, onboardingText(c, "onboardingEnter"), min(240, width), a.onboardingBusy()) {
				a.finishOnboarding(false)
			}
		}
	})
}

func (a *desktop) selectOnboardingProcess(value string) {
	if a.onboardingBusy() {
		return
	}
	a.onboardingProcessMode = value
	a.recordOnboardingStep()
}

// onboardingPrimaryActionMargin is .primaryAction's margin-top: 100px (line 231),
// 40px on short pages (line 277).
func (a *desktop) onboardingPrimaryActionMargin(layout onboardingLayout) float32 {
	if layout.short {
		return 40
	}
	return 100
}

// onboardingSubtitleLine is .subtitle's line-height: 22px (line 140), 21px on
// short pages (line 271).
func (a *desktop) onboardingSubtitleLine(layout onboardingLayout) float32 {
	if layout.short {
		return 21
	}
	return 22
}

// onboardingNavigation: bottom clamp(24px, 7.61vh, 70px), left half, width
// min(calc(100% - 2 * var(--page-padding)), 1200px), space-between (lines 235-244);
// the buttons are 16px/32px at weight 300 with a 17x14 back glyph 20px from its
// label (lines 247-252).
func (a *desktop) onboardingNavigation(c *ui.Context, layout onboardingLayout, palette onboardingPalette) {
	if a.onboardingStep <= onboardingWelcomeStep {
		return
	}
	width := layout.contentWidth()
	bottom := clampFloat(24, layout.height*0.0761, 70)
	ui.Row(c).Absolute().Left((layout.width - width) / 2).Top(layout.height - bottom - 32).Width(width).Height(32).
		Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
		backColor := palette.labelTertiary
		back := ui.ButtonBase(c).Row().Height(32).Padding(0).Gap(20).AlignItems(ui.Center).Label(onboardingText(c, "onboardingBack")).Disabled(a.onboardingBusy()).Cursor(ui.CursorPointer)
		if back.Hovered() {
			backColor = palette.labelPrimary // line 250
		}
		back.Children(func() {
			ui.Image(c, onboardingSVG("onboarding-back")).Size(17, 14).Fit(ui.Contain).TextColor(backColor)
			onboardingCopyFont(c, appText(c, onboardingText(c, "onboardingBack"))).FontSize(16).FontWeight(300).FixedLineHeight(32).TextColor(backColor)
		})
		if back.Clicked() {
			a.onboardingBack()
		}
		skipColor := palette.labelTertiary
		skip := ui.ButtonBase(c).Row().Height(32).Padding(0).AlignItems(ui.Center).Label(onboardingText(c, "onboardingSkip")).Disabled(a.onboardingBusy()).Cursor(ui.CursorPointer)
		if skip.Hovered() {
			skipColor = palette.labelPrimary
		}
		skip.Children(func() {
			onboardingCopyFont(c, appText(c, onboardingText(c, "onboardingSkip"))).FontSize(16).FontWeight(300).FixedLineHeight(32).TextColor(skipColor)
		})
		if skip.Clicked() {
			// The skip opens a confirmation instead of completing: the credit page
			// warns that no credits means no tasks, and the other pages ask before
			// dropping the choices (DesktopOnboarding.tsx line 117).
			if a.onboardingStep == onboardingCreditStep {
				a.openOnboardingConfirmation("credit-skip")
			} else {
				a.openOnboardingConfirmation("skip")
			}
		}
	})
}

func (a *desktop) onboardingBack() {
	if a.onboardingBusy() {
		return
	}
	switch a.onboardingStep {
	case onboardingCreditStep:
		a.onboardingStep = onboardingWelcomeStep
	case onboardingPurposeStep:
		a.onboardingStep = onboardingCreditStep
	case onboardingProcessStep:
		a.onboardingStep = onboardingPurposeStep
	}
	a.recordOnboardingStep()
}

// onboardingHeading draws a page's h1: 28px lines, weight 300 copy and the product
// name in the brand family at weight 500 (lines 30-48); the card pages use 39px
// lines (line 138). The CSS separates the runs with spaces; MyGo drops a trailing
// space at the end of a run, so the space is a 0.25em gap (7px at 28px) instead.
func onboardingHeading(c *ui.Context, prefix, brand, suffix string, lineHeight float32, palette onboardingPalette) {
	ui.Row(c).AlignItems(ui.Center).GapX(7).Children(func() {
		if prefix != "" {
			onboardingCopyFont(c, appText(c, prefix)).FontSize(28).FontWeight(300).FixedLineHeight(lineHeight).TextColor(palette.labelPrimary)
		}
		appText(c, brand).FontSize(28).FontWeight(500).FixedLineHeight(lineHeight).Font(onboardingBrandFamily).TextColor(palette.labelPrimary)
		if suffix != "" {
			onboardingCopyFont(c, appText(c, suffix)).FontSize(28).FontWeight(300).FixedLineHeight(lineHeight).TextColor(palette.labelPrimary)
		}
	})
}

// onboardingPlainHeading draws an h1 with no product name in it: the page's size at
// weight 300 on the .copy h1 line box (lines 30-36).
func onboardingPlainHeading(c *ui.Context, text string, size, lineHeight float32, palette onboardingPalette) {
	onboardingCopyFont(c, appText(c, text)).FontSize(size).FontWeight(300).FixedLineHeight(lineHeight).TextColor(palette.labelPrimary)
}

// onboardingPrimaryButton is .page .action at variant primary: 44px tall, radius
// 12, 0/24 padding, 14/22 at weight 500 (lines 312-320). A disabled action keeps
// its label and size and takes no clicks, as the component's Button does.
func onboardingPrimaryButton(c *ui.Context, palette onboardingPalette, label string, width float32, disabled bool) bool {
	button := ui.ButtonBase(c).Row().Height(44).Width(width).Padding(0, 24).Radius(12).Center().
		TextColor(palette.primaryText).Label(label).
		Disabled(disabled).Cursor(ui.CursorPointer)
	// CSS line 124 transitions background-color and opacity over 120ms, so hover
	// and a disabled state fade instead of switching.
	fill := palette.primaryFill
	if button.Hovered() && !disabled {
		fill = palette.primaryHover
	}
	button.Background(button.AnimateColor("fill", fill, onboardingColorChange))
	button.Opacity(button.AnimateTo("opacity", onboardingDisabledOpacity(disabled), onboardingColorChange))
	button.Children(func() { appText(c, label).FontSize(14).FontWeight(500).FixedLineHeight(22) })
	return button.Clicked()
}

// onboardingDisabledOpacity is .button:disabled's opacity: 0.4
// (ui-primitives Button.module.css line 20).
func onboardingDisabledOpacity(disabled bool) float32 {
	if disabled {
		return 0.4
	}
	return 1
}

// onboardingSecondaryButton is the outline action of the credit page, filled with
// onboarding-secondary-fill (lines 116-123).
func onboardingSecondaryButton(c *ui.Context, palette onboardingPalette, label string, width float32, disabled bool) bool {
	button := ui.ButtonBase(c).Row().Height(44).Width(width).Padding(0, 24).Radius(12).Center().
		Border(1, palette.borderL2).TextColor(palette.secondaryText).
		Label(label).Disabled(disabled).Cursor(ui.CursorPointer)
	fill := palette.secondaryFill
	if button.Hovered() && !disabled {
		fill = palette.secondaryHover
	}
	button.Background(button.AnimateColor("fill", fill, onboardingColorChange))
	button.Opacity(button.AnimateTo("opacity", onboardingDisabledOpacity(disabled), onboardingColorChange))
	button.Children(func() { appText(c, label).FontSize(14).FontWeight(500).FixedLineHeight(22) })
	return button.Clicked()
}

// onboardingPurposeCard is one of the two purpose cards: .card is 222px tall at
// least, padded 48.5/32.5/64.5, radius 32, with a 40px icon row and the checkbox
// opposite it (lines 145-233; OnboardingPurposeStep.tsx lines 51-64).
func (a *desktop) onboardingPurposeCard(c *ui.Context, layout onboardingLayout, palette onboardingPalette, width float32, value, title, description string) bool {
	checked := a.onboardingPurpose == value || a.onboardingPurpose == "both"
	card := a.onboardingCard(c, layout, palette, width, title, checked, onboardingPurposeCardGradient(value))
	card.Children(func() {
		ui.Row(c).FillWidth().Height(40).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			if checked {
				// A selected card trades its category icon for the five file types it
				// works on (OnboardingPurposeStep.tsx lines 53-56).
				a.onboardingFileIconRow(c, layout.width, value)
			} else {
				icon := "onboarding-office"
				if value == "development" {
					icon = "onboarding-code"
				}
				ui.Image(c, onboardingSVG(icon)).Size(40, 40).Fit(ui.Contain).Shrink(0)
			}
			onboardingCheckbox(c, palette, checked)
		})
		ui.Box(c).Height(12) // .cardTop margin-bottom: 12px (line 212)
		onboardingCopyFont(c, appText(c, title)).FontSize(20).FontWeight(400).FixedLineHeight(28).TextColor(palette.labelPrimary)
		ui.Box(c).Height(8) // .cardDescription margin-top: 8px (line 229)
		onboardingCopyFont(c, appText(c, description)).FontSize(15).FontWeight(300).FixedLineHeight(21).TextColor(palette.labelTertiary).Width(width - 65)
	})
	return card.Clicked()
}

// onboardingProcessCard is one of the three work-detail cards: a 40px icon box
// 12px above the title (lines 230-233; OnboardingProcessStep.tsx lines 42-51).
func (a *desktop) onboardingProcessCard(c *ui.Context, layout onboardingLayout, palette onboardingPalette, width float32, value, title, description, icon string, iconSize float32) bool {
	checked := a.onboardingProcessMode == value
	card := a.onboardingCard(c, layout, palette, width, title, checked, onboardingProcessCardGradient(value))
	card.Children(func() {
		ui.Box(c).Size(40, 40).Center().Children(func() {
			ui.Image(c, onboardingSVG(icon)).Size(iconSize, iconSize).Fit(ui.Contain)
		})
		ui.Box(c).Height(12)
		onboardingCopyFont(c, appText(c, title)).FontSize(20).FontWeight(400).FixedLineHeight(28).TextColor(palette.labelPrimary)
		ui.Box(c).Height(8)
		onboardingCopyFont(c, appText(c, description)).FontSize(15).FontWeight(300).FixedLineHeight(21).TextColor(palette.labelTertiary).Width(width - 65)
	})
	return card.Clicked()
}

// onboardingCardGradient names the three conic gradients the selected border uses
// (onboarding.css: --dsw-gradient-onboarding-blue/violet/cyan-stops).
type onboardingCardGradient int

const (
	onboardingCardBlue onboardingCardGradient = iota
	onboardingCardViolet
	onboardingCardCyan
)

// onboardingPurposeCardGradient is .officeCard's override of the default blue
// stops with the violet ones (DesktopOnboarding.module.css line 197); development
// keeps the card's own blue.
func onboardingPurposeCardGradient(value string) onboardingCardGradient {
	if value == "office" {
		return onboardingCardViolet
	}
	return onboardingCardBlue
}

// onboardingProcessCardGradient maps the process cards to their stops: compact is
// .card[data-process='compact'] (violet), standard keeps the blue default, and
// detailed is .card[data-process='detailed'] (cyan) (CSS lines 197-198).
func onboardingProcessCardGradient(value string) onboardingCardGradient {
	switch value {
	case "compact":
		return onboardingCardViolet
	case "detailed":
		return onboardingCardCyan
	}
	return onboardingCardBlue
}

// onboardingCard is the shared card box: .card fill, 0.5px border-l2, radius 32,
// two accent shadows, and a 2px conic border when selected (lines 145-198).
//
// Two effects of the rule need their own drawing in Go:
//
//   - .card::after is a 2px conic ring (lines 178-209). MyGo's
//     BorderConicGradient paints that ring on an element's border, so a child
//     at inset 0 carries it. The ring is present when the card is selected
//     (opacity 1) and previewed on hover at 35% (line 188); .selected hides the
//     0.5px ::before, so the selected card draws only the ring. The selected
//     ring turns with --dsh-onboarding-border-angle (onboardingBorderAngle).
//   - The fill is the 80% onboarding-card-fill over a backdrop-filter: blur of
//     32.609px (lines 158, 165): Element.BackdropBlur is that Gaussian in DIPs,
//     painted under the translucent fill. No pre-blurred picture stands in for
//     it.
func (a *desktop) onboardingCard(c *ui.Context, layout onboardingLayout, palette onboardingPalette, width float32, label string, selected bool, stops onboardingCardGradient) ui.Element {
	// .card's 222px min-height is a border-box height, with the 0.5px ::before
	// border inside it (lines 154-156, 177). The Go box counts that border on top
	// of the padding, so the bottom padding gives one DIP back and the rendered
	// card keeps the baseline's 222px height (the label gap is 1px shorter).
	padding := [4]float32{48.5, 32.5, 63.5, 32.5}
	minHeight := float32(222)
	if layout.short {
		padding = [4]float32{24.5, 32.5, 32.5, 32.5} // line 273
		minHeight = 187
	}
	card := ui.ButtonBase(c).Column().Width(width).MinHeight(minHeight).Padding(padding[0], padding[1], padding[2], padding[3]).
		Radius(32).AlignItems(ui.Start).BackdropBlur(onboardingCardBlurRadius).Background(palette.cardFill).
		Label(label).Disabled(a.onboardingBusy()).Cursor(ui.CursorPointer).
		Shadow(8, 8, 24, 0, palette.accent.Alpha(0.08)).Shadow(4, 4, 12, 0, palette.accent.Alpha(0.04))
	// .card::before's border-color and .card::after's opacity both transition over
	// 120ms (lines 166-195): the 0.5px border fades out when the card is selected,
	// and the conic ring fades in to 1 (35% on hover). A render with no clock to
	// advance (tester, screenshots) shows the settled colour instead.
	border := palette.borderL2
	ringOpacity := float32(0)
	switch {
	case selected:
		border = palette.borderL2.Alpha(0)
		ringOpacity = 1
	case card.Hovered():
		border = palette.borderL4 // line 186
		ringOpacity = 0.35        // line 188
	}
	if a.onboardingMotionEnabled() {
		border = card.AnimateColor("border", border, onboardingColorChange)
		ringOpacity = card.AnimateTo("ring", ringOpacity, onboardingColorChange)
	}
	card.Border(0.5, border)
	card.Children(func() {
		ring := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(32).
			PassThrough().Border(2, ui.Color{}).
			BorderConicGradient(onboardingCardStops(stops, ringOpacity, onboardingBorderStartAngle))
		// Only .selected::after runs the keyframe; a hover preview keeps the
		// @property's initial angle.
		if selected {
			ring.BorderConicSweep(onboardingBorderSweepPeriod)
		}
	})
	return card
}

// onboardingCardBlurRadius is .card's backdrop-filter: blur(32.609px)
// (DesktopOnboarding.module.css line 165), in DIPs: Element.BackdropBlur takes the
// Gaussian's standard deviation, which is what CSS's blur() takes too.
const onboardingCardBlurRadius = 32.609

// The sweep of .selected::after: @property --dsh-onboarding-border-angle starts at
// 90deg (line 203) and @keyframes borderSweep turns it one full turn every 14s,
// linearly and forever (lines 196, 206-209). Element.BorderConicSweep paints the
// turn, 30 frames a second, without building the card again: only the border's
// conic angle changes, a uniform of its shader.
const (
	onboardingBorderStartAngle  = 90
	onboardingBorderSweepPeriod = 14 * time.Second
)

// onboardingBorderAngleAt is the keyframe's angle at a fraction of the way through
// its turn: 90deg at the start, 270deg half way, and the start again after 1 (which
// the turn never quite reaches, as it starts the next one instead). BorderConicSweep
// adds the same 360° of progress to the gradient's own angle, from the turn's start.
func onboardingBorderAngleAt(progress float32) float32 {
	return onboardingBorderStartAngle + 360*progress
}

// onboardingCardStops returns the conic stops of one accent gradient at opacity,
// as --dsw-gradient-onboarding-<colour>-stops states them (ui-theme's
// onboarding.css lines 4-6): the first stop also covers from 0% back to it.
func onboardingCardStops(kind onboardingCardGradient, opacity, angle float32) ui.ConicGradient {
	stops := []ui.GradientStop{
		{Color: ui.Hex("#3964fe"), At: 0},
		{Color: ui.Hex("#3964fe"), At: 0.1875},
		{Color: ui.Hex("#398efe"), At: 0.5178},
		{Color: ui.Hex("#6dccff"), At: 0.86252},
		{Color: ui.Hex("#3964fe"), At: 1},
	}
	switch kind {
	case onboardingCardViolet:
		stops = []ui.GradientStop{
			{Color: ui.Hex("#2a2fb6"), At: 0},
			{Color: ui.Hex("#2a2fb6"), At: 0.33102},
			{Color: ui.Hex("#8b76f6"), At: 0.50954},
			{Color: ui.Hex("#c5c0ff"), At: 0.85326},
			{Color: ui.Hex("#2a2fb6"), At: 1},
		}
	case onboardingCardCyan:
		stops = []ui.GradientStop{
			{Color: ui.Hex("#0293b4"), At: 0},
			{Color: ui.Hex("#0293b4"), At: 0.21154},
			{Color: ui.Hex("#2dc8eb"), At: 0.50954},
			{Color: ui.Hex("#aff0ff"), At: 0.85326},
			{Color: ui.Hex("#0293b4"), At: 1},
		}
	}
	for i := range stops {
		stops[i].Color = stops[i].Color.Alpha(opacity)
	}
	return ui.ConicGradient{Stops: stops, Angle: angle}
}

// onboardingCheckbox is the card's 24x24 indicator: 2px checkbox-border, radius 6,
// filled with the brand colour and a dark check once selected (lines 332-352).
func onboardingCheckbox(c *ui.Context, palette onboardingPalette, checked bool) {
	box := ui.Box(c).Size(24, 24).Radius(6).Border(2, palette.checkboxBorder).Center().Shrink(0)
	if checked {
		box.Border(2, palette.primaryFill).Background(palette.primaryFill)
		box.Children(func() {
			ui.Image(c, officialIcon("check")).Size(16, 16).Fit(ui.Contain).TextColor(palette.primaryText)
		})
	}
}

// onboardingArtwork picks the locale's and the theme's variant of one
// illustration: OnboardingIllustration shows the Chinese pair under :lang(zh) and
// the English pair otherwise (OnboardingWelcomeStep.tsx line 25,
// OnboardingCreditStep.tsx line 24), each as the light picture by default and the
// dark one under body[data-ds-dark-theme] (lines 99-102 of the CSS).
func (a *desktop) onboardingArtwork(c *ui.Context, name string) ui.ImageSource {
	if !onboardingEnglish(c) {
		name += "-zh"
	}
	if a.clientTheme() == "light" {
		return onboardingImage(name)
	}
	return onboardingImage(name + "-dark")
}

// The confirmation the skip opens, and the credit page's own: the official
// controller holds it in component state (DesktopOnboarding.tsx line 31) and the
// native surface has none, so one window owns it here, as onboardingResume owns
// the stored progress.
var onboardingConfirmationState struct {
	owner *desktop
	kind  string
}

// The kinds of OnboardingConfirmation.tsx line 7: the credit page's skip warns
// about credits, every other page asks before dropping the setup.
const (
	onboardingConfirmationSkip       = "skip"
	onboardingConfirmationCredit     = "credit"
	onboardingConfirmationCreditSkip = "credit-skip"
)

func (a *desktop) openOnboardingConfirmation(kind string) {
	onboardingConfirmationState.owner, onboardingConfirmationState.kind = a, kind
}

func (a *desktop) closeOnboardingConfirmation() {
	if onboardingConfirmationState.owner == a {
		onboardingConfirmationState.kind = ""
	}
}

func (a *desktop) onboardingConfirmation() string {
	if onboardingConfirmationState.owner != a {
		return ""
	}
	return onboardingConfirmationState.kind
}

// onboardingConfirmationDialog draws OnboardingConfirmation.tsx: a modal dialog
// with the action's title, its description, a close control and two actions, the
// outlined one first at weight 400 and the filled one at 500 (lines 22-33;
// DesktopOnboarding.module.css lines 254-264).
//
// The dialog's own metrics are ui-primitives' Modal (Modal.module.css .dialog):
// min(380px, 100%) wide, radius var(--dsw-radius-panel) 28px, the secondary layer's
// background, the prominent elevation and 24px of space below the content. The
// content column pads 22/24/0/24, so this panel pads 22/24/24/24.
func (a *desktop) onboardingConfirmationDialog(c *ui.Context, palette onboardingPalette) {
	kind := a.onboardingConfirmation()
	if kind == "" {
		return
	}
	credit := kind != onboardingConfirmationSkip
	titleKey, descriptionKey := "onboardingSkipTitle", "onboardingSkipDescription"
	if credit {
		titleKey, descriptionKey = "onboardingNoCreditTitle", "onboardingNoCreditDescription"
	}
	title, description := onboardingText(c, titleKey), onboardingText(c, descriptionKey)
	// Skipping on the credit page still completes the introduction, because the
	// user chose to go on without credits (DesktopOnboarding.tsx lines 121-123).
	skipSetup := func() {
		a.finishOnboarding(true)
		a.closeOnboardingConfirmation()
	}
	closeDialog := func() { a.closeOnboardingConfirmation() }
	recharge := a.onboardingRechargeAvailable()
	open := true
	pageDialogBase(c.Key("official-onboarding-confirmation"), &open, func(backdrop, panel ui.Element) {
		backdrop.Background(palette.mask)
		panel.Column().Width(380).MaxWidthPercent(92).Radius(28).Background(palette.layer2).
			Padding(22, 24, 24, 24).Label(title).
			Shadow(0, 0, 0, 0.5, palette.borderL4).
			Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, 0.04)).
			Shadow(0, 0, 20, 0, ui.RGBA(0, 0, 0, 0.05)).Children(func() {
			ui.Row(c).FillWidth().Height(28).AlignItems(ui.Center).Justify(ui.SpaceBetween).GapX(8).Children(func() {
				onboardingCopyFont(c, appText(c, title)).FontSize(16).FontWeight(500).FixedLineHeight(24).TextColor(palette.labelPrimary)
				closeButton := ui.ButtonBase(c).Size(28, 28).Center().Radius(28).Label(officialText(c, "关闭")).Cursor(ui.CursorPointer)
				closeColor := palette.labelSecondary
				if closeButton.Hovered() {
					closeButton.Background(palette.interactive)
				}
				closeButton.Children(func() {
					ui.Image(c, officialIcon("close")).Size(14, 14).Fit(ui.Contain).TextColor(closeColor)
				})
				if closeButton.Clicked() {
					closeDialog()
				}
			})
			ui.Box(c).Height(12) // .confirmationHeading margin-bottom: 12px (line 255)
			onboardingCopyFont(c, appText(c, description)).FontSize(14).FontWeight(400).FixedLineHeight(22).
				TextColor(palette.labelPrimary).Width(332)
			ui.Box(c).Height(20) // .confirmationActions margin-top: 20px (line 262)
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				// The outlined action leaves the flow alone; the filled one performs the
				// destructive or paid step.
				if credit {
					if onboardingDialogButton(c, palette, onboardingText(c, "onboardingUnderstood"), false, a.onboardingBusy()) {
						if kind == onboardingConfirmationCredit {
							closeDialog()
							a.onboardingStep = onboardingPurposeStep
							a.recordOnboardingStep()
						} else {
							skipSetup()
						}
					}
					// Without a platform page there is nowhere to top up, which the
					// component reports by disabling this action (line 31).
					if onboardingDialogButton(c, palette, onboardingText(c, "onboardingGoTopUp"), true, a.onboardingBusy() || !recharge) && recharge {
						if target := a.accountTopUpURL(); target != "" {
							a.openAccountURL(target)
							closeDialog()
						}
					}
					return
				}
				if onboardingDialogButton(c, palette, onboardingText(c, "onboardingKeepSetting"), false, a.onboardingBusy()) {
					closeDialog()
				}
				if onboardingDialogButton(c, palette, onboardingText(c, "onboardingEnter"), true, a.onboardingBusy()) {
					skipSetup()
				}
			})
		})
	})
	if !open {
		// The backdrop click or Escape closed it, as the Modal's onClose does.
		closeDialog()
	}
}

// onboardingDialogButton is a ui-primitives Button at its default md size: 36px
// tall, 14px of side padding, 14/22 text, radius 12 as .dialogButton asks, at
// weight 500 or the 400 of the first (outlined) action (Button.module.css;
// DesktopOnboarding.module.css line 263-264).
func onboardingDialogButton(c *ui.Context, palette onboardingPalette, label string, primary, disabled bool) bool {
	button := ui.ButtonBase(c).Row().Height(36).Padding(0, 14).Radius(12).Center().Label(label).Disabled(disabled)
	weight := float32(500)
	if primary {
		button.TextColor(palette.primaryText)
		fill := palette.primaryFill
		if button.Hovered() && !disabled {
			fill = palette.primaryHover
		}
		button.Background(button.AnimateColor("fill", fill, onboardingColorChange))
	} else {
		button.Border(0.5, palette.borderL3).TextColor(palette.labelPrimary).Cursor(ui.CursorPointer)
		weight = 400 // .dialogButton:first-child
		fill := ui.Color{}
		if button.Hovered() && !disabled {
			fill = palette.interactive
		}
		button.Background(button.AnimateColor("fill", fill, onboardingColorChange))
	}
	button.Opacity(button.AnimateTo("opacity", onboardingDisabledOpacity(disabled), onboardingColorChange))
	button.Children(func() {
		onboardingCopyFont(c, appText(c, label)).FontSize(14).FontWeight(int(weight)).FixedLineHeight(22)
	})
	return button.Clicked()
}
