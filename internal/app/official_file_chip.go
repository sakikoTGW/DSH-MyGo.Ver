package app

import (
	"sort"
	"strings"
	"unicode/utf8"

	"dsh-mygo/internal/ui/artwork"

	"github.com/egoist/mygo/ui"
)

// The chip follows ui-conversation's inline ReferenceChip: 14px domain glyph,
// 3px gap, 6px side padding, a 6px rounded fill that rests 6% white in dark and
// 5% black in light (ReferenceChip.module.css:3-25,
// composer-editor.module.css:2-16).
const (
	fileChipAscent   = float32(16)
	fileChipDescent  = float32(4)
	fileChipPadX     = float32(6)
	fileChipIconSize = float32(14)
	fileChipGap      = float32(3)
	fileChipRadius   = float32(6)
	// fileChipMaxLabel is ReferenceChip's 240px cap minus its adornment.
	fileChipMaxLabel = float32(220)
)

// userInlineRef is one inline reference in a sent message: a file chip, a
// `/skill` chip, or a session reference (ui-skill's SkillReference, the
// ReferenceChip session appearance).
type userInlineRef struct {
	Start, End int
	Label      string
	// Kind is "file", "skill" or "session".
	Kind string
	// Path is set on a file reference: the recorded path the chip opens.
	Path string
}

// fileChipRef is one reference placed in a user paragraph.
type fileChipRef struct {
	ref   userInlineRef
	label string
	// at is the rune of its object in the paragraph's text.
	at int
}

// fileChipState is what a paragraph keeps between frames: the chip under the
// pointer or the one being pressed, and where each chip was laid out, in the
// paragraph's own coordinates.
type fileChipState struct {
	hover, press int
	rects        map[int]ui.Rect
}

// scanUserInlineRefs finds the file, skill and session references in a sent
// message, in reading order. A file reference wins over a skill token it
// contains.
func scanUserInlineRefs(text string) []userInlineRef {
	refs := make([]userInlineRef, 0, 4)
	for _, ref := range scanFileMentions(text) {
		refs = append(refs, userInlineRef{Start: ref.Start, End: ref.End, Label: ref.Label, Kind: "file", Path: ref.Path})
	}
	for _, match := range skillMention.FindAllStringSubmatchIndex(text, -1) {
		start, end := match[2]-1, match[3]
		if start < 0 {
			continue
		}
		refs = append(refs, userInlineRef{Start: start, End: end, Label: text[match[2]:match[3]], Kind: "skill"})
	}
	for _, match := range sessionMention.FindAllStringSubmatchIndex(text, -1) {
		refs = append(refs, userInlineRef{Start: match[0], End: match[1], Label: sessionMentionLabel(text[match[2]:match[3]]), Kind: "session"})
	}
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].Start < refs[j].Start })
	kept := refs[:0]
	lastEnd := -1
	for _, ref := range refs {
		if ref.Start < lastEnd {
			continue
		}
		kept = append(kept, ref)
		lastEnd = ref.End
	}
	return kept
}

// fileMentionParagraph renders a sent message with its file and skill references
// as inline chips: each takes its box on the line, paints its glyph and label in
// a rounded fill, and a file chip opens the file when clicked. The text around
// them keeps the paragraph's wrapping and selection.
func (a *desktop) fileMentionParagraph(c *ui.Context, m transcriptMessage) {
	fonts := a.chatFonts()
	refs := scanUserInlineRefs(m.Text)
	chips := make([]fileChipRef, 0, len(refs))
	spans := make([]ui.Span, 0, len(refs)*2+1)
	at, cursor := 0, 0
	for _, ref := range refs {
		if ref.Start > cursor {
			text := m.Text[cursor:ref.Start]
			spans = append(spans, ui.Span{Text: text})
			at += utf8.RuneCountInString(text)
		}
		label := ref.Label
		switch ref.Kind {
		case "skill":
			label = "/" + label
		case "file":
			label = fitFileChipLabel(c, label, fonts)
		}
		spans = append(spans, ui.Span{
			Text: "\uFFFC", ObjectWidth: fileChipWidth(c, label, fonts),
			ObjectHeight: fileChipAscent, ObjectDescent: fileChipDescent,
		})
		chips = append(chips, fileChipRef{ref: ref, label: label, at: at})
		at++
		cursor = ref.End
	}
	if cursor < len(m.Text) {
		spans = append(spans, ui.Span{Text: m.Text[cursor:]})
	}
	paragraph := ui.RichText(c, spans...).Font(fonts.textFamily).FontSize(fonts.textSize).
		FixedLineHeight(fonts.textSize + 8).Selectable()
	a.shelfParagraph(c, paragraph, m, func() string {
		var shown strings.Builder
		for _, span := range spans {
			shown.WriteString(span.Text)
		}
		return shown.String()
	})
	state := ui.Local(paragraph, "file-chips", func() fileChipState {
		return fileChipState{hover: -1, press: -1, rects: map[int]ui.Rect{}}
	})
	byRune := make(map[int]int, len(chips))
	for i, chip := range chips {
		byRune[chip.at] = i
	}
	screen := paragraph
	paragraph = paragraph.DrawObjects(func(p *ui.Painter, at int, r ui.Rect) {
		i, ok := byRune[at]
		if !ok {
			return
		}
		if local, ok := elementLocalRect(screen, r); ok {
			state.rects[i] = local
		}
		a.paintFileChip(p, c, r, chips[i].label, fonts, i == state.hover || i == state.press, chips[i].ref.Kind)
	})
	paragraph = paragraph.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputPointerMove:
			i := fileChipAt(state, ev.X, ev.Y)
			if i != state.hover {
				state.hover = i
				c.Invalidate()
			}
			return false
		case ui.InputPointerDown:
			state.press = fileChipAt(state, ev.X, ev.Y)
			if state.press >= 0 {
				c.Invalidate()
				return true
			}
		case ui.InputPointerUp:
			i, pressed := fileChipAt(state, ev.X, ev.Y), state.press
			state.press = -1
			if i >= 0 && i == pressed {
				if chips[i].ref.Kind == "file" {
					a.openConversationFile(c, chips[i].ref.Path)
				}
				c.Invalidate()
				return true
			}
			c.Invalidate()
		}
		return false
	})
}

// paintFileChip draws one chip in its laid-out box. fn only paints: it may run
// more than once a frame.
func (a *desktop) paintFileChip(p *ui.Painter, c *ui.Context, r ui.Rect, label string, fonts chatFontPreferences, active bool, kind string) {
	p.Fill(r, fileChipFill(c, active), fileChipRadius)
	icon := ui.Rect{X: r.X + fileChipPadX, Y: r.Y + (r.H-fileChipIconSize)/2, W: fileChipIconSize, H: fileChipIconSize}
	switch kind {
	case "skill":
		if svg := artwork.SkillSVG(); svg != nil {
			p.Icon(svg, icon, c.Theme().TextMuted)
		}
	case "session":
		if svg := artwork.IconSVG("queue-outline-regular"); svg != nil {
			p.Icon(svg, icon, c.Theme().TextMuted)
		}
	default:
		if svg := artwork.FileTypeSVG(label); svg != nil {
			p.SVG(svg, icon, 0, ui.Color{})
		}
	}
	textX := icon.X + icon.W + fileChipGap
	textW := r.X + r.W - fileChipPadX - textX
	p.RichText(textX, r.Y+(r.H-fonts.textSize*1.4)/2, textW, ui.Span{
		Text: label, Font: fonts.textFamily, Size: fonts.textSize, Color: c.Theme().Text,
	})
}

// fileChipFill is the chip's resting and active fill.
func fileChipFill(c *ui.Context, active bool) ui.Color {
	if c.Theme().Dark {
		if active {
			return ui.RGBA(255, 255, 255, 0.14)
		}
		return ui.RGBA(255, 255, 255, 0.06)
	}
	if active {
		return ui.RGBA(0, 0, 0, 0.10)
	}
	return ui.RGBA(0, 0, 0, 0.05)
}

// fileChipWidth is the room a chip takes in the line: both paddings, the glyph,
// the gap and the label.
func fileChipWidth(c *ui.Context, label string, fonts chatFontPreferences) float32 {
	return fileChipPadX*2 + fileChipIconSize + fileChipGap + fileChipTextWidth(c, label, fonts)
}

// fileChipTextWidth measures one label in the paragraph's font.
func fileChipTextWidth(c *ui.Context, label string, fonts chatFontPreferences) float32 {
	width, _ := c.MeasureText(0, ui.Span{Text: label, Font: fonts.textFamily, Size: fonts.textSize})
	return width
}

// fitFileChipLabel truncates a long file name with an ellipsis, as the official
// chip caps its label.
func fitFileChipLabel(c *ui.Context, label string, fonts chatFontPreferences) string {
	if fileChipTextWidth(c, label, fonts) <= fileChipMaxLabel {
		return label
	}
	runes := []rune(label)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if fileChipTextWidth(c, string(runes[:mid])+"…", fonts) <= fileChipMaxLabel {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(runes[:lo]) + "…"
}

// elementLocalRect converts a window-space box into the element's own box, for
// hit tests against InputEvent coordinates.
func elementLocalRect(e ui.Element, r ui.Rect) (ui.Rect, bool) {
	x0, y0, ok := e.WindowToLocal(r.X, r.Y)
	if !ok {
		return ui.Rect{}, false
	}
	x1, y1, ok := e.WindowToLocal(r.X+r.W, r.Y+r.H)
	if !ok {
		return ui.Rect{}, false
	}
	return ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, true
}

// fileChipAt returns the chip under a point in the paragraph's coordinates.
func fileChipAt(state *fileChipState, x, y float32) int {
	for i, r := range state.rects {
		if r.Contains(x, y) {
			return i
		}
	}
	return -1
}
