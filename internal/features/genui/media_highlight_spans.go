package genui

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// genuiHighlightSpans retains the complete source and its TextMate line state
// even when a collapsed diff displays only the first and last few rows. The
// owner's native local state bounds the cache to that rendered diff's lifetime.
func genuiHighlightSpans(c *ui.Context, owner ui.Element, source, path string, line int, fontSize float32) []ui.Span {
	language := genuiHighlightLanguageFor(path)
	if language == nil || line < 0 {
		return nil
	}
	highlighter := ui.Local(owner, "shiki-spans:"+path+"\x00"+source, func() genuiAsyncHighlighter {
		text := editor.NewBuffer(source).Snapshot()
		return genuiAsyncHighlighter{language: language.Name, text: text, requested: -1, invalidate: c.Invalidate}
	})
	if line >= highlighter.text.LineCount() {
		return nil
	}
	text := highlighter.text.Line(line)
	tokens, ready := highlighter.Tokens(line, text, nil)
	if !ready {
		return nil
	}
	theme := editor.DefaultTheme(c.Theme())
	spans := make([]ui.Span, 0, len(tokens))
	start := 0
	for _, token := range tokens {
		end := min(token.End, len(text))
		if end <= start {
			continue
		}
		style := theme.Tokens[token.Kind]
		span := ui.Span{Text: text[start:end], Size: fontSize, Color: theme.TokenColor(token.Kind), Italic: style.Italic}
		if style.Bold {
			span.Weight = 700
		}
		spans = append(spans, span)
		start = end
	}
	return spans
}
