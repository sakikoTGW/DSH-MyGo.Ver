package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// Collapsed reasoning and tool rows follow ui-primitives' DisclosureRow: a 24px
// row whose 16px leading box holds a 14px glyph, a 6px gap, then a 13px/24px
// title. Numbers from
// .research/upstream/dsh-full/packages/client/ui-primitives/src/DisclosureRow.module.css:30-109.
// The whole-Turn control keeps TurnProcessNodeView's 33px header instead; it
// still shares the title size and row ink here.
const (
	disclosureRowHeight      = float32(24)
	disclosureLeadingBoxSize = float32(16)
	disclosureGlyph          = float32(14)
	disclosureGap            = float32(6)
	disclosureTitleSize      = float32(13)
	disclosureSummaryLH      = float32(20)
	disclosureDotSize        = float32(2)
	disclosureDotGap         = float32(8)
)

// disclosureColor is the row ink: label-tertiary at rest and label-secondary
// while the pointer is over the row (DisclosureRow.module.css:30-50). Our
// theme's TextMuted is the official label-tertiary (design-platform.css:414).
func disclosureColor(c *ui.Context, hovered bool) ui.Color {
	if hovered {
		return labelSecondary
	}
	return c.Theme().TextMuted
}

// disclosureLeadingBox draws the leading box: the idle glyph, replaced by a
// downward chevron while a collapsed row is hovered, and an upward chevron once
// the row is open (DisclosureRow.tsx:74-84, DisclosureRow.module.css:52-102).
func disclosureLeadingBox(c *ui.Context, idle string, open, hovered bool, color ui.Color) {
	box := ui.Row(c).Size(disclosureLeadingBoxSize, disclosureLeadingBoxSize).Center().Shrink(0).
		Margin(0, disclosureGap, 0, 0)
	box.Children(func() {
		if open || hovered {
			glyph(c, "chevron-down-outline-regular", disclosureGlyph).TextColor(color).
				Rotate(180 * chatTransition(c, box, "details", open))
		} else {
			glyph(c, idle, disclosureGlyph).TextColor(color)
		}
	})
}

// disclosureDot is the 2x2 separator between a row's title and its summary
// (ReasoningRow.module.css:32-39, ToolRow.module.css:25-32).
func disclosureDot(c *ui.Context) {
	ui.Box(c).Size(disclosureDotSize, disclosureDotSize).Shrink(0).Radius(1).
		Margin(0, disclosureDotGap, 0, disclosureDotGap).Background(labelCaption)
}

// disclosureTitle draws the 13px/24px row title.
func disclosureTitle(c *ui.Context, text string, color ui.Color) ui.Element {
	return appText(c, text).FontSize(disclosureTitleSize).FixedLineHeight(disclosureRowHeight).
		TextColor(color).Shrink(0)
}

// disclosureSummary draws the collapsed preview: a 2x2 dot, then the 13px/20px
// single-line summary (ReasoningRow.module.css:32-51, ToolRow.module.css:25-42).
func disclosureSummary(c *ui.Context, text string, color ui.Color) ui.Element {
	disclosureDot(c)
	return appText(c, text).FontSize(disclosureTitleSize).FixedLineHeight(disclosureSummaryLH).
		TextColor(color).SingleLine().Grow(1).MinWidth(0)
}

// reasoningStreamFadeWidth is the 48px right edge of a streaming reasoning
// summary (ReasoningRow.module.css:59-66). The official stylesheet masks the
// text with linear-gradient(to right, black calc(100% - 48px), transparent),
// letting the final characters dissolve into the conversation surface.
const reasoningStreamFadeWidth = float32(48)

// reasoningStreamFadeLayer paints that mask's pixels. MyGo text has no
// mask-image, so an absolute overlay ramps from transparent to the conversation
// background across the summary's last 48px; it sits in the row's absolute
// layer, above the text and outside layout, as the CSS mask takes no room.
func reasoningStreamFadeLayer(c *ui.Context, background ui.Color) {
	ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Width(reasoningStreamFadeWidth).
		LinearGradient(ui.LinearGradient{Angle: 90, From: ui.RGBA(0, 0, 0, 0), To: background})
}

// reasoningDisplayText strips the model's <signature> envelope from a reasoning
// block, as ui-chat/src/client/reasoning-text.ts does, and reports whether
// nothing displayable is left.
func reasoningDisplayText(raw string) (string, bool) {
	if raw == "" || raw[0] != '<' {
		return raw, false
	}
	const opening = "<signature>"
	if strings.HasPrefix(opening, raw) {
		return "", true
	}
	if !strings.HasPrefix(raw, opening) {
		return raw, false
	}
	const closing = "</signature>"
	end := strings.Index(raw, closing)
	if end < 0 {
		return "", true
	}
	start := end + len(closing)
	for start < len(raw) {
		if raw[start] == '\n' {
			start++
		} else if raw[start] == '\r' && start+1 < len(raw) && raw[start+1] == '\n' {
			start += 2
		} else {
			break
		}
	}
	rest := raw[start:]
	return rest, strings.TrimSpace(rest) == "" && rest != raw
}

// reasoningSummary is the collapsed preview. A running block previews the first
// line of its latest finished paragraph; a settled one previews its first line.
// Bold markers are removed (ReasoningRow.tsx:12-33, :64-65).
func reasoningSummary(text string, running bool) string {
	if running {
		return strings.ReplaceAll(latestParagraphFirstLine(text), "**", "")
	}
	return strings.ReplaceAll(firstLineOf(text), "**", "")
}

// firstLineOf is ReasoningRow's firstLine.
func firstLineOf(text string) string {
	if newline := strings.IndexByte(text, '\n'); newline >= 0 {
		return text[:newline]
	}
	return text
}

// latestParagraphFirstLine is ReasoningRow's latestCompletedParagraphFirstLine:
// walk paragraphs split by blank lines and keep the first line of the last
// paragraph whose first line is already complete.
func latestParagraphFirstLine(text string) string {
	summary := ""
	for start := 0; ; {
		separator, separatorEnd := blankLineSeparator(text, start)
		end := len(text)
		if separator >= 0 {
			if newline := strings.IndexByte(text[separator:], '\n'); newline >= 0 {
				end = separator + newline
			}
		}
		if newline := strings.IndexByte(text[start:], '\n'); newline >= 0 && start+newline <= end {
			if candidate := strings.TrimSpace(text[start : start+newline]); candidate != "" {
				summary = candidate
			}
		}
		if separator < 0 {
			return summary
		}
		start = separatorEnd
	}
}

// blankLineSeparator returns the bounds of the first run of line breaks that
// contains an empty line (ReasoningRow.tsx:20's /\r?\n(?:[\t ]*\r?\n)+/).
func blankLineSeparator(text string, from int) (int, int) {
	for i := from; i < len(text); i++ {
		if text[i] != '\n' {
			continue
		}
		j := i + 1
		for j < len(text) && (text[j] == ' ' || text[j] == '\t' || text[j] == '\r') {
			j++
		}
		if j < len(text) && text[j] == '\n' {
			return i, j + 1
		}
	}
	return -1, -1
}
