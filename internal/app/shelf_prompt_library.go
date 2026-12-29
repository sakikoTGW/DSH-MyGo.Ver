package app

import (
	"fmt"
	"strings"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

// A prompt made by dropping text starts with the first 24 characters as
// its title. Show what follows that title, without changing the template.
func promptLibraryExcerpt(title, text string) string {
	text = strings.TrimSpace(text)
	title = strings.TrimSpace(title)
	if rest, ok := strings.CutPrefix(text, title); ok && (rest == "" || strings.IndexAny(rest, "\r\n:：") == 0) {
		text = strings.TrimLeft(rest, " \t\r\n:：")
	}
	preview := shelf.Preview(text, 112)
	if preview == title {
		return ""
	}
	if prefix, clipped := strings.CutSuffix(title, "…"); clipped && prefix != "" {
		if rest, ok := strings.CutPrefix(preview, prefix); ok {
			return "…" + strings.TrimSpace(rest)
		}
	}
	return preview
}

// Cache the display copy per mounted row. Dragging, applying or editing the
// template always uses the original Markdown, including any material slot.
type promptLibraryLabels struct {
	name, text, title, preview string
}

func (p *promptLibraryLabels) resolve(v shelf.Item) (string, string) {
	if p.name != v.Name || p.text != v.Text {
		p.name, p.text, p.title = v.Name, v.Text, v.Title()
		var excerpt shelfNoteExcerpt
		body := excerpt.preview(v.Text)
		if v.Name == "" || v.Name == shelf.Preview(v.Text, 24) {
			p.title = shelf.Preview(body, 24)
		}
		// Plain text joins a heading and its following paragraph with a space.
		if rest, ok := strings.CutPrefix(body, p.title+" "); ok {
			p.preview = rest
		} else {
			p.preview = promptLibraryExcerpt(p.title, body)
		}
	}
	return p.title, p.preview
}

func (s *shelfController) promptLibraryRow(c *ui.Context, v shelf.Item) {
	row := ui.Row(c).FillWidth().Height(64).AlignItems(ui.Center).Gap(2).Padding(0, 4).Radius(10)
	labels := ui.Local(row, "prompt-labels", func() promptLibraryLabels { return promptLibraryLabels{} })
	title, preview := labels.resolve(v)
	count := ""
	if n := len(v.Sources()); n == 1 {
		count = s.tr("1 项材料", "1 source")
	} else if n > 1 {
		count = fmt.Sprintf(s.tr("%d 项材料", "%d sources"), n)
	}
	pinIcon, pinLabel := "pin-outline-regular", s.tr("固定为快捷提示词", "Pin as quick prompt")
	if v.Pinned {
		pinIcon, pinLabel = "pin-fill-regular", s.tr("取消固定", "Unpin")
	}
	menu := func(m *ui.Menu) {
		// Pinning a quick prompt and adding it to the Pocket dock are
		// independent operations. The latter lives in the shared item menu.
		if m.Item(pinLabel).Chosen() {
			s.pin(v)
		}
		s.itemMenu(m, v)
	}
	t := c.Theme()
	d, over, dropped := shelfDrop(row, true)
	_, self := d.items.Get(v.ID)
	self = self && v.ID != ""
	if over && !self {
		row.Background(t.SurfacePressed)
		preview = s.tr("松开以生成草稿", "Release to prepare a draft")
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		apply := ui.ButtonBase(c.Key("apply")).Grow(1).MinWidth(0).Height(60).Padding(0, 8).
			Radius(8).Cursor(ui.CursorPointer).Label(s.tr("套用提示词", "Apply prompt") + " " + title).
			Description(count).Description(preview)
		if apply.Pressed() && !apply.Dragging() {
			apply.Background(t.SurfacePressed)
		} else if apply.FocusVisible() {
			apply.Background(shelfTint(c))
		}
		s.app.shelfSource(apply, shelf.Collection{v})
		shelfObserveActionDrag(c, apply)
		apply.ContextMenu(menu)
		apply.Children(func() {
			ui.Column(c).Fill().Justify(ui.Center).Gap(4).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					appText(c, title).Grow(1).MinWidth(0).SingleLine().FontSize(15).FontWeight(600).FixedLineHeight(21).Tooltip(title)
					if count != "" {
						appText(c, count).Shrink(0).SingleLine().FontSize(12).TextColor(t.TextMuted)
					}
				})
				if preview != "" {
					ink := t.TextMuted
					if over && !self {
						ink = t.Text
					}
					appText(c, preview).FillWidth().SingleLine().FontSize(13).FixedLineHeight(19).TextColor(ink).Tooltip(preview)
				}
			})
		})
		if apply.Clicked() && !dropped && !self {
			s.usePrompt(v)
		}
		// Keep a fixed slot so neither line reflows on hover. Pinned
		// prompts show a status mark and can be unpinned from the menu.
		if v.Pinned {
			ui.Box(c).Size(28, 28).Shrink(0).Center().Label(s.tr("快捷提示词", "Quick prompt")).Children(func() {
				glyph(c, pinIcon, 14).TextColor(shelfAccent(c))
			})
		} else {
			pin := shelfIcon(c.Key("quick"), pinIcon, pinLabel, false).Description(title)
			if !row.Hovered() && !apply.FocusVisible() && !pin.FocusVisible() && !pin.Hovered() {
				pin.Opacity(0)
			}
			if pin.Clicked() {
				s.pin(v)
			}
		}
		shelfIcon(c.Key("more"), "ellipsis-outline-regular", s.tr("更多操作", "More actions"), false).Description(title).Menu(menu)
	})
	if dropped && !self {
		s.take(d, shelfIntent{insert: true, quote: true, instruction: v.Text, prepend: v.Sources()})
	}
}
