package app

import (
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// planReviewQuestion mirrors planReviewOf in the official question composer:
// one question, no multi-select, at most two options and a named approval.
func planReviewQuestion(p *interaction) *questionForm {
	if len(p.Questions) != 1 {
		return nil
	}
	q := &p.Questions[0]
	if q.Intent == nil || q.Intent.Kind != "plan-review" || strings.TrimSpace(q.Detail) == "" || q.MultiSelect || len(q.Options) > 2 {
		return nil
	}
	for _, option := range q.Options {
		if option.Label == q.Intent.Approve {
			return q
		}
	}
	return nil
}

func planReviewSummary(plan string) (title, description string) {
	doc := parser.Parse(plan)
	for i := 1; i < doc.Len(); i++ {
		kind := doc.Block(i).Kind
		if kind != parser.Heading && kind != parser.Paragraph {
			continue
		}
		text := strings.TrimSpace(parser.PlainText(doc.Inlines(i)))
		if text == "" {
			continue
		}
		if title == "" {
			title = strings.SplitN(text, "\n", 2)[0]
		}
		if kind == parser.Paragraph {
			if text != title {
				description = text
			}
			break
		}
	}
	if title == "" {
		title = planTitle(plan)
	}
	return title, description
}

func (a *desktop) planReviewPanel(c *ui.Context, pending *interaction, q *questionForm) {
	dark := c.Theme().Dark
	title, description := planReviewSummary(q.Detail)
	_, height := c.Size()
	if height <= 0 {
		height = 800
	}
	ui.Column(c.Key("plan-review-"+pending.ID)).FillWidth().Radius(16).Clip().
		Border(0.5, officialBorderL2(dark)).Background(composerInputSurface(dark)).Label(q.Question).Children(func() {
		ui.Row(c).FillWidth().Padding(10, 16).Gap(8).AlignItems(ui.Center).
			Background(c.Theme().Warning.Alpha(.12)).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(c.Theme().Warning).Shrink(0)
			appText(c, officialStreamText(c, "计划审阅", "Plan review")).FontSize(13).FixedLineHeight(18)
			ui.Spacer(c)
			if actionCardOutlineButton(c, officialStreamText(c, "打开计划", "Open plan"), false).Clicked() {
				a.openQuestionPlanDocument(pending)
			}
		})
		ui.Column(c).FillWidth().Padding(12, 16, 8).Gap(4).Children(func() {
			appText(c, title).FontSize(15).FixedLineHeight(24).FontWeight(500).FillWidth().MaxLines(2)
			if description != "" {
				appText(c, description).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted).FillWidth().MaxLines(2)
			}
		})
		// The plan body scrolls independently; decisions stay outside the scroll.
		ui.Scroll(c.Key("plan-review-body")).FillWidth().MaxHeight(min(float32(300), height*.3)).Children(func() {
			ui.Column(c).FillWidth().Padding(0, 16, 12).FontSize(14).LineHeight(1.75).Children(func() {
				markdown.View(c, q.Detail, a.markdownStyle())
			})
		})
		if pending.Notice != "" {
			appText(c, pending.Notice).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Danger).FillWidth().Padding(0, 16)
		}
		ui.Row(c).FillWidth().Justify(ui.End).Padding(12, 16).Gap(8).Children(func() {
			if actionCardOutlineButton(c, officialStreamText(c, "要求修改", "Request changes"), pending.Submitting).Clicked() && !pending.Submitting {
				a.dismissPlanReview(pending)
			}
			if actionCardPrimaryButton(c, officialStreamText(c, "批准执行", "Approve and execute"), pending.Submitting).Clicked() && !pending.Submitting {
				q.Custom, q.Skipped = "", false
				for i := range q.Options {
					q.Options[i].Selected = q.Options[i].Label == q.Intent.Approve
				}
				a.respond(pending, "")
			}
		})
	})
}

func (a *desktop) dismissPlanReview(p *interaction) {
	a.dismissQuestionInteraction(p, "无法结束计划审阅")
}

func (a *desktop) finishPlanReviewDismiss(session string, p *interaction, hidden bool, err error) {
	a.finishQuestionDismiss(session, p, hidden, err, "无法结束计划审阅")
}

func (a *desktop) openQuestionPlanDocument(p *interaction) {
	q := planReviewQuestion(p)
	if q == nil {
		return
	}
	callID := q.Intent.CallID
	if callID == "" {
		callID = p.ID
	}
	a.openPlanPreview(submittedPlan{CallID: callID, Title: planTitle(q.Detail), Markdown: q.Detail})
}

// Each tab owns an immutable submitted document. Its resource stores the plan
// along with its call id so the existing sidebar persistence can restore it
// without a file read or dependence on the currently loaded history window.
func planDocumentResource(plan submittedPlan) string {
	values := url.Values{"callId": {plan.CallID}, "title": {plan.Title}, "markdown": {plan.Markdown}}
	return "plan://review?" + values.Encode()
}

func planDocumentFromTab(tab *rightbarTabRecord) submittedPlan {
	if tab == nil || tab.kind != "plan" {
		return submittedPlan{}
	}
	address, err := url.Parse(tab.resource)
	if err != nil || address.Scheme != "plan" || address.Host != "review" {
		return submittedPlan{}
	}
	values := address.Query()
	return submittedPlan{CallID: values.Get("callId"), Title: values.Get("title"), Markdown: values.Get("markdown")}
}

func (a *desktop) openPlanDocument(plan submittedPlan) bool {
	if !a.nativeWorkspaceAvailable() {
		return false
	}
	a.syncNativeWorkspace()
	if a.openRightbarRecord("plan", planDocumentResource(plan), false) == nil {
		return false
	}
	state := a.rightbarPanelOwner()
	if a.nativeWorkspace.sessions == nil {
		a.nativeWorkspace.sessions = map[string]*nativeWorkspaceSession{}
	}
	pane := a.nativeWorkspace.sessions[a.sessionID]
	if pane == nil {
		pane = &nativeWorkspaceSession{id: a.sessionID}
		a.nativeWorkspace.sessions[a.sessionID] = pane
	}
	pane.open = true
	a.rightbarDockSurface(state).SetExpanded(true)
	a.rightbarDockCommit(state)
	return true
}

func init() {
	registerRightbarTab(rightbarTabDefinition{
		Kind: "plan", ID: "@deepseek-ai/dsh-client-ui-plan", Title: "计划", Order: 45, Priority: "builtin",
		RetainText: func(a *desktop, c *ui.Context) string {
			return planDocumentFromTab(a.rightbarCurrentTab()).Title
		},
		Body: func(a *desktop, c *ui.Context) {
			tab := a.rightbarCurrentTab()
			plan := planDocumentFromTab(tab)
			if tab == nil || plan.Markdown == "" {
				appText(c, officialStreamText(c, "提交计划后会在这里打开", "Submitted plans open here")).TextColor(c.Theme().TextMuted)
				return
			}
			ui.Scroll(c).Fill().TrackScroll(&tab.document.scroll).Children(func() {
				ui.Column(c).FillWidth().Padding(planPreviewPadT, planPreviewPadX, planPreviewPadB, planPreviewPadX).
					FontSize(planPreviewFont).LineHeight(planPreviewLine).Children(func() {
					markdown.View(c, plan.Markdown, a.markdownStyle())
				})
			})
		},
	})
}
