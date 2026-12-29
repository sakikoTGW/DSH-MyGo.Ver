package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

// MyGo lays out a TextArea paragraph at a time. A minified document may
// have no paragraph breaks, so also bound the work for a single line.
// These are view boundaries only. No separator is added to the source.
const shelfLongLine = 8 << 10

func shelfTextChunks(text string, line, page int) []string {
	var chunks []string
	for len(text) > line {
		end := 0
		for len(text)-end > line && end+line <= page {
			n := strings.LastIndexByte(text[end:end+line], '\n')
			if n < 0 {
				break
			}
			end += n + 1
		}
		if len(text)-end <= line && len(text) <= page {
			break
		}
		if end == 0 {
			end = line
			for end > line-utf8.UTFMax && !utf8.RuneStart(text[end]) {
				end--
			}
			if text[end-1] == '\r' && text[end] == '\n' {
				end--
			}
		}
		chunks = append(chunks, text[:end])
		text = text[end:]
	}
	return append(chunks, text)
}

func (s *shelfController) longPreview(c *ui.Context, v shelf.Item) {
	column := ui.Column(c).Key(v.ID).FillWidth().Grow(1).MinHeight(0)
	type view struct {
		rows   []string
		scroll ui.ListState
	}
	p := ui.Local(column, "long-preview", func() view {
		return view{rows: shelfTextChunks(v.Text, 1024, 1024)}
	})
	column.Children(func() {
		ui.List(c, &p.scroll, len(p.rows), func(i int) {
			// The row boundary already supplies the last line break.
			text := strings.TrimSuffix(strings.TrimSuffix(p.rows[i], "\n"), "\r")
			appText(c, text).FillWidth().Wrap().Selectable()
		}).FillWidth().Grow(1).MinHeight(0)
	})
}

type shelfEditPages struct {
	parts    []string
	at, size int
	live     *promptEditor
}

func (s *shelfController) editedEntry() shelf.Item {
	// A shortcut can read the draft before this frame builds the editor.
	if p := s.editPages.live; p != nil {
		p.syncText(s.entry)
	}
	v := *s.entry
	if len(s.editPages.parts) > 0 {
		v.Text = strings.Join(s.editPages.parts, "")
	}
	return v
}

func (s *shelfController) finishEdit() {
	s.entry = nil
	s.entryOriginal = shelf.Item{}
	s.editPages = shelfEditPages{}
}

func (s *shelfController) entryBody(c *ui.Context, v *shelf.Item) ui.Element {
	p := &s.editPages
	if len(p.parts) == 0 {
		if len(v.Text) <= shelfLongLine {
			return ui.TextArea(c, &v.Text)
		}
		p.parts = shelfTextChunks(v.Text, shelfLongLine, 1<<18)
		p.size = len(p.parts[0])
	}
	// A second large paste can arrive while editing any page.
	if len(p.parts[p.at]) > p.size+shelfLongLine {
		extra := shelfTextChunks(p.parts[p.at], shelfLongLine, 1<<18)
		p.parts = slices.Replace(p.parts, p.at, p.at+1, extra...)
		p.size = len(p.parts[p.at])
	}
	at := p.at
	if n := len(p.parts); n > 1 {
		ui.Row(c).FillWidth().Height(26).AlignItems(ui.Center).Gap(4).Children(func() {
			if pocketButton(c, s.tr("首页", "First"), false).Disabled(at == 0).Clicked() {
				p.at = 0
			}
			ui.Box(c).Grow(1)
			if shelfIcon(c, "chevron-left-outline-regular", s.tr("上一页", "Previous page"), false).Disabled(at == 0).Clicked() {
				p.at--
			}
			appText(c, fmt.Sprintf("%d / %d", at+1, n)).FontSize(12).TextColor(c.Theme().TextMuted)
			if shelfIcon(c, "chevron-right-outline-regular", s.tr("下一页", "Next page"), false).Disabled(at == n-1).Clicked() {
				p.at++
			}
			ui.Box(c).Grow(1)
			if pocketButton(c, s.tr("末页", "Last"), false).Disabled(at == n-1).Clicked() {
				p.at = n - 1
			}
		})
	}
	body := ui.TextArea(c.Key(p.at), &p.parts[p.at])
	if at != p.at {
		p.size = len(p.parts[p.at])
		body.SetTextSelection(0, 0).Focus()
	}
	return body
}
