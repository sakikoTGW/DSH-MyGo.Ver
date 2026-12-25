package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// Plan mode reproduces the two official plan surfaces over the `plan` Session
// projection and the `/plan` Host command:
//
//   - ui-plan/src/client/PlanModeControl.tsx:19-69 + PlanModeControl.module.css:
//     1-82: a 28px chip in the composer's left control group (the permission
//     control's own row), 0 8px padding, 4px gap, 8px radius, business tone,
//     13px/20px 500 label with a 14px glyph. A click executes `/plan off`
//     through `commands/execute`; the model's effective state is
//     `pending ? !active : active`, never client optimism.
//   - ui-plan/src/client/PlanCard.tsx:43-60 + PlanPreview.module.css:1-43: one
//     60px card per submitted plan under the closing Turn (40px tile, 13px/20px
//     title, 10px/16px "计划 · Markdown" caption, 28px "打开" pill). The
//     preview itself is the logged Markdown document (PlanPreview.tsx:18-39).
//
// The Host's `/plan on|off` command appends `plan/mode`, so the chip state is
// read back from the projection rather than kept only in this shell.
const (
	// planChipHeight / planChipPadX / planChipGap / planChipRadius are
	// PlanModeControl.module.css:9-24.
	planChipHeight = float32(28)
	planChipPadX   = float32(8)
	planChipGap    = float32(4)
	planChipRadius = float32(8)
	planChipMinW   = float32(34)
	planChipFont   = float32(13)
	planChipLine   = float32(20)

	// PlanPreview.module.css:1-31.
	planCardHeight    = float32(60)
	planCardPadding   = float32(10)
	planCardPadY      = float32(8)
	planCardGap       = float32(10)
	planCardTile      = float32(40)
	planCardRadius    = float32(16)
	planCardTitleSz   = float32(13)
	planCardTitleLn   = float32(20)
	planCardCaption   = float32(10)
	planCardCaptionLn = float32(16)
	planOpenHeight    = float32(28)
	planOpenFont      = float32(12)
	planOpenLine      = float32(18)
	planCardsGap      = float32(10)

	// PlanPreview.module.css:37-42.
	planPreviewPadX = float32(24)
	planPreviewPadT = float32(20)
	planPreviewPadB = float32(40)
	planPreviewFont = float32(14)
	planPreviewLine = float32(1.75)
)

// planBusinessPrimary is --dsw-alias-state-business-primary: deepseek-500 in
// light, deepseek-400 in dark (design-platform.css:277, :429; :28, :26).
func planBusinessPrimary(dark bool) ui.Color {
	if dark {
		return ui.Hex("#7aaaff")
	}
	return ui.Hex("#4176e6")
}

// planBusinessTertiary is --dsw-alias-state-business-tertiary: deepseek-100 in
// light, deepseek-800 in dark (design-platform.css:278, :430; :22, :32).
func planBusinessTertiary(dark bool) ui.Color {
	if dark {
		return ui.Hex("#34415b")
	}
	return ui.Hex("#e4edfd")
}

// planChip shows the effective plan target and exits it with /plan off.
// Inactive and unavailable projections render no control; entry is through the
// composer's Host-command menu (PlanModeControl.tsx:32-34).
func (a *desktop) planChip(c *ui.Context) {
	if !a.sessionMeta.planModeTarget() {
		return
	}
	dark := c.Theme().Dark
	label := officialText(c, "计划")
	tooltip := officialText(c, "计划模式已开启 — 点击关闭（/plan off）")
	chip := ui.ButtonBase(c).Row().Height(planChipHeight).MinWidth(planChipMinW).
		Padding(0, planChipPadX).Gap(planChipGap).Radius(planChipRadius).
		AlignItems(ui.Center).Label(label).Tooltip(tooltip).Cursor(ui.CursorPointer)
	ink := planBusinessPrimary(dark)
	chip.Background(planBusinessTertiary(dark)).TextColor(ink)
	if a.sessionMeta.PlanLeaving || a.readOnlySession {
		chip.Disabled(true).Opacity(.6)
	}
	chip.Children(func() {
		if chip.Hovered() {
			glyph(c, "close-circle-fill-regular", 14).TextColor(ink)
		} else {
			glyph(c, "plan-outline-regular", 14).TextColor(ink)
		}
		appText(c, label).FontSize(planChipFont).FixedLineHeight(planChipLine).FontWeight(500).
			TextColor(ink).Shrink(0)
	})
	if chip.Clicked() && !a.sessionMeta.PlanLeaving {
		a.runPlanCommand("/plan off")
	}
	if a.sessionMeta.PlanError != "" {
		appText(c, a.sessionMeta.PlanError).FontSize(12).FixedLineHeight(18).
			TextColor(c.Theme().Danger).Shrink(0).SingleLine()
	}
}

// runPlanCommand executes one `/plan` line on the Host
// (ui-plan/src/client/index.ts:116-128: `remote.commands.execute(sessionId,
// '/plan off', [])`) and reports the admitted outcome. The projection update
// that follows is the authoritative state change.
func (a *desktop) runPlanCommand(line string) {
	sessionID, client := a.sessionID, a.client
	if sessionID == "" || client == nil {
		return
	}
	if a.readOnlySession {
		a.notice = readOnlyCommandNotice(line, menuLanguage(a))
		return
	}
	meta := a.sessionState()
	meta.PlanLeaving = true
	meta.PlanError = ""
	a.syncSessionState(meta)
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 20*time.Second)
		defer cancel()
		raw, err := client.Call(ctx, "commands", "execute", sessionID, line, []any{})
		failure := ""
		switch {
		case err != nil:
			if feedbackCapabilityMissing(err) {
				var requestError *dsh.RequestError
				if ok := asRequestError(err, &requestError); ok {
					failure = "执行 /plan 失败：" + requestError.Code
				} else {
					failure = "执行 /plan 失败"
				}
			} else {
				failure = "执行 /plan 失败：" + err.Error()
			}
		default:
			var result *struct {
				CommandID string `json:"commandId"`
				Result    struct {
					Kind string `json:"kind"`
					Text string `json:"text"`
				} `json:"result"`
			}
			if json.Unmarshal(raw, &result) != nil || result == nil {
				failure = "未知命令：" + line
			} else if result.Result.Kind == "error" {
				failure = result.Result.Text
				if failure == "" {
					failure = "执行 /plan 失败"
				}
			}
		}
		a.window.Update(func() {
			m := a.sessionMetas[sessionID]
			if m == nil {
				return
			}
			m.PlanLeaving = false
			m.PlanError = failure
			if a.sessionID == sessionID {
				a.sessionMeta = *m
			}
		})
	}()
}

// asRequestError is errors.As without importing the concrete assertion at every
// call site.
func asRequestError(err error, target **dsh.RequestError) bool {
	requestError, ok := err.(*dsh.RequestError)
	if !ok {
		return false
	}
	*target = requestError
	return true
}

// submittedPlan is one logged `exit_plan_mode` call's plan document.
type submittedPlan struct {
	CallID   string
	Title    string
	Markdown string
}

// planPreviewState is the open plan document overlay.
type planPreviewState struct {
	Open     bool
	Title    string
	Markdown string
}

// turnSubmittedPlans collects the Turn's submitted plans in invocation order.
// The plan is the `exit_plan_mode` tool's `plan` argument
// (packages/plan/plan-mode/src/index.ts:278-330: `presentCall` title =
// first heading, content = the markdown).
func (a *desktop) turnSubmittedPlans(turn int) []submittedPlan {
	if turn < 0 {
		return nil
	}
	var plans []submittedPlan
	for i := range a.transcript.rows {
		row := a.transcript.rows[i]
		if row.Tool == nil || shortToolName(row.Tool.Name) != "exit_plan_mode" {
			continue
		}
		if rowTurn, ok := a.sessionMeta.turnOfMessage(row); !ok || rowTurn != turn {
			continue
		}
		var args struct {
			Plan string `json:"plan"`
		}
		if json.Unmarshal(row.Tool.Args, &args) != nil || strings.TrimSpace(args.Plan) == "" {
			continue
		}
		plans = append(plans, submittedPlan{
			CallID: row.Tool.CallID, Title: planTitle(args.Plan), Markdown: args.Plan,
		})
	}
	return plans
}

// planTitle is `firstHeading` (plan-mode/src/index.ts: presentCall): the first
// heading's text, or the first non-empty line, or "计划".
func planTitle(markdown string) string {
	for _, line := range strings.Split(markdown, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			return strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
		}
		return trimmed
	}
	return "计划"
}

// planCardsView draws the Turn's submitted plans under the closing reply, in
// invocation order (PlanCard.tsx:43-60).
func (a *desktop) planCardsView(c *ui.Context, turn int) {
	plans := a.turnSubmittedPlans(turn)
	if len(plans) == 0 {
		return
	}
	dark := c.Theme().Dark
	ui.Column(c).FillWidth().Gap(planCardsGap).Children(func() {
		for _, plan := range plans {
			plan := plan
			card := ui.ButtonBase(c).Row().FillWidth().Height(planCardHeight).
				Padding(planCardPadY, planCardPadding).Gap(planCardGap).AlignItems(ui.Center).
				Border(0.5, officialBorderL1(dark)).Radius(planCardRadius).
				Background(officialCardFill(dark)).TextColor(c.Theme().Text).
				Label(plan.Title).Cursor(ui.CursorPointer)
			if card.Hovered() {
				card.Background(officialCardFillHover(dark))
			}
			card.Children(func() {
				ui.Box(c).Size(planCardTile, planCardTile).Shrink(0).Center().
					Border(0.5, officialBorderL1(dark)).Radius(10).Background(officialCardTileFill(dark)).Children(func() {
					fileTypeImage(c, "other", 20).TextColor(c.Theme().TextMuted)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					appText(c, plan.Title).FontSize(planCardTitleSz).FixedLineHeight(planCardTitleLn).
						FontWeight(500).SingleLine().Grow(1).MinWidth(0)
					appText(c, officialStreamText(c, "计划 · Markdown", "Plan · Markdown")).
						FontSize(planCardCaption).FixedLineHeight(planCardCaptionLn).
						TextColor(c.Theme().TextMuted).SingleLine()
				})
				open := ui.ButtonBase(c).Row().Height(planOpenHeight).Padding(4, 8).
					Radius(planChipRadius).Border(0.5, officialBorderL3(dark)).
					Label(officialStreamText(c, "打开", "Open")).Cursor(ui.CursorPointer)
				open.Children(func() {
					appText(c, officialStreamText(c, "打开", "Open")).FontSize(planOpenFont).
						FixedLineHeight(planOpenLine).TextColor(c.Theme().Text)
				})
				open.Clicked() // The row owns the click; the pill only states the action.
			})
			if card.Clicked() {
				a.openPlanPreview(plan)
			}
		}
	})
}

// openPlanPreview shows the plan document in the official Markdown form
// (PlanPreview.tsx:18-39 renders the logged plan with MarkdownText).
func (a *desktop) openPlanPreview(plan submittedPlan) {
	if a.sessionID == "" {
		return
	}
	if a.openPlanDocument(plan) {
		return
	}
	meta := a.sessionState()
	preview := planPreviewState{Open: true, Title: plan.Title, Markdown: plan.Markdown}
	meta.PlanPreview = &preview
	a.syncSessionState(meta)
}

// planPreviewDialog draws the plan document overlay with the official preview
// padding and 14px/1.75 prose (PlanPreview.module.css:37-42).
func (a *desktop) planPreviewDialog(c *ui.Context) {
	if a.sessionID == "" {
		return
	}
	meta := a.sessionState()
	preview := meta.PlanPreview
	if preview == nil || !preview.Open {
		return
	}
	dark := c.Theme().Dark
	viewportWidth, viewportHeight := c.Size()
	open := true
	pageDialogBase(c.Key("official-plan-preview"), &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .4))
		height := viewportHeight
		if height == 0 {
			height = 838
		}
		panel.Column().Width(min(float32(760), viewportWidth-48)).MaxWidthPercent(94).
			Height(min(float32(720), height*.82)).Radius(changedCardRadius).
			Background(c.Theme().Background).Border(0.5, officialBorderL1(dark)).
			Label(preview.Title).Children(func() {
			ui.Row(c).FillWidth().Height(52).Padding(0, 16).AlignItems(ui.Center).Gap(12).Children(func() {
				fileTypeImage(c, "other", 16).TextColor(c.Theme().TextMuted)
				appText(c, preview.Title).FontSize(14).FontWeight(500).SingleLine().Grow(1).MinWidth(0)
				if iconButton(c, "close-outline-regular", officialText(c, "关闭")).Clicked() {
					open = false
				}
			})
			horizontalRule(c)
			ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&a.previewScroll).Children(func() {
				ui.Column(c).FillWidth().Padding(planPreviewPadT, planPreviewPadX, planPreviewPadB, planPreviewPadX).
					FontSize(planPreviewFont).LineHeight(planPreviewLine).Children(func() {
					markdown.View(c, preview.Markdown, a.markdownStyle())
				})
			})
		})
	})
	if !open {
		preview.Open = false
	}
}

// officialBorderL3 is --dsw-alias-border-l3 (design-platform.css:198, :350).
func officialBorderL3(dark bool) ui.Color {
	if dark {
		return ui.RGBA(255, 255, 255, 0.16)
	}
	return ui.RGBA(0, 0, 0, 0.12)
}
