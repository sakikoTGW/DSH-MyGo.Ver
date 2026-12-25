package app

import (
	"dsh-mygo/internal/features/conversation/secretmask"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

const secretFontScale = 0.875

var secretEye = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"><path d="M1.5 8C2.9 5.25 5.25 3.5 8 3.5C10.75 3.5 13.1 5.25 14.5 8C13.1 10.75 10.75 12.5 8 12.5C5.25 12.5 2.9 10.75 1.5 8ZM10 8C10 9.1 9.1 10 8 10C6.9 10 6 9.1 6 8C6 6.9 6.9 6 8 6C9.1 6 10 6.9 10 8Z"/></svg>`))
var secretEyeOff = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"><path d="M1.5 8C2.9 5.25 5.25 3.5 8 3.5C10.75 3.5 13.1 5.25 14.5 8C13.1 10.75 10.75 12.5 8 12.5C5.25 12.5 2.9 10.75 1.5 8ZM2.5 2.5L13.5 13.5"/></svg>`))
var secretMark = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M6 5.6v8.8M2.19 7.8l7.62 4.4M2.19 12.2l7.62-4.4"/></svg>`))

type secretMessageIdentity struct{ session, message, tab string }

type secretValueState struct {
	raw, revealedRaw string
}

type secretInlineArtwork struct {
	start, end int
	image      *ui.SVG
	color      ui.Color
}

// secretTextView keeps reveal state on each mounted value, never on the desktop
// or transcript. SecretText.tsx:48-65 resets a new value; removing its native
// element drops its Local, so remounting a message starts masked too.
func (a *desktop) secretTextView(c *ui.Context, m transcriptMessage) {
	fonts := a.chatFonts()
	ranges := secretmask.Scan(m.Text)
	if len(ranges) == 0 {
		text := appText(c, m.Text).Font(fonts.textFamily).FontSize(fonts.textSize).
			FixedLineHeight(fonts.textSize + 8).Selectable()
		a.shelfParagraph(c, text, m, func() string { return m.Text })
		return
	}
	paragraph := ui.RichText(c).Key(secretMessageIdentity{a.sessionID, m.ID, a.activeTab}).
		Font(fonts.textFamily).FontSize(fonts.textSize).FixedLineHeight(fonts.textSize + 8).Selectable()
	var artwork []secretInlineArtwork
	var visible strings.Builder
	cursor, runeOffset := 0, 0
	paragraph.Children(func() {
		for _, r := range ranges {
			plain := m.Text[cursor:r.Start()]
			ui.Text(c, plain)
			visible.WriteString(plain)
			runeOffset += utf8.RuneCountInString(plain)
			value := ui.RichText(c).Key(r.Start()).Font(fonts.codeFamily).FontSize(fonts.textSize * secretFontScale)
			state := ui.Local(value, "secret-value", func() secretValueState { return secretValueState{} })
			raw := m.Text[r.Start():r.End()]
			if state.raw != raw {
				state.raw, state.revealedRaw = raw, ""
			}
			revealed := state.revealedRaw == raw
			display := secretmask.MaskRange(m.Text, r)
			if revealed {
				display = raw
			}
			visible.WriteString(display)
			value.Children(func() {
				size := fonts.textSize * secretFontScale
				spans := secretDisplaySpans(display, fonts.codeFamily, size, !revealed, &runeOffset, &artwork, c.Theme().Text)
				ui.RichText(c, spans...).Font(fonts.codeFamily).FontSize(size)
				label, image := officialText(c, "显示凭据"), secretEye
				if revealed {
					label, image = officialText(c, "隐藏凭据"), secretEyeOff
				}
				// The word joiner keeps the eye with the last character, including
				// the END line of a multi-line key. It takes no visible text space.
				ui.Text(c, "\u2060")
				runeOffset++
				eye := ui.RichText(c, ui.Span{Text: "\ufffc", ObjectWidth: size, ObjectHeight: size * .8, ObjectDescent: size * .2}).
					Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).Checked(revealed).Cursor(ui.CursorPointer)
				color := labelSecondary
				if eye.Hovered() {
					color = c.Theme().Text
				}
				artwork = append(artwork, secretInlineArtwork{runeOffset, runeOffset + 1, image, color})
				runeOffset++
				eye.OnClick(func() {
					if revealed {
						state.revealedRaw = ""
					} else {
						state.revealedRaw = raw
					}
				})
			})
			cursor = r.End()
		}
		ui.Text(c, m.Text[cursor:])
		visible.WriteString(m.Text[cursor:])
	})
	a.shelfParagraph(c, paragraph, m, func() string {
		var masked strings.Builder
		from := 0
		for _, r := range ranges {
			masked.WriteString(m.Text[from:r.Start()])
			masked.WriteString(secretmask.MaskRange(m.Text, r))
			masked.WriteString("\u2060\ufffc")
			from = r.End()
		}
		masked.WriteString(m.Text[from:])
		return masked.String()
	})
	// Screen readers get the same spelling, without object or joiner characters;
	// every eye remains an independently focusable, pressed-state button.
	paragraph.Label(visible.String()).DrawObjects(func(p *ui.Painter, at int, r ui.Rect) {
		for _, art := range artwork {
			if at >= art.start && at < art.end {
				p.Icon(art.image, r, art.color)
				return
			}
		}
	})
}

// secretDisplaySpans retains the literal asterisks and newlines for selection
// and accessibility, while drawing the centered marks from SecretText.module.css.
func secretDisplaySpans(display, family string, size float32, masked bool, offset *int, artwork *[]secretInlineArtwork, color ui.Color) []ui.Span {
	if !masked {
		*offset += utf8.RuneCountInString(display)
		return []ui.Span{{Text: display}}
	}
	advance, _ := ui.ShapeText("0", ui.Font{Family: family, Size: size}, 0).Size()
	var spans []ui.Span
	for len(display) > 0 {
		marks := display[0] == '*'
		end := 1
		for end < len(display) && (display[end] == '*') == marks {
			end++
		}
		part := display[:end]
		count := utf8.RuneCountInString(part)
		span := ui.Span{Text: part}
		if marks {
			span.ObjectWidth, span.ObjectHeight, span.ObjectDescent = advance, size*.8, size*.2
			*artwork = append(*artwork, secretInlineArtwork{*offset, *offset + count, secretMark, color})
		}
		spans = append(spans, span)
		*offset += count
		display = display[end:]
	}
	return spans
}
