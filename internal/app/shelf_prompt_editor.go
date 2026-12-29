package app

import (
	"strings"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// The buffer owns editing, IME, selection and undo. Markdown markers are
// display replacements only. No rendered text is fed back into the prompt.
type promptEditor struct {
	state   editor.State
	raw     string
	version uint64
	crlf    bool
	hasSlot bool

	// Recompute only when the text, caret or visible range changes.
	paint      promptViewport
	tokens     []editor.Token
	marks      []editor.Replacement
	lineStyles []editor.LineStyle
	prefix     string
	lexState   uint64
}

type promptViewport struct {
	first, last int
	sel         editor.Selection
	focused     bool
	composing   bool
	version     uint64
}

func newPromptEditor(src string) *promptEditor {
	b := editor.NewBuffer(src)
	b.SetLanguage(editor.LanguageNamed("markdown"))
	p := &promptEditor{raw: src, crlf: strings.Contains(src, "\r"), version: b.Version(), hasSlot: strings.Contains(src, shelf.Placeholder)}
	p.state = editor.State{Buffer: b, SoftWrap: true, NoAutoClose: true, NoActiveLine: true,
		NoFolding: true, NoIndentGuides: true, NoScrollPastEnd: true, ScrollMargin: 1,
		LineNumbers: editor.LineNumbersOff, Whitespace: editor.WhitespaceNone, LineHeight: 1.5}
	p.paint.first = -1
	return p
}

// As with paged notes, long drafts are materialized on demand. Short drafts
// also update the shelf item after each committed edit.
func (p *promptEditor) syncText(v *shelf.Item) {
	if !p.state.Composing() && p.version != p.state.Buffer.Version() {
		v.Text = p.sourceText()
	}
}

func (p *promptEditor) sourceText() string {
	// The native buffer contains provisional IME text before it is committed.
	if p.state.Composing() {
		return p.raw
	}
	b := p.state.Buffer
	if ver := b.Version(); p.version != ver {
		p.version = ver
		if p.crlf {
			var buf strings.Builder
			buf.Grow(b.Len())
			b.WriteTo(&buf)
			p.raw = buf.String()
		} else {
			p.raw = b.String()
		}
	}
	return p.raw
}

func (p *promptEditor) insertSlot(v *shelf.Item) {
	pos := p.state.Cursor()
	p.state.Select(pos, pos)
	p.state.Insert(shelf.Placeholder)
	p.syncText(v)
}

func (s *shelfController) promptEditorView(c *ui.Context, v *shelf.Item) ui.Element {
	p := s.editPages.live
	if p == nil || p.raw != v.Text {
		p = newPromptEditor(v.Text)
		s.editPages.live = p
	}
	if p.state.Buffer.Len() <= shelfLongLine {
		p.syncText(v)
	}
	label := s.tr("内容", "Content")
	return p.documentField(c, label, label, 14, true)
}

func (p *promptEditor) documentField(c *ui.Context, label, placeholder string, size float32, pocket bool) ui.Element {
	st, t := &p.state, c.Theme()
	st.Label, st.Placeholder = label, placeholder
	st.Font = ui.Font{Family: t.Font, Size: size}
	if st.Theme == nil || st.Theme.Text != t.Text || st.Theme.Cursor != t.Accent {
		theme := editor.DefaultTheme(t)
		// A transparent, non-zero colour keeps the Pocket field visible.
		theme.Background = ui.RGBA(255, 255, 255, 0)
		theme.Tokens[editor.TokenHeading].Color = t.Text
		theme.Tokens[editor.TokenLink].Color = t.Accent
		theme.Tokens[editor.TokenCode].Color = t.Accent
		theme.Tokens[editor.TokenPunctuation].Color = t.TextMuted
		st.Theme = theme
	}
	p.decorate()
	frame := ui.Column(c.Key("prompt-field")).FillWidth().Grow(1).MinHeight(0).Radius(12).Border(1, t.Border).Background(t.Surface).Padding(8, 6).Clip()
	if pocket {
		frame = pocketField(c, frame)
	} else {
		frame.Padding(12, 14)
	}
	var field ui.Element
	frame.Children(func() {
		field = editor.View(c, st).Fill()
		if field.Focused() && pocket && pocketGlassEnabled(c) {
			frame.BorderColor(t.Text.Mix(t.Accent, .35).Alpha(.46))
		} else if field.Focused() && !pocket && !c.Preferences().HighContrast {
			frame.BorderColor(t.Text.Mix(t.Accent, .3).Alpha(.58))
		} else if field.Focused() {
			frame.BorderColor(t.Accent)
		}
		if st.Focused() != p.paint.focused {
			c.Invalidate()
		}
	})
	return field
}

// A slot can straddle two pieces of the buffer. Check only those boundaries
// that could contain a match instead of joining all the pieces on each edit.
func promptHasSlot(snap editor.Snapshot) bool {
	const slot = shelf.Placeholder
	found, offset := false, 0
	snap.Chunks(0, snap.Len(), func(piece string) bool {
		found = strings.Contains(piece, slot)
		if !found && offset+len(piece) < snap.Len() {
			for i := max(0, len(piece)-len(slot)+1); i < len(piece); i++ {
				if piece[i] == slot[0] && snap.Slice(offset+i, offset+i+len(slot)) == slot {
					found = true
					break
				}
			}
		}
		offset += len(piece)
		return !found
	})
	return found
}

func (p *promptEditor) prefixMatches(snap editor.Snapshot, end int) bool {
	if end != len(p.prefix) {
		return false
	}
	if p.paint.version == snap.Version() {
		return true
	}
	remaining := p.prefix
	snap.Chunks(0, end, func(s string) bool {
		if !strings.HasPrefix(remaining, s) {
			return false
		}
		remaining = remaining[len(s):]
		return true
	})
	return len(remaining) == 0
}

// State.VisibleLines is the previous frame's range. Leave room on either
// side for scrolling, and reuse the lexer state before the first line so
// changing a character at the end of a long note doesn't re-lex the prefix.
func (p *promptEditor) decorate() {
	st := &p.state
	snap := st.Buffer.Snapshot()
	first, last := st.VisibleLines()
	first = max(0, min(first-10, snap.LineCount()-1))
	last = min(snap.LineCount()-1, max(first+22, last+10))
	view := promptViewport{first, last, st.Selection(), st.Focused(), st.Composing(), snap.Version()}
	if p.paint == view {
		return
	}
	if (p.paint.version != view.version || p.paint.composing) && !view.composing {
		if p.version == view.version {
			p.hasSlot = strings.Contains(p.raw, shelf.Placeholder)
		} else {
			p.hasSlot = promptHasSlot(snap)
		}
	}
	p.marks = p.marks[:0]
	p.lineStyles = p.lineStyles[:0]
	lexer := st.Buffer.Language().Tokenizer
	start := snap.LineStart(first)
	if !p.prefixMatches(snap, start) {
		prefix := snap.Slice(0, start)
		suffix, ok := strings.CutPrefix(prefix, p.prefix)
		if !ok {
			p.lexState = 0
		}
		for line := range strings.SplitSeq(strings.TrimSuffix(suffix, "\n"), "\n") {
			p.tokens, p.lexState = lexer.Tokenize(line, p.lexState, p.tokens[:0])
		}
		p.prefix = prefix
	}
	p.paint = view
	state := p.lexState
	line, at := first-1, start
	visible := snap.Slice(start, snap.LineEnd(last))
	for text := range strings.SplitSeq(visible, "\n") {
		line++
		offset := at
		at += len(text) + 1
		before := state
		p.tokens, state = lexer.Tokenize(text, state, p.tokens[:0])
		// The lexer owns fenced code and multi-line comments.
		if before != 0 || state != 0 {
			continue
		}
		if text == "" && line > 0 && line+1 < snap.LineCount() {
			// Blank separators give paragraphs breathing room without using
			// a full row. Keep the insertion point full size when composing.
			if !view.focused || snap.LineOf(view.sel.Head) != line {
				p.lineStyles = append(p.lineStyles, editor.LineStyle{Line: line, Font: ui.Font{Size: 9}, LineHeight: 1.1})
			}
		}
		if len(p.tokens) == 0 {
			continue
		}
		p.formatLine(line, offset, text)
	}
	st.SetLineStyles(p.lineStyles)
	st.SetReplacements(p.marks)
}

func (p *promptEditor) replace(start, end int, display string) {
	p.marks = append(p.marks, editor.Replacement{Start: start, End: end, Text: display})
}

func (p *promptEditor) formatLine(line, at int, text string) {
	// Restore syntax under the caret, including during text composition.
	active := func(a, b int) bool {
		sel := p.paint.sel
		return p.paint.focused && sel.Start() <= at+b && sel.End() >= at+a
	}
	if p.tokens[0].Kind == editor.TokenHeading {
		title := strings.TrimLeft(text, " ")
		level := len(title) - len(strings.TrimLeft(title, "#"))
		if level > 0 && level <= 6 && level < len(title) {
			end := len(text) - len(title) + level + 1
			size := [6]float32{20, 18, 16, 15, 14, 14}[level-1]
			p.lineStyles = append(p.lineStyles, editor.LineStyle{Line: line, Font: ui.Font{Size: size, Weight: 600}})
			if !active(0, end) {
				p.replace(at, at+end, "")
			}
		}
		return
	}
	start := 0
	for i, t := range p.tokens {
		a, b := start, t.End
		start = b
		if a >= b {
			continue
		}
		span := text[a:b]
		switch t.Kind {
		case editor.TokenPunctuation:
			if len(span) != 1 || b >= len(text) || text[b] != ' ' {
				continue
			}
			if span == ">" {
				if !active(a, b) {
					p.replace(at+a, at+b, "▏")
				}
			} else if strings.ContainsAny(span, "-*+") {
				if i+2 < len(p.tokens) && p.tokens[i+2].Kind == editor.TokenKeyword && p.tokens[i+2].End == b+4 {
					if !active(a, b+4) {
						p.checkbox(at+a, at+b+4, text[b+2] != ' ')
					}
				} else if !active(a, b) {
					p.replace(at+a, at+b, "•")
				}
			}
		case editor.TokenStrong, editor.TokenEmphasis, editor.TokenCode:
			if active(a, b) {
				continue
			}
			n := 1
			for n*2 < len(span) && span[n] == span[0] && span[len(span)-1-n] == span[0] {
				n++
			}
			if n*2 < len(span) && span[:n] == span[len(span)-n:] {
				p.replace(at+a, at+a+n, "")
				p.replace(at+b-n, at+b, "")
			}
		case editor.TokenLink:
			if i+1 < len(p.tokens) && p.tokens[i+1].Kind == editor.TokenString && strings.HasPrefix(span, "[") && strings.HasSuffix(span, "]") {
				end := p.tokens[i+1].End
				if !active(a, end) {
					p.replace(at+a, at+a+1, "")
					p.replace(at+b-1, at+end, "")
				}
			}
		}
	}
}

func (p *promptEditor) checkbox(start, end int, done bool) {
	p.marks = append(p.marks, editor.Replacement{Start: start, End: end, Interactive: true,
		Content: func(c *ui.Context, box ui.Element, r editor.Replacement) {
			box.Children(func() {
				label := localizedText(c, "标记为完成", "Mark done")
				if done {
					label = localizedText(c, "标记为未完成", "Mark incomplete")
				}
				b := ui.ButtonBase(c).Fill().Center().Label(label).KeepFocus().Cursor(ui.CursorPointer).Role(ui.RoleCheckBox).Checked(done)
				b.Children(func() {
					square := ui.Box(c).Size(14, 14).Radius(4).Border(1, c.Theme().TextMuted).Center()
					if done {
						square.Background(c.Theme().Accent).BorderColor(c.Theme().Accent).Children(func() { glyph(c, "check-outline-regular", 11).TextColor(c.Theme().AccentText) })
					}
				})
				if b.Clicked() {
					mark := "x"
					if done {
						mark = " "
					}
					p.state.Buffer.Edit(editor.Edit{Start: r.End - 2, End: r.End - 1, Text: mark})
					c.Invalidate()
				}
			})
		}})
}
