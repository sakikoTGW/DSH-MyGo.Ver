package app

import (
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Desktop start page, mirroring apps/desktop/src/client/WelcomePage.tsx:
// three pages share one surface.
//
//	entry   - brand, tagline, 登录 / 添加 API Key
//	account - sign-in progress (title, description, copy link, cancel/retry)
//	key     - password form backed by the existing settings/credentials service
//
// Colors and metrics follow renderer/welcome.css and window-material.css.
// 472x40, tagline 24/40 weight 300 with a 26/500 brand, actions column 240 wide,
// buttons 44 high and radius 10.

func (a *desktop) welcomeActive() bool {
	if a.client == nil || a.welcomeDismissed || a.accountSignedIn() || a.launchedWithProject || a.sessionID != "" {
		return false
	}
	if a.onboardingActive() {
		return false
	}
	if a.welcomePage != "key" {
		a.checkWelcomeKeyPresence()
		if a.welcomeKeyForm().configured {
			return false
		}
	}
	return a.account.view != nil || a.account.loginOpen
}

// welcomePhase reports the sign-in state the page is showing.
func (a *desktop) welcomePhase() (phase, authorizeURL string) {
	phase = "initializing"
	if a.account.view != nil && a.account.view.Attempt != nil {
		phase = a.account.view.Attempt.Phase
		authorizeURL = a.account.view.Attempt.AuthorizeURL
	}
	if a.account.error != "" && phase != "waiting-browser" {
		phase = "failed"
	}
	return phase, authorizeURL
}

// welcomePresentationState belongs to one desktop surface, not one render.
// The shell ends it when another surface replaces welcome.
type welcomePresentationState struct {
	visible       bool
	analytics     welcomeAnalyticsClient
	analyticsJobs sync.WaitGroup
}

func (a *desktop) leaveWelcomePresentation() {
	a.welcomePresentation.visible = false
}

func (a *desktop) enterWelcomePresentation(c *ui.Context) {
	if c.WindowHidden() {
		a.leaveWelcomePresentation()
		return
	}
	if !a.welcomePresentation.visible {
		a.welcomePresentation.visible = true
		a.trackWelcomeEvent("auth_page_view", "")
	}
	a.showAccountExpiryNotice(c)
}

func (a *desktop) welcomeView(c *ui.Context) {
	a.ensureAccount()
	a.enterWelcomePresentation(c)
	colors := welcomeColorsFor(c.Theme().Dark)
	tint := welcomePageTint(a, c)
	ui.Column(c).Fill().Background(tint).TextColor(colors.primary).Children(func() {
		// The official welcome window lays a 36px drag strip under a transparent
		// native caption (renderer/welcome.css L74-77, welcome-window.ts L34-38:
		// titleBarOverlay color #00000000, height 42). The shell's one 40px
		// caption (windows-layout.ts L4) takes its place, so the start page and
		// the main window share one title bar; the strip takes the page's own
		// tint, exactly what the transparent official overlay shows, so no seam
		// appears between the caption and the page in either theme.
		a.titleStripOn(c, tint)
		if a.welcomePage == "key" {
			a.welcomeKeyPage(c)
			return
		}
		ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Center).Justify(ui.Center).Gap(0).Children(func() {
			ui.Image(c, officialIcon("wordmark")).Size(472, 40).Fit(ui.Contain).TextColor(colors.primary)
			ui.Box(c).Height(24)
			if a.welcomePage == "account" {
				a.welcomeAuthStatus(c)
				return
			}
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				appText(c, officialText(c, "欢迎使用 ")).FontSize(24).FontWeight(300).FixedLineHeight(40).TextColor(colors.secondary)
				appText(c, "DeepSeek Harness").FontSize(26).FontWeight(500).FixedLineHeight(40).TextColor(colors.primary)
			})
			appText(c, officialText(c, "组装无限可能，共探智能上限")).FontSize(24).FontWeight(300).FixedLineHeight(40).TextColor(colors.secondary)
		})
		ui.Column(c).FillWidth().Padding(0, 48, 76).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Width(240).Gap(16).Children(func() {
				if a.welcomePage == "account" {
					a.welcomeAuthActions(c)
					return
				}
				if welcomePrimary(c, "登录").Clicked() {
					a.trackWelcomeEvent("auth_page_click", "sign_in")
					a.welcomePage = "account"
					a.beginSignIn()
				}
				if welcomeSecondary(c, "添加 API Key").Clicked() {
					a.trackWelcomeEvent("auth_page_click", "api-key")
					a.openWelcomeKey()
				}
			})
		})
	})
}

// welcomeAuthStatus renders the account page's status block.
func (a *desktop) welcomeAuthStatus(c *ui.Context) {
	phase, authorizeURL := a.welcomePhase()
	waiting := phase == "waiting-browser"
	title := "正在完成登录…"
	description := ""
	switch phase {
	case "initializing":
		title = "正在打开登录…"
	case "waiting-browser":
		title = "没有自动打开浏览器？"
		description = "复制登录链接，用浏览器手动打开完成登录"
	case "expired":
		title = "登录已超时"
		description = "请重新登录后继续操作"
	case "failed":
		title = "登录未完成，请重试。"
	}
	ui.Column(c).Width(420).AlignItems(ui.Center).Gap(12).Children(func() {
		appText(c, title).FontSize(20).FontWeight(400).FixedLineHeight(32).TextColor(welcomeColorsFor(c.Theme().Dark).primary)
		if description != "" {
			appText(c, description).FontSize(14).FontWeight(300).FixedLineHeight(24).TextColor(welcomeColorsFor(c.Theme().Dark).secondary)
		}
		if waiting {
			label := "复制登录链接"
			if a.account.copied != "" {
				label = a.account.copied
			}
			link := ui.ButtonBase(c).Row().Height(28).Padding(0, 8).Radius(6).Label(label).Cursor(ui.CursorPointer)
			if link.Hovered() {
				link.Background(ui.RGBA(255, 255, 255, 20.0/255.0))
			}
			link.Children(func() { appText(c, label).FontSize(14).TextColor(welcomeColorsFor(c.Theme().Dark).primary) })
			if link.Clicked() && authorizeURL != "" {
				mygo.Clipboard.WriteText(authorizeURL)
				a.account.copied = "已复制"
			}
		}
	})
}

// welcomeAuthActions renders the account page's action column.
func (a *desktop) welcomeAuthActions(c *ui.Context) {
	phase, _ := a.welcomePhase()
	failed := phase == "failed" || phase == "expired"
	if failed {
		if welcomePrimary(c, "重试").Clicked() {
			a.account.copied = ""
			a.beginSignIn()
		}
		if welcomeSecondary(c, "添加 API Key").Clicked() {
			a.trackWelcomeEvent("auth_page_click", "api-key")
			a.openWelcomeKey()
		}
		return
	}
	ui.ButtonBase(c).Row().Width(240).Height(44).Radius(10).Center().
		Label("正在完成登录…").Disabled(true).Children(func() {
		glyph(c, "refresh-outline-regular", 16).TextColor(welcomeColorsFor(c.Theme().Dark).primaryText)
	})
	if welcomeSecondary(c, "取消").Clicked() {
		a.cancelSignIn(true)
		a.welcomePage = "entry"
		a.account.copied = ""
	}
}

func welcomePrimary(c *ui.Context, label string) ui.Element {
	colors := welcomeColorsFor(c.Theme().Dark)
	button := ui.ButtonBase(c).Row().Width(240).Height(44).Radius(10).Center().
		Background(colors.primaryFill).TextColor(colors.primaryText).Label(label).Cursor(ui.CursorPointer)
	if button.Hovered() {
		button.Background(colors.primaryHover)
	}
	button.Children(func() {
		appText(c, label).FontSize(14).FontWeight(500).FixedLineHeight(22).TextColor(colors.primaryText)
	})
	return button
}

// welcomeSecondary is the outlined action: an elevated fill over the page tint.
func welcomeSecondary(c *ui.Context, label string) ui.Element {
	colors := welcomeColorsFor(c.Theme().Dark)
	button := ui.ButtonBase(c).Row().Width(240).Height(44).Radius(10).Center().
		Border(1, colors.secondaryBorder).Background(colors.secondaryFill).TextColor(colors.secondaryText).
		Label(label).Cursor(ui.CursorPointer)
	if button.Hovered() {
		button.Background(colors.secondaryHover)
	}
	button.Children(func() {
		appText(c, label).FontSize(14).FontWeight(500).FixedLineHeight(22).TextColor(colors.secondaryText)
	})
	return button
}
