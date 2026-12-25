package userquestions

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/plugins/shared/primitives"
)

// CardProps is everything the question card renders. The card is one pure
// function of these values: the draft, the busy flag and the feedback live with
// the caller, exactly as QuestionFlow keeps them in component state while the
// carrier owns the request (QuestionComposer.tsx:153-729).
type CardProps struct {
	// Pending is the card's carrier; it supplies the questions, the review
	// record and the dismissal.
	Pending *PendingQuestion
	// Progress is the navigation position and the drafts of the request.
	Progress DraftProgress
	// Snapshot is the carrier's current observable state.
	Snapshot Snapshot
	// Review renders a read-only card built from a settled call's transcript.
	Review bool
	// Busy freezes the answer surface while a submission is in flight.
	Busy bool
	// Minimized collapses the card to its header strip.
	Minimized bool
	// Feedback is the already-localized status line; empty shows nothing.
	Feedback string
	// Locale selects the dictionary.
	Locale Language
	// Palette resolves the surface colors.
	Palette primitives.Palette
	// MaxWidth is the resolved content width; zero uses the default.
	MaxWidth float32
	// ViewportHeight is the conversation column height the card caps against;
	// zero uses the 520 DIP cap.
	ViewportHeight float32
	// OnChoose applies one option click, with the raw answer label.
	OnChoose func(label string)
	// OnCustom applies one free-text edit.
	OnCustom func(text string)
	// OnContinue submits or advances, as the submit/next/Enter action does.
	OnContinue func()
	// OnSkip skips the current question.
	OnSkip func()
	// OnPrev and OnNext move the pager.
	OnPrev func()
	OnNext func()
	// OnToggleMinimize collapses or expands the card.
	OnToggleMinimize func()
	// OnDismiss closes the panel, or cancels an unnamed request.
	OnDismiss func()
	// OnTakeTime stops the countdown and waits indefinitely.
	OnTakeTime func()
}

// RenderCard renders the question card (QuestionFlow, QuestionComposer.tsx).
//
// The header carries the question's eyebrow, the foreground wait status and the
// minimize/close controls; the body carries the question copy, its options (one
// radio group, a checkbox group, or a framed free-text field when the asker
// offered no options), and the read-only skip note; the footer carries the
// pager, the status line and the skip/submit actions. A minimized card is the
// header strip plus its clamped title.
func RenderCard(c *ui.Context, p CardProps) ui.Element {
	frame := ui.Column(c).FillWidth().AlignItems(ui.Center).
		Padding(FramePaddingTop, FrameSidePadding, FramePaddingBottom, FrameSidePadding)
	if p.Pending == nil || len(p.Pending.Questions()) == 0 {
		return frame
	}
	questions := p.Pending.Questions()
	index := p.Progress.Index
	if index < 0 || index >= len(questions) {
		index = 0
	}
	question := questions[index]
	var draft DraftAnswer
	if index < len(p.Progress.Drafts) {
		draft = p.Progress.Drafts[index]
	}
	locked := p.Busy || p.Review
	colors := ResolveColors(p.Palette)
	maxWidth := p.MaxWidth
	if maxWidth <= 0 {
		maxWidth = DefaultContentWidthPx
	}
	t := func(key Key) string { return Translate(p.Locale, key) }

	card := ui.Column(c).WidthPercent(100).MaxWidth(maxWidth).MaxHeight(CardMaxHeight(p.ViewportHeight)).
		Padding(0, 0, CardPaddingBottom, 0).Radius(primitives.RadiusXL).
		Background(colors.CardBackground).Border(0.5, colors.CardStroke).
		Shadow(0, 3, 8, 0, colors.ShadowSoft).Clip()

	frame.Children(func() {
		card.Children(func() {
			cardHeader(c, p, question, t)
			if p.Minimized {
				return
			}
			body := ui.Column(c).Grow(1).Shrink(1).ScrollbarAxes(false, true).Scrollbars(true)
			body.Children(func() {
				questionTitle(c, p.Palette, question)
				if strings.TrimSpace(question.Detail) != "" {
					ui.Text(c, question.Detail).Wrap().MaxLines(DescriptionLines).
						FontSize(DescriptionFontSize).FixedLineHeight(DescriptionLineHeight).
						TextColor(p.Palette.LabelTertiary).
						Padding(0, DetailMarginX, DetailMarginBottom, DetailMarginX)
				}
				options := ui.Column(c).Gap(OptionsGap).Margin(OptionsMarginTop, 0, 0, 0).
					Padding(OptionsPaddingY, OptionsPaddingX)
				options.Children(func() {
					for optionIndex, option := range question.Options {
						optionRow(c, optionRowProps{
							palette:  p.Palette,
							colors:   colors,
							locale:   p.Locale,
							question: question,
							option:   option,
							number:   optionIndex + 1,
							selected: containsLabel(draft.Selected, option.Label),
							locked:   locked,
							onChoose: p.OnChoose,
						})
					}
					if p.Review && draft.Skipped {
						ui.Text(c, t(KeyReviewSkipped)).Wrap().
							FontSize(OptionLabelFontSize).FixedLineHeight(OptionLabelLineHeight).
							TextColor(p.Palette.LabelTertiary).
							Padding(ReviewNotePaddingY, ReviewNotePaddingX, ReviewNotePaddingY, ReviewNotePaddingX)
					}
					// A review card keeps the free-text field only when the
					// recorded answer used it (QuestionComposer.tsx:632-681).
					if p.Review && draft.Custom == "" {
						return
					}
					customAnswerRow(c, customRowProps{
						palette:    p.Palette,
						question:   question,
						draft:      draft,
						locked:     locked,
						locale:     p.Locale,
						onCustom:   p.OnCustom,
						onContinue: p.OnContinue,
					})
				})
			})
			cardFooter(c, footerProps{
				palette:    p.Palette,
				locale:     p.Locale,
				review:     p.Review,
				index:      index,
				total:      len(questions),
				draft:      draft,
				busy:       p.Busy,
				canSubmit:  p.Snapshot.Channel != ChannelNone,
				feedback:   p.Feedback,
				onPrev:     p.OnPrev,
				onNext:     p.OnNext,
				onSkip:     p.OnSkip,
				onContinue: p.OnContinue,
			})
		})
	})
	return frame
}

// cardHeader renders the header strip: eyebrow, wait status, and controls.
func cardHeader(c *ui.Context, p CardProps, question Question, t func(Key) string) {
	paddingTop, paddingRight, paddingBottom, paddingLeft := HeaderPaddingTop, HeaderPaddingRight, float32(0), HeaderPaddingLeft
	if p.Minimized {
		paddingBottom = MinimizedHeaderPaddingBottom
	}
	header := ui.Row(c).FillWidth().Gap(HeaderGap).AlignItems(ui.Start).Shrink(0).
		Padding(paddingTop, paddingRight, paddingBottom, paddingLeft)
	header.Children(func() {
		heading := ui.Column(c).Grow(1).Gap(EyebrowMarginBottom)
		heading.Children(func() {
			if question.Header != "" {
				ui.Text(c, question.Header).Wrap().MaxLines(1).
					FontSize(EyebrowFontSize).FixedLineHeight(EyebrowLineHeight).
					TextColor(p.Palette.LabelTertiary)
			}
			if p.Minimized {
				ui.Text(c, question.Question).Wrap().MaxLines(MinimizedTitleLines).Role(ui.RoleHeading).
					FontSize(CompactTitleFontSize).FixedLineHeight(CompactTitleLineHeight).
					FontWeight(TitleFontWeight).TextColor(p.Palette.LabelPrimary)
			}
		})
		actions := ui.Row(c).Gap(HeaderActionsGap).AlignItems(ui.Center).Shrink(0).Justify(ui.End)
		actions.Children(func() {
			countdown := p.Snapshot.Countdown
			wait := p.Snapshot.WaitState
			showCountdown := countdown != nil && wait != WaitWaiting && wait != WaitEditing && wait != WaitContinued
			if showCountdown {
				remaining := countdown.Remaining.Milliseconds()
				ui.Text(c, CountdownText(p.Locale, remaining, countdown.Running)).Wrap().MaxLines(1).
					FontSize(WaitStatusFontSize).FixedLineHeight(WaitStatusLineHeight).
					TextColor(p.Palette.LabelSecondary)
				primitives.Button(c, p.Palette, primitives.ButtonProps{
					Label: t(KeyWaitTakeTime), Variant: primitives.ButtonOutline,
					Disabled: p.Busy, OnClick: p.OnTakeTime,
				})
			}
			if p.Snapshot.State == StateContinued {
				waitStatus(c, p.Palette, t(KeyWaitContinued))
			}
			if countdown != nil && (wait == WaitWaiting || wait == WaitEditing) {
				waitStatus(c, p.Palette, t(KeyWaitHeld))
			}
			if p.Review {
				waitStatus(c, p.Palette, t(KeyReviewStatus))
			}
			minimizeKey := KeyNavMinimize
			if p.Minimized {
				minimizeKey = KeyNavMaximize
			}
			iconButton(c, p.Palette, cardGlyphFor(p.Minimized), 18, t(minimizeKey), t(minimizeKey), p.Busy, p.OnToggleMinimize)
			dismissKey := KeyNavClose
			if p.Pending.Dismissal() == DismissCancel {
				dismissKey = KeyNavCancel
			}
			iconButton(c, p.Palette, glyphClose, 15, t(dismissKey), t(dismissKey), p.Busy, p.OnDismiss)
		})
	})
}

// cardGlyphFor returns the minimize control's glyph: chevron-up while the card
// is collapsed (maximize), chevron-down while it is expanded (minimize).
func cardGlyphFor(minimized bool) cardGlyph {
	if minimized {
		return glyphChevronUp
	}
	return glyphChevronDown
}

// waitStatus renders one 12/24 secondary header label.
func waitStatus(c *ui.Context, pal primitives.Palette, text string) {
	ui.Text(c, text).Wrap().MaxLines(1).FontSize(WaitStatusFontSize).
		FixedLineHeight(WaitStatusLineHeight).TextColor(pal.LabelSecondary)
}

// questionTitle renders the question text row.
func questionTitle(c *ui.Context, pal primitives.Palette, question Question) {
	ui.Text(c, question.Question).Wrap().MaxLines(TitlePreviewLines).Role(ui.RoleHeading).
		FontSize(TitleFontSize).FixedLineHeight(TitleLineHeight).FontWeight(TitleFontWeight).
		TextColor(pal.LabelPrimary).
		Padding(QuestionTitleMarginTop, QuestionTitleMarginX, 0, QuestionTitleMarginX)
}

// optionRowProps is one option row of the question body.
type optionRowProps struct {
	palette  primitives.Palette
	colors   Colors
	locale   Language
	question Question
	option   Option
	number   int
	selected bool
	locked   bool
	onChoose func(label string)
}

// optionRow renders one choice: a numbered radio row for a single-select
// question, a check box row for a multi-select one, with the recommendation
// badge and the optional description (QuestionComposer.tsx:554-626).
func optionRow(c *ui.Context, p optionRowProps) {
	display, recommended := ParseRecommendedLabel(p.option.Label)
	multi := p.question.MultiSelect
	row := ui.ButtonBase(c).FillWidth().MinHeight(OptionRowMinHeight).Shrink(1).
		Gap(OptionGap).Padding(OptionPaddingTop, OptionPaddingRight, OptionPaddingBottom, OptionPaddingLeft).
		Radius(primitives.RadiusMD).Border(OptionRowBorder, ui.Transparent).
		AlignItems(ui.Start).
		Role(ui.RoleRadio).Checked(p.selected).Label(display)
	if multi {
		row = row.Role(ui.RoleCheckBox)
	}
	if p.selected && !multi {
		row = row.Background(p.palette.InteractiveBgHover).BorderColor(p.palette.BorderL2)
	} else if !p.locked && row.Hovered() {
		row = row.Background(p.palette.InteractiveBgHover)
	}
	if p.locked {
		row = row.Disabled(true).DimDisabled(false)
	} else {
		row = row.Cursor(ui.CursorPointer)
	}
	row.Children(func() {
		if multi {
			checkboxIndicator(c, p.palette, p.selected)
		} else {
			numberIndicator(c, p.palette, p.number)
		}
		copyColumn := ui.Column(c).Grow(1).Gap(2)
		copyColumn.Children(func() {
			line := ui.Row(c).Gap(6).AlignItems(ui.Center)
			line.Children(func() {
				ui.Text(c, display).Wrap().
					FontSize(OptionLabelFontSize).FixedLineHeight(OptionLabelLineHeight).
					FontWeight(500).TextColor(p.palette.LabelPrimary)
				if recommended {
					ui.Text(c, Translate(p.locale, KeyOptionRecommended)).Wrap().MaxLines(1).
						FontSize(BadgeFontSize).FixedLineHeight(BadgeLineHeight).FontWeight(BadgeFontWeight).
						TextColor(p.colors.BadgeText).Background(p.colors.BadgeBackground).
						Padding(0, BadgePaddingX, 0, BadgePaddingX).Radius(primitives.RadiusXS)
				}
			})
			if strings.TrimSpace(p.option.Description) != "" {
				ui.Text(c, p.option.Description).Wrap().MaxLines(DescriptionLines).
					FontSize(DescriptionFontSize).FixedLineHeight(DescriptionLineHeight).
					TextColor(p.palette.LabelTertiary)
			}
		})
	})
	if !p.locked && row.Clicked() && p.onChoose != nil {
		p.onChoose(p.option.Label)
	}
}

// numberIndicator renders the single-select 20 DIP number seat.
func numberIndicator(c *ui.Context, pal primitives.Palette, number int) {
	seat := ui.Box(c).Size(IndicatorSize, IndicatorSize).Shrink(0).Center().
		Margin(IndicatorMarginTop, 0, 0, 0).Radius(primitives.RadiusXS).
		Background(pal.BgModulePlatform)
	seat.Children(func() {
		ui.Text(c, strconv.Itoa(number)).FontSize(NumberFontSize).FixedLineHeight(NumberLineHeight).
			FontWeight(500).TextColor(pal.LabelSecondary)
	})
}

// checkboxIndicator renders the multi-select 20 DIP seat holding a 14 DIP box.
func checkboxIndicator(c *ui.Context, pal primitives.Palette, checked bool) {
	seat := ui.Box(c).Size(IndicatorSize, IndicatorSize).Shrink(0).Center().
		Margin(IndicatorMarginTop, 0, 0, 0)
	seat.Children(func() {
		box := ui.Box(c).Size(CheckboxSize, CheckboxSize).Shrink(0).Center().
			Radius(primitives.RadiusXS).Border(CheckboxBorder, pal.BorderL4)
		if checked {
			box = box.BorderColor(pal.LabelPrimary).Background(pal.LabelPrimary)
		}
		box.Children(func() {
			if checked {
				cardGlyphBox(c, glyphCheck, 12, pal.LabelPrimaryForeground)
			}
		})
	})
}

// customRowProps is the free-text answer row.
type customRowProps struct {
	palette    primitives.Palette
	question   Question
	draft      DraftAnswer
	locked     bool
	locale     Language
	onCustom   func(text string)
	onContinue func()
}

// customAnswerRow renders the free-text answer: an option-shaped row with an
// inline field when the question offers options, or a framed block when it
// offers none (QuestionComposer.tsx:632-681, AnswerField).
func customAnswerRow(c *ui.Context, p customRowProps) {
	placeholder := Translate(p.locale, KeyCustomPlaceholder)
	active := p.draft.Custom != ""
	if !p.question.HasOptions() {
		block := ui.Column(c).MinHeight(CustomBlockMinHeight).Shrink(1).
			Margin(0, CustomBlockMarginX, 0, CustomBlockMarginX).
			Padding(CustomBlockPaddingY, CustomBlockPaddingX, CustomBlockPaddingY, CustomBlockPaddingX).
			Radius(primitives.RadiusLG).Border(CustomBlockBorder, p.palette.BorderL4).
			Background(p.palette.BgModulePlatform)
		text := p.draft.Custom
		var field ui.Element
		block.Children(func() {
			field = ui.TextAreaBase(c, &text).Grow(1).FontSize(FieldFontSize).
				FixedLineHeight(FieldLineHeight).TextColor(p.palette.LabelPrimary).
				Placeholder(placeholder).PlaceholderColor(p.palette.LabelCaption).
				MaxHeight(FieldMaxHeight)
			if p.locked {
				field = field.Disabled(true).DimDisabled(false)
			}
		})
		if field.Focused() {
			block = block.BorderColor(p.palette.StateBusinessPrimary)
		}
		if field.Changed() && !p.locked && p.onCustom != nil {
			p.onCustom(text)
		}
		if field.Submitted() && !p.locked && p.onContinue != nil {
			p.onContinue()
		}
		return
	}
	row := ui.Row(c).FillWidth().MinHeight(OptionRowMinHeight).Shrink(1).Gap(OptionGap).
		Padding(OptionPaddingTop, OptionPaddingRight, OptionPaddingBottom, OptionPaddingLeft).
		Radius(primitives.RadiusMD).Border(OptionRowBorder, p.palette.BorderL4).
		AlignItems(ui.Start)
	yielded := !p.question.MultiSelect && len(p.draft.Selected) > 0
	if active || (!yielded && row.Hovered()) {
		row = row.Background(p.palette.InteractiveBgHover).BorderColor(p.palette.BorderL2)
	}
	text := p.draft.Custom
	var field ui.Element
	row.Children(func() {
		if p.question.MultiSelect {
			checkboxIndicator(c, p.palette, active)
		} else {
			seat := ui.Box(c).Size(IndicatorSize, IndicatorSize).Shrink(0).Center().
				Margin(IndicatorMarginTop, 0, 0, 0).Radius(primitives.RadiusXS).
				Background(p.palette.BgModulePlatform)
			seat.Children(func() { cardGlyphBox(c, glyphEdit, 12, p.palette.LabelSecondary) })
		}
		field = ui.TextInputBase(c, &text).Grow(1).FontSize(FieldFontSize).
			FixedLineHeight(FieldLineHeight).TextColor(p.palette.LabelPrimary).
			Placeholder(placeholder).PlaceholderColor(p.palette.LabelCaption)
		if p.locked {
			field = field.Disabled(true).DimDisabled(false)
		}
	})
	if field.Focused() && !active {
		row = row.BorderColor(p.palette.StateBusinessPrimary)
	}
	if field.Changed() && !p.locked && p.onCustom != nil {
		p.onCustom(text)
	}
	if field.Submitted() && !p.locked && p.onContinue != nil {
		p.onContinue()
	}
}

// footerProps is the card footer.
type footerProps struct {
	palette    primitives.Palette
	locale     Language
	review     bool
	index      int
	total      int
	draft      DraftAnswer
	busy       bool
	canSubmit  bool
	feedback   string
	onPrev     func()
	onNext     func()
	onSkip     func()
	onContinue func()
}

// cardFooter renders the pager, the status line and the actions
// (QuestionComposer.tsx:685-723).
func cardFooter(c *ui.Context, p footerProps) {
	footer := ui.Row(c).FillWidth().Gap(FooterGap).AlignItems(ui.Center).Shrink(0).
		Margin(FooterMarginTop, 0, 0, 0).
		Padding(0, FooterPaddingRight, 0, FooterPaddingLeft)
	footer.Children(func() {
		pager := ui.Row(c).Gap(PagerGap).AlignItems(ui.Center).Shrink(0)
		pager.Children(func() {
			iconButton(c, p.palette, glyphChevronLeft, 15, Translate(p.locale, KeyNavPrev),
				Translate(p.locale, KeyNavPrev), p.index == 0 || p.busy, p.onPrev)
			ui.Text(c, fmt.Sprintf("%d / %d", p.index+1, p.total)).Wrap().MaxLines(1).
				FontSize(ProgressFontSize).FixedLineHeight(ProgressLineHeight).FontWeight(500).
				TextColor(p.palette.LabelSecondary).
				Padding(0, ProgressPaddingX, 0, ProgressPaddingX)
			iconButton(c, p.palette, glyphChevronRight, 15, Translate(p.locale, KeyNavNext),
				Translate(p.locale, KeyNavNext), p.index == p.total-1 || p.busy, p.onNext)
		})
		status := ui.Box(c).Grow(1).Role(ui.RoleStatus)
		status.Children(func() {
			if p.feedback != "" {
				ui.Text(c, p.feedback).Wrap().
					FontSize(FeedbackFontSize).FixedLineHeight(FeedbackLineHeight).
					TextColor(p.palette.StateErrorPrimary).TextAlign(ui.End).FillWidth()
			}
		})
		if p.review {
			return
		}
		actions := ui.Row(c).Gap(FooterActionsGap).AlignItems(ui.Center).Shrink(0)
		actions.Children(func() {
			primitives.Button(c, p.palette, primitives.ButtonProps{
				Label: Translate(p.locale, KeyActionSkip), Variant: primitives.ButtonOutline,
				Disabled: p.busy, OnClick: p.onSkip,
			})
			label := Translate(p.locale, KeyActionNext)
			if p.index == p.total-1 {
				label = Shared(p.locale, SharedSubmit)
			}
			if p.busy {
				label = Shared(p.locale, SharedSubmitting)
			}
			disabled := p.busy || !Answered(p.draft) || (p.index == p.total-1 && !p.canSubmit)
			primitives.Button(c, p.palette, primitives.ButtonProps{
				Label: label, Variant: primitives.ButtonPrimary,
				Disabled: disabled, OnClick: p.onContinue,
			})
		})
	})
}

// iconButton renders a 24 DIP icon control with its accessible name and tooltip
// (`.iconButton`, QuestionComposer.module.css:199-222).
func iconButton(c *ui.Context, pal primitives.Palette, g cardGlyph, side float32, label, tooltip string, disabled bool, onClick func()) ui.Element {
	button := ui.ButtonBase(c).Size(IconButtonSize, IconButtonSize).Padding(0).
		Radius(primitives.RadiusSM).Shrink(0).Label(label)
	if tooltip != "" {
		button = button.Tooltip(tooltip)
	}
	color := pal.LabelTertiary
	if disabled {
		button = button.Disabled(true).DimDisabled(false)
	} else {
		button = button.Cursor(ui.CursorPointer)
		if button.Hovered() {
			button = button.Background(pal.InteractiveBgHover)
			color = pal.LabelPrimary
		}
	}
	button.Children(func() {
		ui.Box(c).Size(IconButtonSize, IconButtonSize).Shrink(0).Center().Children(func() {
			cardGlyphBox(c, g, side, color)
		})
	})
	if !disabled && button.Clicked() && onClick != nil {
		onClick()
	}
	return button
}

// containsLabel reports whether labels holds label.
func containsLabel(labels []string, label string) bool {
	for _, existing := range labels {
		if existing == label {
			return true
		}
	}
	return false
}
