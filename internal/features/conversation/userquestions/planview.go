package userquestions

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/plugins/shared/primitives"
)

// PlanReviewProps is everything the plan-review takeover renders
// (PlanReviewPanelProps, PlanReviewPanel.tsx:8-10).
type PlanReviewProps struct {
	// Pending is the card's carrier, which supplies the request key and the
	// dismissal.
	Pending *PendingQuestion
	// Review is the narrowed plan review.
	Review PlanReview
	// Busy freezes the decision buttons while a send is in flight.
	Busy bool
	// Feedback is the already-localized error line; empty shows nothing.
	Feedback string
	// Locale selects the dictionary.
	Locale Language
	// Palette resolves the surface colors.
	Palette primitives.Palette
	// MaxWidth is the resolved content width; zero uses the default.
	MaxWidth float32
	// OnDiscuss asks for changes: the panel is dismissed back to the composer.
	OnDiscuss func()
	// OnApprove answers with the approve label.
	OnApprove func()
	// RenderActions renders the `conversation.plan-review.actions` child list;
	// nil renders no actions.
	RenderActions func(c *ui.Context)
}

// RenderPlanReview renders the plan decision card (PlanReviewPanel.tsx:29-91):
// a tinted header strip naming the plan, a summary of the plan markdown, and a
// footer with the feedback line and the discuss/approve decisions.
func RenderPlanReview(c *ui.Context, p PlanReviewProps) ui.Element {
	colors := ResolveColors(p.Palette)
	maxWidth := p.MaxWidth
	if maxWidth <= 0 {
		maxWidth = DefaultContentWidthPx
	}
	t := func(key Key) string { return Translate(p.Locale, key) }
	title, description := MarkdownSummary(p.Review.Plan)

	frame := ui.Column(c).FillWidth().AlignItems(ui.Center).
		Padding(FramePaddingTop, FrameSidePadding, FramePaddingBottom, FrameSidePadding)
	card := ui.Column(c).WidthPercent(100).MaxWidth(maxWidth).Busy(p.Busy).
		Radius(primitives.RadiusXL).Background(colors.CardBackground).
		Border(0.5, p.Palette.BorderL2).Shadow(0, 3, 8, 0, colors.ShadowSoft).Clip().
		Label(p.Review.Question)
	frame.Children(func() {
		card.Children(func() {
			strip := ui.Row(c).FillWidth().Gap(PlanStripGap).AlignItems(ui.Center).Shrink(0).
				Padding(PlanStripPaddingY, PlanStripPaddingX, PlanStripPaddingY, PlanStripPaddingX).
				Background(colors.WarnStripBackground)
			strip.Children(func() {
				state := primitives.StateDotWarning
				if p.Busy {
					state = primitives.StateDotOngoing
				}
				primitives.StateDot(c, p.Palette, primitives.StateDotProps{State: state})
				ui.Text(c, t(KeyPlanHeader)).Wrap().MaxLines(1).
					FontSize(PlanStripFontSize).FixedLineHeight(PlanStripLineHeight).
					TextColor(colors.WarnStripText)
				if p.RenderActions != nil {
					actions := ui.Row(c).Grow(1).Justify(ui.End).AlignItems(ui.Center)
					actions.Children(func() { p.RenderActions(c) })
				}
			})
			summary := ui.Column(c).Padding(PlanSummaryPaddingTop, PlanSummaryPaddingX, PlanSummaryPaddingBottom, PlanSummaryPaddingX)
			summary.Children(func() {
				ui.Text(c, title).MaxLines(1).Ellipsis("…").Wrap().
					FontSize(PlanTitleFontSize).FixedLineHeight(PlanTitleLineHeight).
					FontWeight(500).TextColor(p.Palette.LabelPrimary)
				if description != "" {
					ui.Text(c, description).Wrap().MaxLines(PlanDescriptionLines).
						FontSize(PlanDescriptionFontSize).FixedLineHeight(PlanDescriptionLineHeight).
						TextColor(p.Palette.LabelSecondary).
						Margin(PlanDescriptionMarginTop, 0, 0, 0)
				}
			})
			footer := ui.Row(c).FillWidth().Gap(PlanFooterGap).AlignItems(ui.Center).Shrink(0).
				Padding(PlanFooterPaddingTop, PlanFooterPaddingX, PlanFooterPaddingBottom, PlanFooterPaddingX)
			footer.Children(func() {
				status := ui.Box(c).Grow(1).Role(ui.RoleStatus)
				status.Children(func() {
					if p.Feedback != "" {
						ui.Text(c, p.Feedback).Wrap().
							FontSize(FeedbackFontSize).FixedLineHeight(FeedbackLineHeight).
							TextColor(p.Palette.StateErrorPrimary)
					}
				})
				actions := ui.Row(c).Gap(PlanActionsGap).AlignItems(ui.Center).Shrink(0)
				actions.Children(func() {
					primitives.Button(c, p.Palette, primitives.ButtonProps{
						Label: t(KeyPlanDiscuss), Variant: primitives.ButtonOutline,
						Disabled: p.Busy, OnClick: p.OnDiscuss,
					})
					approve := primitives.ButtonProps{
						Label: t(KeyPlanApprove), Variant: primitives.ButtonPrimary,
						Disabled: p.Busy, OnClick: p.OnApprove,
					}
					if strings.TrimSpace(p.Review.Approve.Description) != "" {
						approve.Tooltip = p.Review.Approve.Description
					}
					primitives.Button(c, p.Palette, approve)
				})
			})
		})
	})
	return frame
}
