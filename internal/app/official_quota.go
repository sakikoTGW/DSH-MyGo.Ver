package app

import (
	"encoding/json"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// ui-chat publishes quota notices only for appended turn/end failures.
// The follower can overlap the snapshot already projected into the timeline.
func (a *desktop) observeQuotaEnd(e dsh.Event) {
	if a.platform.page == "top-up" {
		return
	}
	var end struct {
		Seq  *int64
		Data struct {
			Reason struct {
				Kind  string
				Error struct{ Code string }
			}
		}
	}
	if json.Unmarshal(e.Raw, &end) != nil || end.Seq == nil || end.Data.Reason.Kind != "error" || !quotaFailure(end.Data.Reason.Error.Code) {
		return
	}
	if e.SessionID == a.sessionID {
		t := &a.transcript
		if _, seen := t.seen[*end.Seq]; seen || t.historyThrough != nil && *end.Seq <= *t.historyThrough {
			return
		}
	}
	a.account.quotaCode = end.Data.Reason.Error.Code
}

func quotaMessage(c *ui.Context) string {
	return officialTextFrom(c, "dsh-client-ui-chat", "当前请求的额度已用尽")
}

// Match AccountQuotaNotice's account/watch claim. A generic provider quota
// never routes to DeepSeek billing. Let a pending first snapshot settle.
func (a *desktop) quotaNotice(c *ui.Context, openPage func(string)) {
	code := a.account.quotaCode
	if code == "" || c.WindowHidden() || a.platform.page != "" {
		return
	}
	claimed := code == "ACCOUNT_QUOTA" && a.admin.client != nil && openPage != nil
	if claimed && a.account.view == nil && !a.account.loaded && a.account.notifications.streamFailure == "" {
		a.ensureAccount()
		if a.account.loading {
			return
		}
	}
	if !claimed || !a.accountSignedIn() {
		a.account.quotaCode = ""
		c.Toast(quotaMessage(c))
		return
	}
	if a.account.loginOpen || a.account.signOutOpen {
		return
	}
	open := true
	topUp := false
	pageDialogBase(c, &open, func(backdrop, panel ui.Element) {
		width, _ := c.Size()
		title := officialTextFrom(c, "dsh-client-ui-settings-account", "当前无可用余额")
		backdrop.Background(ui.RGBA(0, 0, 0, .5))
		panel.Column().Width(min(float32(380), width-48)).Gap(20).Padding(0, 0, 24).
			Radius(28).Background(a.adaptiveSurface(c, "#2c2c2e")).Label(title).Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				ui.Row(c).FillWidth().Padding(22, 24, 12).AlignItems(ui.Center).Children(func() {
					appText(c, title).FontSize(16).FontWeight(500).FixedLineHeight(24).Grow(1)
					closeButton := ui.ButtonBase(c).Size(28, 28).Center().Radius(8).Label(officialText(c, "关闭")).Cursor(ui.CursorPointer)
					if closeButton.Hovered() {
						closeButton.Background(c.Theme().SurfaceHover)
					}
					closeButton.Children(func() { glyph(c, "close-outline-regular", 14) })
					if closeButton.Clicked() {
						open = false
					}
				})
				appText(c, officialTextFrom(c, "dsh-client-ui-settings-account", "没有可用额度时，DeepSeek Harness 无法开始新的任务，是否前往充值？或者可以稍后前往 设置 → 账号与余额 进行充值。")).
					FillWidth().Padding(0, 24).FontSize(14).FixedLineHeight(22).TextColor(c.Theme().TextMuted)
			})
			ui.Row(c).FillWidth().Padding(0, 24).Gap(8).Justify(ui.End).Children(func() {
				if accountButton(c, officialText(c, "取消"), false).Clicked() {
					open = false
				}
				if accountButton(c, localizedText(c, "去充值", "Top up"), true).Clicked() {
					open, topUp = false, true
				}
			})
		})
	})
	if !open {
		a.account.quotaCode = ""
		if topUp {
			openPage("top-up")
		}
	}
}
