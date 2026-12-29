package app

// The composer takeover cards for one pending human interaction. They port the
// official shared approval card (ui-approval ApprovalCard.tsx) and the question
// composer (ui-user-questions QuestionComposer.tsx), which both occupy the same
// seat above the input card instead of a full-width form block.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// questionRecommendSuffix is QuestionComposer.tsx's parseRecommendedLabel: the
// recommendation marker is display-only and never part of the answer value.
var questionRecommendSuffix = regexp.MustCompile(`(?i)\s*(?:\((?:recommended|推荐)\)|（(?:recommended|推荐)）)\s*$`)

func questionOptionCopy(label string) (string, bool) {
	if questionRecommendSuffix.MatchString(label) {
		return questionRecommendSuffix.ReplaceAllString(label, ""), true
	}
	return label, false
}

// decisionChoice is the choice id of one approval decision, or "" when the card
// offers none (a shared card may omit the allow action).
func decisionChoice(pending *interaction, id string) string {
	for _, choice := range pending.Choices {
		if choice.ID == id {
			return choice.ID
		}
	}
	return ""
}

func (a *desktop) approvalCardView(c *ui.Context, pending *interaction) {
	a.approvalDecisionCardView(c, pending, func(id string) { a.respond(pending, id) })
}

func (a *desktop) approvalDecisionCardView(c *ui.Context, pending *interaction, decide func(string)) {
	warn := c.Theme().Warning
	dark := c.Theme().Dark
	title := strings.TrimSpace(pending.Text)
	if title == "" {
		tool := pending.ToolName
		if tool == "" {
			tool = strings.TrimPrefix(pending.Label, "DSH 请求授权 · ")
		}
		if tool == "" {
			title = "工具请求越权执行"
		} else {
			title = "工具 " + tool + " 请求越权执行"
		}
	}
	card := ui.Column(c).FillWidth().MinHeight(0).Radius(16).Clip().
		Border(1, warn.Alpha(.55)).Background(composerInputSurface(dark)).
		Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .12)).
		Focusable()
	keyboard := approvalKeyboardScope(c, card, pending, decide)
	card.Children(func() {
		// ApprovalPanel.module.css .strip: warn tertiary fill, 10/16 inset,
		// 13/18 warn ink and the shared 8px state dot.
		ui.Row(c).FillWidth().Shrink(0).Padding(10, 16).Gap(8).AlignItems(ui.Center).
			Background(warn.Alpha(.12)).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(warn).Shrink(0)
			appText(c, officialText(c, "等待审批")).FontSize(13).FixedLineHeight(18).TextColor(warn)
		})
		// .body: 12/16/0, gap 6, the 15/24 500 headline and 13/20 description.
		// ApprovalPanel.module.css keeps this body independently scrollable so
		// long correlated commands never push the decision row below the card.
		ui.Scroll(c.Key("approval-body-" + pending.ID)).FillWidth().MinHeight(0).MaxHeight(composerDraftMaxHeight).KeepScrollbars(true).
			Focusable().Label("审批命令详情").HandleInput(keyboard.body).Children(func() {
			ui.Column(c).FillWidth().Gap(6).Padding(12, 16, 0).Children(func() {
				appText(c, title).FontSize(15).FixedLineHeight(24).FontWeight(500).FillWidth()
				// conversation.approval.detail (ApprovalCommand.tsx): the shell or
				// terminal text the correlated tool call carries.
				if command := a.approvalToolCommand(pending.ID); command != "" {
					appText(c, command).Font(a.chatFonts().codeFamily).FontSize(13).
						FixedLineHeight(20).TextColor(c.Theme().TextMuted).FillWidth()
				}
			})
		})
		// .actionRow: 14/16 inset, right-aligned outline reject + primary allow.
		ui.Row(c).FillWidth().Shrink(0).Justify(ui.End).Gap(8).Padding(14, 16).Children(func() {
			for i, choice := range pending.Choices {
				var button ui.Element
				if i == 0 {
					button = actionCardOutlineButton(c, choice.Label, pending.Submitting)
				} else {
					button = actionCardPrimaryButton(c, choice.Label, pending.Submitting)
				}
				button.HandleInput(keyboard.buttonEscape)
				if button.Clicked() && !pending.Submitting {
					decide(choice.ID)
				}
			}
		})
	})
}

type questionCopyField struct {
	open      bool
	width     float32
	text      string
	font      ui.Font
	direction ui.Direction
	lines     int
}

type questionCopyLayout struct {
	viewport, tracks [2]float32
	font, language   string
	direction        ui.Direction
	minimized        bool
}

type questionCopyDisclosure struct {
	pending   *interaction
	page      int
	layout    questionCopyLayout
	cardWidth float32
	ready     bool
	settling  bool
	retries   int
	title     questionCopyField
	options   map[int]*questionCopyField
}

// begin waits for committed geometry before narrowing copy. A new viewport or
// parent track may need two builds; an absent width keeps the full-text fallback.
func (s *questionCopyDisclosure) begin(c *ui.Context, card ui.Element, pending *interaction, tracks [2]float32) {
	if s.pending != pending || s.page != pending.Page {
		*s = questionCopyDisclosure{pending: pending, page: pending.Page, options: map[int]*questionCopyField{}}
	}
	width, height := c.Size()
	layout := questionCopyLayout{viewport: [2]float32{width, height}, tracks: tracks,
		font: c.Theme().Font, language: c.Locale(), direction: c.Direction(), minimized: pending.Minimized}
	changed := layout != s.layout
	if changed {
		s.layout, s.settling, s.retries = layout, true, 2
	}
	if committed := card.LayoutBounds().W; committed != s.cardWidth {
		if !s.settling {
			s.settling, s.retries = true, 2
		}
		s.cardWidth, changed = committed, true
	}
	s.ready = !changed && s.cardWidth > 0
	if s.ready {
		s.settling = false
	}
	if changed && s.retries > 0 {
		s.retries--
		c.Invalidate()
	}
}

func (s *questionCopyDisclosure) description(index int) *questionCopyField {
	if s.options[index] == nil {
		s.options[index] = &questionCopyField{}
	}
	return s.options[index]
}

// overflow counts shaped soft lines at the field's actual committed width.
// Neither the card's width nor a character count stands in for this probe.
func (s *questionCopyDisclosure) overflow(c *ui.Context, probe ui.Element, field *questionCopyField, text string, font ui.Font, budget int) bool {
	width := probe.LayoutBounds().W
	if !s.ready || width <= 0 {
		return false
	}
	if field.width != width || field.text != text || field.font != font || field.direction != c.Direction() {
		field.width, field.text, field.font, field.direction = width, text, font, c.Direction()
		field.lines = len(ui.ShapeRichTextWith([]ui.Span{{Text: text}}, font, ui.TextShape{Width: width, Direction: field.direction}).Lines())
	}
	return field.lines > budget
}

func questionCopyPreview(c *ui.Context, text string, font ui.Font, field *questionCopyField, budget int, overflow bool, color ui.Color) {
	preview := ui.Column(c).FillWidth().Shrink(0)
	if overflow && !field.open {
		visible := float32(budget - 1)
		preview.Height(visible * font.Size * font.LineHeight).Clip()
		opaque := ui.RGB(0, 0, 0)
		fade := ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: opaque, At: 0}, {Color: opaque, At: max(0, (field.width-56)/field.width)},
			{Color: ui.Transparent, At: max(0, (field.width-28)/field.width)}, {Color: ui.Transparent, At: 1},
		}}
		if budget == 3 {
			// The title's first line stays solid; only the final visible line fades.
			preview.Masks(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: opaque, At: 0}, {Color: opaque, At: .5}, {Color: ui.Transparent, At: .5}, {Color: ui.Transparent, At: 1},
			}}}, ui.Mask{Image: fade})
		} else {
			preview.MaskLinearGradient(fade)
		}
	}
	preview.Children(func() {
		appText(c, text).Font(font.Family).FontSize(font.Size).FixedLineHeight(font.Size * font.LineHeight).
			FontWeight(font.Weight).TextColor(color).FillWidth().Shrink(0)
	})
}

func questionCopyToggle(c *ui.Context, field *questionCopyField) ui.Element {
	chevron, label := "chevron-down-outline-regular", officialText(c, "展开")
	if field.open {
		chevron, label = "chevron-up-outline-regular", officialText(c, "收起")
	}
	toggle := iconButton(c, chevron, label).Size(24, 24).Expanded(field.open)
	if toggle.Clicked() {
		field.open = !field.open
		c.Invalidate()
	}
	return toggle
}

func (a *desktop) questionCardView(c *ui.Context, pending *interaction) {
	if q := computerUseQuestion(pending); q != nil {
		a.computerUseQuestionCard(c, pending, q, func() { a.respond(pending, "") })
		return
	}
	if q := planReviewQuestion(pending); q != nil {
		a.planReviewPanel(c, pending, q)
		return
	}
	a.questionFormCardView(c, pending, func() { a.respond(pending, "") })
}

func (a *desktop) questionFormCardView(c *ui.Context, pending *interaction, submit func()) {
	if len(pending.Questions) == 0 {
		return
	}
	if pending.Page < 0 {
		pending.Page = 0
	}
	if pending.Page >= len(pending.Questions) {
		pending.Page = len(pending.Questions) - 1
	}
	page := pending.Page
	q := &pending.Questions[page]
	dark := c.Theme().Dark
	last := page == len(pending.Questions)-1
	card := ui.Column(c.Key(pending)).FillWidth().MinHeight(0).Radius(16).Clip().
		Border(0.5, officialBorderL2(dark)).Background(composerInputSurface(dark)).
		Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .12))
	copies := ui.Local(card, "question-copy", func() questionCopyDisclosure { return questionCopyDisclosure{} })
	copies.begin(c, card, pending, [2]float32{a.sidebarWidth(c), a.rightbarColumnWidth(c)})
	card.Children(func() {
		// .header: 20/20/0/24. The eyebrow (or the question title while
		// collapsed) leads; the countdown, 「慢慢回答」, collapse and close
		// actions trail, as QuestionComposer's headerActions.
		ui.Row(c).FillWidth().Shrink(0).Padding(20, 20, 0, 24).Gap(16).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				if pending.Minimized {
					appText(c, q.Question).FontSize(16).FixedLineHeight(22).
						FontWeight(500).MaxLines(2)
				} else if q.Header != "" {
					appText(c, q.Header).FontSize(11).FixedLineHeight(16).
						TextColor(c.Theme().TextMuted).SingleLine()
				}
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				if status := questionWaitStatusAt(pending, c.Now()); status != "" {
					appText(c, status).FontSize(12).FixedLineHeight(24).
						TextColor(c.Theme().TextMuted).Shrink(0)
				}
				if pending.Timed && !pending.Held && !pending.Continued && !pending.Engaged {
					if take := actionCardOutlineButton(c, "慢慢回答", false); take.Clicked() {
						holdQuestionWait(pending)
						a.scheduleQuestionCountdown(pending)
						c.Invalidate()
					}
				}
				chevron, label := "chevron-down-outline-regular", "收起问题卡片"
				if pending.Minimized {
					chevron, label = "chevron-up-outline-regular", "展开问题卡片"
				}
				minimize := iconButton(c, chevron, label)
				minimize.Size(24, 24).Disabled(pending.Submitting)
				if minimize.Clicked() && !pending.Submitting {
					if setQuestionFocus(pending, false, c.Now()) {
						a.scheduleQuestionCountdown(pending)
					}
					pending.Minimized = !pending.Minimized
					c.Invalidate()
				}
				close := iconButton(c, "close-outline-regular", "收起问题面板")
				close.Size(24, 24).Disabled(pending.Submitting)
				if close.Clicked() && !pending.Submitting {
					if setQuestionFocus(pending, false, c.Now()) {
						a.scheduleQuestionCountdown(pending)
					}
					a.dismissQuestionInteraction(pending, "无法关闭问题")
					c.Invalidate()
				}
			})
		})
		if pending.Minimized {
			return
		}
		// .body: the 16/22 title, detail, then one option row per choice. The
		// official card caps itself against the viewport and scrolls this body
		// so the header and footer actions stay reachable (QuestionComposer
		// .card max-height min(60vh, 520px), .body overflow-y auto).
		answerSurface := ui.Scroll(c).FillWidth().MinHeight(0).MaxHeight(380).KeepScrollbars(true)
		a.questionWaitFocus(c, answerSurface, pending)
		answerSurface.Children(func() {
			ui.Column(c.Key(q)).FillWidth().Padding(0, 24).Gap(4).Children(func() {
				titleFont := ui.Font{Family: c.Theme().Font, Size: 16, Weight: 500, LineHeight: 22.0 / 16, Lang: c.Locale()}
				title := ui.Column(c.Key("question-copy-title")).FillWidth().Shrink(0).Margin(5, 0, 0, 0)
				titleOverflow := copies.overflow(c, title, &copies.title, q.Question, titleFont, 3)
				if titleOverflow && copies.title.open {
					title.Padding(0, 0, 24)
				}
				title.Children(func() {
					questionCopyPreview(c, q.Question, titleFont, &copies.title, 3, titleOverflow, c.Theme().Text)
					if titleOverflow {
						questionCopyToggle(c, &copies.title).Absolute().Right(-4).Bottom(-1)
					}
				})
				if q.Detail != "" {
					ui.Column(c).FillWidth().FontSize(13).FixedLineHeight(20).Children(func() {
						markdown.View(c, q.Detail, a.markdownStyle())
					})
				}
				ui.Column(c).FillWidth().Gap(1).Padding(4, 0).Children(func() {
					for i := range q.Options {
						option := &q.Options[i]
						label, recommended := questionOptionCopy(option.Label)
						selected := option.Selected
						field := copies.description(i)
						outer := ui.Column(c.Key("question-copy-option-" + strconv.Itoa(i))).FillWidth().Shrink(0)
						outer.Children(func() {
							row := ui.ButtonBase(c).Row().FillWidth().MinHeight(40).
								Padding(8, 12, 8, 8).Gap(8).AlignItems(ui.Start).Radius(8).
								Label(label).Cursor(ui.CursorPointer).Disabled(pending.Submitting)
							// Claim Enter only within the choice; its sibling disclosure
							// must never submit or auto-advance an answer.
							row.OnShortcut(0, ui.KeyEnter, func() {
								if !pending.Submitting {
									submit()
								}
							})
							if selected {
								row.Background(c.Theme().SurfaceHover).Border(0.5, officialBorderL2(dark))
							} else if outer.Hovered() {
								row.Background(c.Theme().SurfaceHover)
							}
							descriptionOverflow := false
							row.Children(func() {
								if q.MultiSelect {
									questionCheckbox(c, selected, dark)
								} else {
									questionNumber(c, i+1, dark)
								}
								ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
									ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
										appText(c, label).FontSize(14).FixedLineHeight(24).FontWeight(500)
										if recommended {
											appText(c, officialText(c, "推荐")).FontSize(11).FixedLineHeight(18).
												Padding(0, 4).Radius(4).Background(c.Theme().Accent.Alpha(.14)).
												TextColor(c.Theme().Accent).FontWeight(600)
										}
									})
									if option.Description != "" {
										font := ui.Font{Family: c.Theme().Font, Size: 13, Weight: 400, LineHeight: 20.0 / 13, Lang: c.Locale()}
										probe := ui.Column(c.Key("question-copy-description")).FillWidth().Shrink(0)
										descriptionOverflow = copies.overflow(c, probe, field, option.Description, font, 2)
										probe.Children(func() {
											questionCopyPreview(c, option.Description, font, field, 2, descriptionOverflow, c.Theme().TextMuted)
										})
									}
								})
							})
							if descriptionOverflow {
								if field.open {
									row.Padding(8, 12, 32, 8)
								}
								questionCopyToggle(c, field).Absolute().Right(8).Bottom(6)
							}
							if row.Clicked() && !pending.Submitting {
								engageQuestionWait(pending, c.Now())
								a.scheduleQuestionCountdown(pending)
								q.Skipped = false
								if q.MultiSelect {
									option.Selected = !selected
								} else {
									for k := range q.Options {
										q.Options[k].Selected = k == i
									}
									q.Custom = ""
									if !last {
										pending.Page = page + 1
									}
								}
								pending.Notice = ""
								c.Invalidate()
							}
						})
					}
				})
				if len(q.Options) == 0 {
					a.questionAnswerField(c, pending, q, page, last, true, submit)
				} else {
					// Option questions keep their inline custom-answer row.
					row := ui.Row(c).FillWidth().MinHeight(40).Padding(8, 12, 8, 8).
						Gap(8).AlignItems(ui.Start).Radius(8)
					if q.Custom != "" {
						row.Background(c.Theme().SurfaceHover)
					}
					row.Children(func() {
						if q.MultiSelect {
							questionCheckbox(c, q.Custom != "", dark)
						} else {
							ui.Box(c).Size(20, 20).Center().Radius(4).
								Background(surfaceSelector(dark)).Shrink(0).Children(func() {
								glyph(c, "edit-outline-regular", 12).TextColor(c.Theme().TextMuted)
							})
						}
						a.questionAnswerField(c, pending, q, page, last, false, submit)
					})
				}
				if pending.Notice != "" {
					appText(c, pending.Notice).FontSize(13).FixedLineHeight(20).
						TextColor(c.Theme().Danger).FillWidth()
				}
			})
		})
		// .footer: the pager on the leading side, then Skip and the
		// continue/submit action.
		ui.Row(c).FillWidth().Shrink(0).Padding(14, 20, 14, 20).Gap(8).AlignItems(ui.Center).Children(func() {
			prev := iconButton(c, "chevron-left-outline-regular", "上一题")
			prev.Disabled(page == 0 || pending.Submitting)
			if prev.Clicked() && page > 0 {
				pending.Page = page - 1
				pending.Notice = ""
				c.Invalidate()
			}
			appText(c, fmt.Sprintf("%d / %d", page+1, len(pending.Questions))).FontSize(14).
				FixedLineHeight(24).FontWeight(500).TextColor(c.Theme().TextMuted)
			next := iconButton(c, "chevron-right-outline-regular", "下一题")
			next.Disabled(last || pending.Submitting)
			if next.Clicked() && !last {
				pending.Page = page + 1
				pending.Notice = ""
				c.Invalidate()
			}
			ui.Spacer(c)
			if skip := actionCardOutlineButton(c, "跳过", pending.Submitting); skip.Clicked() && !pending.Submitting {
				engageQuestionWait(pending, c.Now())
				a.scheduleQuestionCountdown(pending)
				q.Skipped = true
				q.Custom = ""
				for k := range q.Options {
					q.Options[k].Selected = false
				}
				pending.Notice = ""
				if last {
					submit()
				} else {
					pending.Page = page + 1
				}
				c.Invalidate()
			}
			label := "下一题"
			if last {
				label = "提交回答"
			}
			answered := strings.TrimSpace(q.Custom) != "" || questionOptionSelected(q)
			action := actionCardPrimaryButton(c, label, pending.Submitting || !answered)
			if action.Clicked() && !pending.Submitting {
				if last {
					submit()
				} else if answered {
					pending.Page = page + 1
					pending.Notice = ""
					c.Invalidate()
				}
			}
		})
	})
}

// dismissQuestionInteraction lets the Host distinguish keyed hide from waterfall
// cancellation. The visible request stays locked until that reply is confirmed.
func (a *desktop) dismissQuestionInteraction(p *interaction, failure string) {
	if p == nil || p.Submitting {
		return
	}
	session, client := a.sessionID, a.client
	if client == nil {
		a.finishQuestionDismiss(session, p, false, errors.New("DSH 未连接"), failure)
		return
	}
	p.Submitting = true
	p.Notice = ""
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		hidden, err := client.DismissQuestion(ctx, session, p.ID)
		a.onRuntimeUI(func() {
			if a.client != client {
				err = errors.New("DSH 连接已变更，关闭操作未确认")
			}
			a.finishQuestionDismiss(session, p, hidden, err, failure)
		})
	}()
}

func (a *desktop) finishQuestionDismiss(session string, p *interaction, hidden bool, err error, failure string) {
	if p == nil {
		return
	}
	if a.findInteraction(session, p.ID) != p {
		if err == nil && a.sessionID == session {
			a.focusInput = true
		}
		return
	}
	p.Submitting = false
	if err != nil {
		p.Notice = failure + "：" + err.Error()
		a.notice = p.Notice
		a.scheduleQuestionCountdown(p)
		return
	}
	p.Notice = ""
	a.notice = ""
	if a.sessionID == session {
		a.focusInput = true
	}
	if hidden {
		p.Hidden = true
		a.promoteVisibleInteraction(session)
		a.scheduleQuestionCountdown(p)
		return
	}
	if p.countdown != nil {
		p.countdown.Stop()
		p.countdown = nil
	}
	a.resolveInteraction(session, p.ID)
}

// pendingQuestionFor finds the Session's live question card for one tool call,
// which reopens from that call's transcript row after a hide.
func (a *desktop) pendingQuestionFor(callID string) *interaction {
	p := a.findInteraction(a.sessionID, callID)
	if p != nil && len(p.Questions) > 0 {
		return p
	}
	return nil
}

func (a *desktop) approvalToolCommand(callID string) string {
	if callID == "" {
		return ""
	}
	for _, message := range a.transcript.rows {
		tool := message.Tool
		if tool == nil || tool.CallID != callID {
			continue
		}
		if shortToolName(tool.Name) == "terminal_send" {
			var args struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(tool.Args, &args) == nil {
				return strings.TrimSpace(args.Text)
			}
			return ""
		}
		if isTerminalTool(tool.Name) {
			return strings.TrimSpace(toolCommand(tool))
		}
		return ""
	}
	return ""
}

func questionOptionSelected(q *questionForm) bool {
	for _, option := range q.Options {
		if option.Selected {
			return true
		}
	}
	return false
}

func questionNumber(c *ui.Context, number int, dark bool) {
	ui.Box(c).Size(20, 20).Center().Radius(4).Shrink(0).
		Background(surfaceSelector(dark)).Children(func() {
		appText(c, strconv.Itoa(number)).FontSize(12).FixedLineHeight(18).
			FontWeight(500).TextColor(c.Theme().TextMuted)
	})
}

func questionCheckbox(c *ui.Context, checked bool, dark bool) {
	box := ui.Box(c).Size(14, 14).Center().Radius(4).Shrink(0)
	if checked {
		box.Background(c.Theme().Text).Children(func() {
			glyph(c, "check-outline-regular", 12).TextColor(c.Theme().Background)
		})
	} else {
		box.Border(0.5, officialBorderL3(dark))
	}
}
