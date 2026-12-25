package userquestions

import (
	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/plugins/shared/primitives"
)

// The DIP numbers below are copied from the official stylesheets named on each
// block; every value is the same declaration the Web client renders. Colors are
// tokens resolved by Colors, because a Go widget takes a color value rather
// than a CSS variable.

// Column and card geometry.
const (
	// FramePaddingTop is `.frame`'s 6 DIP top padding
	// (QuestionComposer.module.css:7, PlanReviewPanel.module.css:6).
	FramePaddingTop float32 = 6
	// FramePaddingBottom is `.frame`'s 10 DIP bottom padding.
	FramePaddingBottom float32 = 10
	// ComposerSideClearance is `--dsh-composer-side-clearance`
	// (ConversationRoot.module.css, 16px).
	ComposerSideClearance float32 = 16
	// FrameSidePadding is the clearance plus 16 DIP, so the card lands on the
	// shared content width at every viewport.
	FrameSidePadding float32 = ComposerSideClearance + 16
	// ContentWidthMin, ContentWidthMax and ContentWidthRatio resolve
	// `--dsh-chat-content-width`:
	// clamp(680px, --dsh-conversation-column-width * 0.64, 880px)
	// (ConversationRoot.module.css:513-516).
	ContentWidthMin       float32 = 680
	ContentWidthMax       float32 = 880
	ContentWidthRatio     float32 = 0.64
	DefaultContentWidthPx float32 = 748
	// CardMaxHeightRatio and CardMaxHeightCap cap the card:
	// max-height: min(60vh, 520px) (QuestionComposer.module.css:20).
	CardMaxHeightRatio float32 = 0.6
	CardMaxHeightCap   float32 = 520
	// CardPaddingBottom is the card's `padding: 0 0 10px`.
	CardPaddingBottom float32 = 10
)

// Header geometry.
const (
	// HeaderGap is `.header`'s gap: 16px.
	HeaderGap float32 = 16
	// HeaderPaddingTop, HeaderPaddingRight, HeaderPaddingLeft are
	// `.header`'s `padding: 20px 20px 0 24px`.
	HeaderPaddingTop   float32 = 20
	HeaderPaddingRight float32 = 20
	HeaderPaddingLeft  float32 = 24
	// MinimizedHeaderPaddingBottom is `.cardMinimized .header`'s
	// `padding-bottom: 14px`.
	MinimizedHeaderPaddingBottom float32 = 14
	// HeaderActionsGap is `.headerActions`' 4 DIP gap.
	HeaderActionsGap float32 = 4
	// EyebrowMarginBottom, EyebrowFontSize and EyebrowLineHeight are
	// `.eyebrow`'s tuned 5 DIP gap and 11/16 type.
	EyebrowMarginBottom float32 = 5
	EyebrowFontSize     float32 = 11
	EyebrowLineHeight   float32 = 16
	// TitleFontSize, TitleLineHeight and TitleFontWeight are `.title`'s
	// 16/22 medium.
	TitleFontSize   float32 = 16
	TitleLineHeight float32 = 22
	TitleFontWeight int     = 500
	// MinimizedTitleLines is `.cardMinimized .title`'s two-line clamp.
	MinimizedTitleLines int = 2
	// WaitStatusFontSize and WaitStatusLineHeight are `.waitStatus`'s 12/24.
	WaitStatusFontSize   float32 = 12
	WaitStatusLineHeight float32 = 24
	// IconButtonSize is `.iconButton`'s 24x24 control.
	IconButtonSize float32 = 24
)

// Question body geometry.
const (
	// QuestionTitleMarginTop and QuestionTitleMarginX are
	// `.questionTitle`'s `margin: 5px 24px 0`.
	QuestionTitleMarginTop float32 = 5
	QuestionTitleMarginX   float32 = 24
	// TitlePreviewLines is `.titlePreview`'s three-line budget before the
	// copy clips (calc(3lh + 2px)).
	TitlePreviewLines int = 3
	// DetailMarginBottom and DetailMarginX are `.detail`'s
	// `margin: 0 24px 8px`.
	DetailMarginBottom float32 = 8
	DetailMarginX      float32 = 24
	// OptionsGap is `.options`'s 1 DIP row gap.
	OptionsGap float32 = 1
	// OptionsMarginTop is `.options`'s 8 DIP top margin.
	OptionsMarginTop float32 = 8
	// OptionsPaddingY and OptionsPaddingX are `.options`'s `padding: 4px 12px`.
	OptionsPaddingY float32 = 4
	OptionsPaddingX float32 = 12
	// OptionRowMinHeight is `.optionRow`'s 40 DIP minimum.
	OptionRowMinHeight float32 = 40
	// OptionRowBorder is `.optionRow`'s 0.5 DIP transparent stroke.
	OptionRowBorder float32 = 0.5
	// OptionGap is `.option`'s 8 DIP indicator/copy gap.
	OptionGap float32 = 8
	// OptionPaddingTop, OptionPaddingRight, OptionPaddingBottom and
	// OptionPaddingLeft are `.option`'s `padding: 8px 12px 8px 8px`.
	OptionPaddingTop    float32 = 8
	OptionPaddingRight  float32 = 12
	OptionPaddingBottom float32 = 8
	OptionPaddingLeft   float32 = 8
	// IndicatorSize is the 20x20 indicator seat of `.number`/`.checkbox`.
	IndicatorSize float32 = 20
	// IndicatorMarginTop re-centers the indicator against the first text line
	// under the row's flex-start alignment.
	IndicatorMarginTop float32 = 2
	// CheckboxSize is `.checkbox::before`'s 14x14 box.
	CheckboxSize float32 = 14
	// CheckboxBorder is the box's 0.5 DIP stroke.
	CheckboxBorder float32 = 0.5
	// NumberFontSize and NumberLineHeight are `.number`'s 12/18 medium.
	NumberFontSize   float32 = 12
	NumberLineHeight float32 = 18
	// OptionLabelFontSize and OptionLabelLineHeight are `.optionLabel`'s
	// 14/24 medium.
	OptionLabelFontSize   float32 = 14
	OptionLabelLineHeight float32 = 24
	// BadgePaddingX is `.badge`'s `padding: 0 4px`.
	BadgePaddingX float32 = 4
	// BadgeFontSize and BadgeLineHeight are `.badge`'s 11/18 semibold.
	BadgeFontSize   float32 = 11
	BadgeLineHeight float32 = 18
	BadgeFontWeight int     = 600
	// DescriptionFontSize and DescriptionLineHeight are `.description`'s
	// 13/20.
	DescriptionFontSize   float32 = 13
	DescriptionLineHeight float32 = 20
	// DescriptionLines is `.description`'s two-line budget before clipping.
	DescriptionLines int = 2
	// ReviewNotePaddingY and ReviewNotePaddingX are `.reviewNote`'s
	// `padding: 8px 12px`.
	ReviewNotePaddingY float32 = 8
	ReviewNotePaddingX float32 = 12
)

// Free-text answer geometry.
const (
	// FieldFontSize and FieldLineHeight are the field's 14/24 type.
	FieldFontSize   float32 = 14
	FieldLineHeight float32 = 24
	// FieldMaxHeight is `.fieldMirror`'s six-line 144 DIP cap; past it the
	// field scrolls itself.
	FieldMaxHeight float32 = 144
	// CustomBlockMinHeight is `.customBlock`'s `min-height: 64px`.
	CustomBlockMinHeight float32 = 64
	// CustomBlockMarginX is `.customBlock`'s `margin: 0 12px`.
	CustomBlockMarginX float32 = 12
	// CustomBlockPaddingY and CustomBlockPaddingX are `.customBlock`'s
	// `--dsh-answer-field-padding: 8px 12px`.
	CustomBlockPaddingY float32 = 8
	CustomBlockPaddingX float32 = 12
	// CustomBlockBorder is the block variant's 0.5 DIP stroke.
	CustomBlockBorder float32 = 0.5
)

// Footer geometry.
const (
	// FooterGap is `.footer`'s 12 DIP gap.
	FooterGap float32 = 12
	// FooterMarginTop is `.footer`'s 12 DIP top margin.
	FooterMarginTop float32 = 12
	// FooterPaddingRight and FooterPaddingLeft are `.footer`'s
	// `padding: 0 24px 0 19px`.
	FooterPaddingRight float32 = 24
	FooterPaddingLeft  float32 = 19
	// PagerGap is `.pager`'s 6 DIP gap.
	PagerGap float32 = 6
	// ProgressFontSize and ProgressLineHeight are `.progress`'s 14/24 medium.
	ProgressFontSize   float32 = 14
	ProgressLineHeight float32 = 24
	// ProgressPaddingX is `.progress`'s `padding: 0 4px`.
	ProgressPaddingX float32 = 4
	// FeedbackFontSize and FeedbackLineHeight are `.feedback`'s 11/16.
	FeedbackFontSize   float32 = 11
	FeedbackLineHeight float32 = 16
	// FooterActionsGap is `.footerActions`' 12 DIP gap.
	FooterActionsGap float32 = 12
)

// Compact (narrow viewport) geometry, from the `@media (max-width: 720px)`
// block (QuestionComposer.module.css:602-637).
const (
	// CompactBreakpoint is the `max-width: 720px` media query.
	CompactBreakpoint float32 = 720
	// CompactHeaderPaddingTop, CompactHeaderPaddingRight and
	// CompactHeaderPaddingLeft are the compact `padding: 10px 12px 0 18px`.
	CompactHeaderPaddingTop   float32 = 10
	CompactHeaderPaddingRight float32 = 12
	CompactHeaderPaddingLeft  float32 = 18
	// CompactOptionsPaddingX is the compact `.options` `padding: 4px 8px`.
	CompactOptionsPaddingX float32 = 8
	// CompactOptionPaddingY and CompactOptionPaddingX are the compact
	// `.option,.customRow` `padding: 8px 6px`.
	CompactOptionPaddingY float32 = 8
	CompactOptionPaddingX float32 = 6
	// CompactTitleFontSize and CompactTitleLineHeight are the compact
	// `.title` 15/21.
	CompactTitleFontSize   float32 = 15
	CompactTitleLineHeight float32 = 21
	// CompactFooterPaddingX is the compact `.footer` `padding: 0 10px`.
	CompactFooterPaddingX float32 = 10
)

// Plan-review panel geometry (PlanReviewPanel.module.css).
const (
	// PlanStripGap is `.strip`'s 8 DIP gap.
	PlanStripGap float32 = 8
	// PlanStripPaddingY and PlanStripPaddingX are `.strip`'s
	// `padding: 12px 16px`.
	PlanStripPaddingY float32 = 12
	PlanStripPaddingX float32 = 16
	// PlanStripFontSize and PlanStripLineHeight are `.strip`'s 14/20.
	PlanStripFontSize   float32 = 14
	PlanStripLineHeight float32 = 20
	// PlanSummaryPaddingTop, PlanSummaryPaddingX and
	// PlanSummaryPaddingBottom are `.summary`'s `padding: 14px 16px 12px`.
	PlanSummaryPaddingTop    float32 = 14
	PlanSummaryPaddingX      float32 = 16
	PlanSummaryPaddingBottom float32 = 12
	// PlanTitleFontSize and PlanTitleLineHeight are `.title`'s 15/22 medium.
	PlanTitleFontSize   float32 = 15
	PlanTitleLineHeight float32 = 22
	// PlanDescriptionFontSize and PlanDescriptionLineHeight are
	// `.description`'s 14/24.
	PlanDescriptionFontSize   float32 = 14
	PlanDescriptionLineHeight float32 = 24
	// PlanDescriptionLines is `.description`'s two-line clamp.
	PlanDescriptionLines int = 2
	// PlanDescriptionMarginTop is `.description`'s 8 DIP top margin.
	PlanDescriptionMarginTop float32 = 8
	// PlanFooterGap is `.footer`'s 12 DIP gap.
	PlanFooterGap float32 = 12
	// PlanFooterPaddingTop, PlanFooterPaddingX and PlanFooterPaddingBottom
	// are `.footer`'s `padding: 8px 16px 12px`.
	PlanFooterPaddingTop    float32 = 8
	PlanFooterPaddingX      float32 = 16
	PlanFooterPaddingBottom float32 = 12
	// PlanActionsGap is `.actions`' 8 DIP gap.
	PlanActionsGap float32 = 8
	// PlanCompactFooterPaddingX is the compact `.footer` `padding: 8px 12px 10px`.
	PlanCompactFooterPaddingX float32 = 12
)

// Reply bubble geometry (QuestionReplyView.module.css).
const (
	// ReplyRowGap is `.row`'s 6 DIP gap.
	ReplyRowGap float32 = 6
	// ReplyBubbleWidthRatio and ReplyBubbleWidthPercent cap the bubble:
	// max-width: min(content-width * 0.702, 82%).
	ReplyBubbleWidthRatio   float32 = 0.702
	ReplyBubbleWidthPercent float32 = 0.82
	// ReplyPairGap is `.details > div + div`'s 12 DIP top margin.
	ReplyPairGap float32 = 12
	// ReplyQuestionGap is `.question`'s 3 DIP grid gap.
	ReplyQuestionGap float32 = 3
	// ReplyHeaderFontSize is `.header`'s 13 DIP secondary size.
	ReplyHeaderFontSize float32 = 13
	// ReplyAnswerMarginTop is `.answer`'s 4 DIP top margin.
	ReplyAnswerMarginTop float32 = 4
	// ReplyActionsGap and ReplyActionsHeight are `.actions`' 8 DIP gap and
	// 28 DIP height.
	ReplyActionsGap    float32 = 8
	ReplyActionsHeight float32 = 28
	// ReplyActionsPaddingRight is `.actions`' `padding-right: 4px`.
	ReplyActionsPaddingRight float32 = 4
	// ReplyTimeFontSize and ReplyTimeLineHeight are `.time`'s 13/24.
	ReplyTimeFontSize   float32 = 13
	ReplyTimeLineHeight float32 = 24
	// ReplyActionSize is `.action`'s 28x28 button.
	ReplyActionSize float32 = 28
	// ReplyActionPadding is `.action`'s `padding: 6px`.
	ReplyActionPadding float32 = 6
	// ReplyActionGlyph is `.action svg`'s 15x15 glyph.
	ReplyActionGlyph float32 = 15
)

// Colors is the token set the question surfaces resolve from one appearance.
//
// Every field names the official `--dsw-*` token it replaces; tokens the shared
// primitives Palette already carries are read from it instead of repeated here.
type Colors struct {
	// CardBackground is `--dsw-specific-input-major`
	// (design-platform.css:314 light, :465 dark).
	CardBackground ui.Color
	// CardStroke is `--dsw-elevation-stroke-color` for the question card:
	// `--dsw-alias-border-l2-darkmode-thin` (design-platform.css:348 dark,
	// :196 light), not the palette's ordinary l2.
	CardStroke ui.Color
	// ShadowSoft and ShadowWide are the two `--dsw-elevation-panel` blurs
	// (gradient-shadow-text.css:34-35): 0 3px 8px rgba(0,0,0,.03) and
	// 0 0 16px rgba(0,0,0,.02).
	ShadowSoft ui.Color
	ShadowWide ui.Color
	// BadgeBackground is `--dsw-specific-sidebar-nav-item-active-accent`
	// (design-platform.css:321 light, :472 dark).
	BadgeBackground ui.Color
	// BadgeText is `--dsw-alias-button-info-fill`
	// (design-platform.css:212 light, :364 dark).
	BadgeText ui.Color
	// WarnStripBackground is `--dsw-alias-state-warn-tertiary`
	// (amber-100 light, amber-900 dark).
	WarnStripBackground ui.Color
	// WarnStripText is `--dsw-alias-state-warn-primary` (amber-500).
	WarnStripText ui.Color
}

// ResolveColors returns the question surfaces' tokens for the palette's
// appearance.
func ResolveColors(pal primitives.Palette) Colors {
	if pal.Dark {
		return Colors{
			CardBackground:      ui.Hex("#2c2c2e"),            // neutral-bluish-850
			CardStroke:          ui.RGBA(255, 255, 255, 0.06), // border-l2-darkmode-thin
			ShadowSoft:          ui.RGBA(0, 0, 0, 0.03),
			ShadowWide:          ui.RGBA(0, 0, 0, 0.02),
			BadgeBackground:     ui.Hex("#353638"), // neutral-bluish-800
			BadgeText:           ui.Hex("#7aaaff"), // deepseek-400
			WarnStripBackground: ui.Hex("#27241f"), // amber-900
			WarnStripText:       ui.Hex("#f59e0b"), // amber-500
		}
	}
	return Colors{
		CardBackground:      ui.Hex("#ffffff"),      // neutral-bluish-00
		CardStroke:          ui.RGBA(0, 0, 0, 0.10), // border-l2-darkmode-thin
		ShadowSoft:          ui.RGBA(0, 0, 0, 0.03),
		ShadowWide:          ui.RGBA(0, 0, 0, 0.02),
		BadgeBackground:     ui.Hex("#e4edfd"), // deepseek-100
		BadgeText:           ui.Hex("#4176e6"), // deepseek-500
		WarnStripBackground: ui.Hex("#fef5e7"), // amber-100
		WarnStripText:       ui.Hex("#f59e0b"), // amber-500
	}
}

// ContentWidth resolves the shared content width of a conversation column:
// clamp(680, column * 0.64, 880). A non-positive column reports the default.
func ContentWidth(columnWidth float32) float32 {
	if columnWidth <= 0 {
		return DefaultContentWidthPx
	}
	width := columnWidth * ContentWidthRatio
	if width < ContentWidthMin {
		return ContentWidthMin
	}
	if width > ContentWidthMax {
		return ContentWidthMax
	}
	return width
}

// CardMaxHeight resolves the card's height cap against the viewport:
// min(60vh, 520px). A non-positive viewport reports the 520 DIP cap.
func CardMaxHeight(viewportHeight float32) float32 {
	if viewportHeight <= 0 {
		return CardMaxHeightCap
	}
	height := viewportHeight * CardMaxHeightRatio
	if height > CardMaxHeightCap {
		return CardMaxHeightCap
	}
	return height
}

// ReplyBubbleWidth resolves the reply bubble's cap against the content width
// and the available percentage.
func ReplyBubbleWidth(contentWidth, available float32) float32 {
	ratio := contentWidth * ReplyBubbleWidthRatio
	percent := available * ReplyBubbleWidthPercent
	if percent < ratio {
		return percent
	}
	return ratio
}
