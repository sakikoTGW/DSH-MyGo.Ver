package userquestions

import (
	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/plugins/shared/primitives"
)

// ReplyProps is everything the settled answer bubble renders
// (QuestionReplyBubble, QuestionReplyView.tsx:21-61).
type ReplyProps struct {
	// Data is the recorded batch.
	Data ReplyData
	// Locale selects the dictionary.
	Locale Language
	// Palette resolves the surface colors.
	Palette primitives.Palette
	// Copied reports whether the copy action just succeeded, so its label and
	// glyph flip.
	Copied bool
	// ContentWidth is the shared conversation content width; zero uses the
	// default.
	ContentWidth float32
	// AvailableWidth is the row's width the bubble's 82% cap measures against;
	// zero falls back to ContentWidth.
	AvailableWidth float32
	// OnCopy receives the clipboard text the user asked to copy.
	OnCopy func(text string)
}

// RenderReply renders one settled question batch right-aligned with its
// interaction row: the questions above their answers, the reply time, and the
// copy action (QuestionReplyView.tsx).
//
// The official bubble reuses the shared UserMessageBubble surface; this port
// paints the same right-aligned, fully visible bubble over the palette's
// second background layer because that primitive has no native counterpart.
func RenderReply(c *ui.Context, p ReplyProps) ui.Element {
	contentWidth := p.ContentWidth
	if contentWidth <= 0 {
		contentWidth = DefaultContentWidthPx
	}
	available := p.AvailableWidth
	if available <= 0 {
		available = contentWidth
	}
	row := ui.Column(c).FillWidth().AlignItems(ui.End).Gap(ReplyRowGap).
		Role(ui.RoleGroup).Label(Translate(p.Locale, KeyReplyLabel))
	row.Children(func() {
		bubbleWidth := ui.Column(c).MaxWidth(ReplyBubbleWidth(contentWidth, available)).Shrink(1)
		bubbleWidth.Children(func() {
			bubble := ui.Column(c).Gap(0).Padding(10, 14, 10, 14).Radius(primitives.RadiusLG).
				Background(p.Palette.BgLayer2).Border(0.5, p.Palette.BorderL1)
			bubble.Children(func() {
				if len(p.Data.Questions) == 0 {
					ui.Text(c, p.Data.Text).Wrap().
						FontSize(FieldFontSize).FixedLineHeight(FieldLineHeight).
						TextColor(p.Palette.LabelPrimary)
					return
				}
				for index, pair := range ReplyRows(p.Data, p.Locale) {
					pairColumn := ui.Column(c).Gap(ReplyQuestionGap)
					if index > 0 {
						pairColumn = pairColumn.Margin(ReplyPairGap, 0, 0, 0)
					}
					pairColumn.Children(func() {
						if pair.Header != "" && pair.Header != pair.Question {
							ui.Text(c, pair.Header).Wrap().MaxLines(1).
								FontSize(ReplyHeaderFontSize).FixedLineHeight(ReplyTimeLineHeight).
								TextColor(p.Palette.LabelSecondary)
						}
						ui.Text(c, pair.Question).Wrap().
							FontSize(FieldFontSize).FixedLineHeight(FieldLineHeight).
							TextColor(p.Palette.LabelSecondary)
						ui.Text(c, pair.Answer).Wrap().
							FontSize(FieldFontSize).FixedLineHeight(FieldLineHeight).
							TextColor(p.Palette.LabelPrimary).
							Margin(ReplyAnswerMarginTop, 0, 0, 0)
					})
				}
			})
		})
		actions := ui.Row(c).Gap(ReplyActionsGap).AlignItems(ui.Center).Height(ReplyActionsHeight).
			Padding(0, ReplyActionsPaddingRight, 0, 0)
		actions.Children(func() {
			ui.Text(c, ReplyTimeText(p.Data.TimeMillis)).Wrap().MaxLines(1).
				FontSize(ReplyTimeFontSize).FixedLineHeight(ReplyTimeLineHeight).
				TextColor(p.Palette.LabelTertiary).
				Padding(0, ReplyActionsPaddingRight, 0, 0)
			label := Shared(p.Locale, SharedCopy)
			if p.Copied {
				label = Shared(p.Locale, SharedCopied)
			}
			button := ui.ButtonBase(c).Size(ReplyActionSize, ReplyActionSize).
				Padding(ReplyActionPadding).Radius(primitives.RadiusSM).Shrink(0).
				Label(label).Tooltip(label)
			if button.Hovered() {
				button = button.Background(p.Palette.InteractiveBgHover)
			}
			button.Children(func() {
				ui.Box(c).Size(ReplyActionGlyph, ReplyActionGlyph).Shrink(0).Center().Children(func() {
					if p.Copied {
						cardGlyphBox(c, glyphCheck, ReplyActionGlyph, p.Palette.LabelSecondary)
						return
					}
					cardGlyphBox(c, glyphCopy, ReplyActionGlyph, p.Palette.LabelTertiary)
				})
			})
			if button.Clicked() && p.OnCopy != nil {
				p.OnCopy(ReplyClipboardText(p.Data, p.Locale))
			}
		})
	})
	return row
}
