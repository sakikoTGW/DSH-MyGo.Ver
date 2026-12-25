package genui

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

type basicsInlineRun struct {
	text, href                      string
	bold, mark, code, math, display bool
}

var basicsInlineCache = struct {
	sync.Mutex
	runs  map[string][]basicsInlineRun
	order []string
}{runs: map[string][]basicsInlineRun{}}

// basicsInline uses the official phrasing vocabulary (code, strong, highlight,
// links and TeX), not block Markdown. Fences and their newlines remain literal.
// The returned native text can be styled and sized like ui.Text by its caller.
func basicsInline(c *ui.Context, source string, size float32, color ui.Color, opts Options) ui.Element {
	return basicsInlineWith(c, source, size, color, opts, true)
}
func basicsInlineLabel(c *ui.Context, source string, size float32, color ui.Color, opts Options) ui.Element {
	return basicsInlineWith(c, source, size, color, opts, false)
}
func basicsInlineCaps(c *ui.Context, source string, size float32, color ui.Color, opts Options) ui.Element {
	return basicsInlineWith(c, source, size, color, opts, false, true)
}
func basicsInlineWith(c *ui.Context, source string, size float32, color ui.Color, opts Options, links bool, uppercase ...bool) ui.Element {
	caps := len(uppercase) > 0 && uppercase[0]
	return basicsInlineBuild(c, source, size, color, opts, links, caps, 0)
}
func basicsInlineUnit(c *ui.Context, source string, size float32, color ui.Color, opts Options, start float32) ui.Element {
	return basicsInlineBuild(c, source, size, color, opts, true, false, start).LetterSpacing(0)
}
func basicsInlineBuild(c *ui.Context, source string, size float32, color ui.Color, opts Options, links, caps bool, start float32) ui.Element {
	if !strings.ContainsAny(source, "`*=$\\[~") {
		if caps {
			source = strings.ToUpper(source)
		}
		if start > 0 {
			return ui.RichText(c, ui.Span{Text: source, PaddingStart: start}).FontSize(size).TextColor(color).Wrap().PreserveSpaces()
		}
		return ui.Text(c, source).FontSize(size).TextColor(color).Wrap().PreserveSpaces()
	}
	runs := basicsInlineRuns(source)
	type piece struct {
		spans []ui.Span
		href  string
	}
	var pieces []piece
	objects := map[int]basicsMathBox{}
	runes := 0
	var logical strings.Builder
	hasCode := false
	for _, run := range runs {
		if caps && !run.math && !run.code {
			run.text = strings.ToUpper(run.text)
		}
		logical.WriteString(run.text)
		sp := ui.Span{Text: run.text}
		if runes == 0 {
			sp.PaddingStart = start
		}
		if run.bold {
			sp.Weight = 680
			sp.Color = c.Theme().Text
		}
		if run.mark {
			sp.Background = c.Theme().Accent.Alpha(.20)
			sp.PaddingX = 3
			sp.Radius = 4
		}
		if run.code {
			hasCode = true
			box := basicsInlineCode(c, run.text, size, opts, run.bold)
			sp.Text = "\ufffc"
			sp.ObjectWidth = max(1, box.w)
			sp.ObjectHeight = box.h
			sp.ObjectDescent = box.d
			objects[runes] = box
			sp.Background = ui.Transparent
			sp.PaddingX = 0
			sp.PaddingY = 0
			sp.Radius = 0
		}
		if run.math {
			box, err := basicsMathGeometry(run.text, size, run.display)
			if err == nil {
				sp.Text = "\ufffc"
				sp.ObjectWidth = max(1, box.w)
				sp.ObjectHeight = box.h
				sp.ObjectDescent = box.d
				objects[runes] = box
			} else {
				sp.Color = c.Theme().Danger
			}
		}
		href := run.href
		if !links {
			href = ""
		}
		if len(pieces) == 0 || pieces[len(pieces)-1].href != href {
			pieces = append(pieces, piece{href: href})
		}
		pieces[len(pieces)-1].spans = append(pieces[len(pieces)-1].spans, sp)
		runes += utf8.RuneCountInString(sp.Text)
	}
	root := ui.RichText(c).FontSize(size).TextColor(color).Wrap().PreserveSpaces()
	if hasCode {
		root = root.Label(logical.String())
	}
	root.Children(func() {
		for _, p := range pieces {
			if p.href != "" && basicsInlineExternal(p.href) && ui.SafeToOpen(p.href) {
				ui.Link(c, "", p.href).Disabled(opts.Disabled).Children(func() { ui.RichText(c, p.spans...) })
			} else if target, ok := basicsParseFileLink(p.href); p.href != "" && ok && opts.OnAction != nil {
				ui.RichText(c, p.spans...).TextColor(c.Theme().Accent).Underline().UnderlineOffset(2).Role(ui.RoleLink).Focusable().Disabled(opts.Disabled).OnClick(func() {
					a := Action{Kind: "open-file", ID: target.path, Value: target.path}
					if target.line > 0 {
						a.Form = map[string]any{"line": target.line}
					}
					opts.OnAction(a)
				})
			} else {
				ui.RichText(c, p.spans...)
			}
		}
	})
	if len(objects) > 0 {
		root = root.DrawObjects(func(p *ui.Painter, at int, r ui.Rect) {
			if box, ok := objects[at]; ok {
				box.draw(p, r, color)
			}
		})
	}
	return root
}
func basicsInlineRuns(source string) []basicsInlineRun {
	basicsInlineCache.Lock()
	runs, ok := basicsInlineCache.runs[source]
	basicsInlineCache.Unlock()
	if ok {
		return runs
	}
	runs = basicsInlineScan(source, basicsInlineRun{}, 0)
	basicsInlineCache.Lock()
	defer basicsInlineCache.Unlock()
	if len(basicsInlineCache.order) >= 1024 {
		delete(basicsInlineCache.runs, basicsInlineCache.order[0])
		basicsInlineCache.order = basicsInlineCache.order[1:]
	}
	basicsInlineCache.runs[source] = runs
	basicsInlineCache.order = append(basicsInlineCache.order, source)
	return runs
}
func basicsInlineScan(source string, style basicsInlineRun, depth int) []basicsInlineRun {
	if depth >= 8 {
		style.text = source
		return []basicsInlineRun{style}
	}
	var out []basicsInlineRun
	add := func(text string, st basicsInlineRun) {
		if text != "" {
			st.text = text
			out = append(out, st)
		}
	}
	plain := 0
	flush := func(i int) { add(source[plain:i], style) }
	for i := 0; i < len(source); {
		// Fence contents are literal, including inline markers and real newlines.
		if source[i] == '`' || source[i] == '~' {
			j := i
			for j < len(source) && source[j] == source[i] {
				j++
			}
			if j-i >= 3 {
				end := len(source)
				for k := j; k < len(source); k++ {
					if source[k] == source[i] {
						l := k
						for l < len(source) && source[l] == source[i] {
							l++
						}
						if l-k >= j-i {
							end = l
							break
						}
						k = l - 1
					}
				}
				flush(i)
				add(source[i:end], style)
				i = end
				plain = i
				continue
			}
		}
		if source[i] == '`' && (i == 0 || source[i-1] != '`') {
			if j := strings.IndexAny(source[i+1:], "`\n"); j >= 0 && source[i+1+j] == '`' {
				end := i + 1 + j
				if end+1 == len(source) || source[end+1] != '`' {
					flush(i)
					st := style
					st.code = true
					add(source[i+1:end], st)
					i = end + 1
					plain = i
					continue
				}
			}
		}
		if source[i] == '\\' && i+1 < len(source) && (source[i+1] == '$' || source[i+1] == '\\') {
			flush(i)
			add(source[i+1:i+2], style)
			i += 2
			plain = i
			continue
		}
		open, close := "", ""
		display := false
		if strings.HasPrefix(source[i:], `\(`) {
			open, close = `\(`, `\)`
		} else if strings.HasPrefix(source[i:], `\[`) {
			open, close = `\[`, `\]`
			display = true
		} else if source[i] == '$' && (i == 0 || (source[i-1] != '\\' && source[i-1] != '$')) {
			if strings.HasPrefix(source[i:], "$$") {
				open, close = "$$", "$$"
				display = true
			} else if i+1 < len(source) && !unicode.IsSpace(rune(source[i+1])) && source[i+1] != '$' {
				open, close = "$", "$"
			}
		}
		if open != "" {
			start := i + len(open)
			matched := false
			for j := start; j < len(source); j++ {
				if !display && open == "$" && source[j] == '\n' {
					break
				}
				if source[j] == '\\' && close[0] == '$' {
					j++
					continue
				}
				if !strings.HasPrefix(source[j:], close) {
					continue
				}
				end := j + len(close)
				if open == "$" && (j == start || unicode.IsSpace(rune(source[j-1])) || (end < len(source) && (source[end] == '$' || source[end] >= '0' && source[end] <= '9'))) {
					continue
				}
				flush(i)
				st := style
				st.math = true
				st.display = display
				add(source[start:j], st)
				i = end
				plain = i
				matched = true
				break
			}
			if matched {
				continue
			}
		}
		if strings.HasPrefix(source[i:], "**") || strings.HasPrefix(source[i:], "==") {
			marker := source[i : i+2]
			if j := strings.Index(source[i+2:], marker); j > 0 {
				end := i + 2 + j
				flush(i)
				st := style
				if marker == "**" {
					st.bold = true
				} else {
					st.mark = true
				}
				out = append(out, basicsInlineScan(source[i+2:end], st, depth+1)...)
				i = end + 2
				plain = i
				continue
			}
		}
		if source[i] == '[' {
			if j := strings.IndexAny(source[i+1:], "]\n"); j >= 0 && source[i+1+j] == ']' {
				endLabel := i + 1 + j
				if endLabel+1 < len(source) && source[endLabel+1] == '(' {
					if k := strings.IndexAny(source[endLabel+2:], ") \t\r\n"); k > 0 && source[endLabel+2+k] == ')' {
						end := endLabel + 2 + k
						flush(i)
						st := style
						st.href = source[endLabel+2 : end]
						out = append(out, basicsInlineScan(source[i+1:endLabel], st, depth+1)...)
						i = end + 1
						plain = i
						continue
					}
				}
			}
		}
		i++
	}
	flush(len(source))
	return out
}
