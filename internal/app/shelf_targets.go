package app

import (
	"slices"
	"time"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

// Dropping a new item onto Compare uses the ordered selection as its
// baseline. Dragging the selection itself must not include it twice.
func shelfJoined(base, extra shelf.Collection) shelf.Collection {
	if len(base) == 0 {
		return extra
	}
	out := slices.Clone(base)
	for _, v := range extra {
		if v.ID != "" {
			if previous, ok := base.Get(v.ID); ok {
				previous.Pinned = v.Pinned
				if previous == v {
					continue
				}
			}
		}
		out = append(out, v)
	}
	return out
}

// Use the item under the pointer, never an unrelated pending selection.
// A saved prompt works in either direction: drop material on the prompt,
// or take the prompt to the original message without first collecting it.
func (s *shelfController) combineHere(target shelf.Item, d shelfDrag) {
	intent := shelfIntent{insert: true, quote: true}
	if len(d.items) == 1 && d.items[0].Kind == shelf.Prompt {
		p := d.items[0]
		intent.instruction = p.Text
		intent.prepend = p.Sources()
		d = shelfDrag{items: shelf.Collection{target}}
		for _, v := range intent.prepend {
			if sameShelfExcerpt(v, target) {
				d.items = shelf.Collection{v}
				break
			}
		}
	} else {
		intent.prepend = shelf.Collection{target}
		// A drag released back on the source is a cancellation. If the same
		// message also belongs to the group, leave that group's order intact.
		for _, v := range d.items {
			if sameShelfExcerpt(v, target) {
				if len(d.items) == 1 {
					return
				}
				intent.prepend = nil
				break
			}
		}
	}
	s.take(d, intent)
}

func sameShelfExcerpt(a, b shelf.Item) bool {
	return a.Kind == b.Kind && a.Text == b.Text && a.Language == b.Language && a.Origin == b.Origin
}

func shelfCombinationHint(c *ui.Context, b ui.Element, d shelfDrag) {
	label := localizedText(c, "一起引用到草稿", "Quote together in draft")
	if len(d.items) == 1 && d.items[0].Kind == shelf.Prompt {
		label = localizedText(c, "用提示词准备草稿", "Use prompt in draft") + " · " + shelf.Preview(d.items[0].Title(), 16)
	}
	b.Background(c.Theme().SurfacePressed).TextColor(c.Theme().Text)
	r := b.Bounds()
	w, _ := c.Size()
	if w < 120 || r.W == 0 {
		return
	}
	// Copy and timestamp controls share this row. Leave the text above
	// visible, including while the user decides whether to release.
	x, y := r.X+r.W+8, r.Y+(r.H-30)/2
	if x+284 > w {
		x = r.X - 286
		if x < 6 {
			x, y = 6, r.Y+r.H+4
		}
	}
	ui.Overlay(c, func() {
		chatDropTip(ui.Row(c)).Absolute().Left(x).Top(y).MaxWidth(min(278, w-12)).Children(func() {
			appText(c, label).FontSize(13).FixedLineHeight(18).TextColor(hoverCardLabelPrimary).SingleLine().MinWidth(0)
		})
	})
}

func shelfRevealDeadline(c *ui.Context) *time.Time {
	return ui.Local(c.Root(), "shelf-caption-actions", func() time.Time { return time.Time{} })
}

// The caption is drawn before the sidebar and editor. Once a more specific
// target is picked, remove the earlier actions on the next paint.
func dismissShelfCaption(c *ui.Context) {
	until := shelfRevealDeadline(c)
	if !until.IsZero() {
		*until = time.Time{}
		c.Invalidate()
	}
}

// A value target on the root must deliver a real operation. Only a mounted
// composer registers it, so unrelated pages cannot claim successful drops.
func (a *desktop) shelfWindowTarget(c *ui.Context, target ui.Element) (shelfDrag, bool, bool) {
	if !mygoExtras {
		return shelfDrag{}, false, false
	}
	d, over, drop := shelfDrop(target, false)
	if drop {
		dismissShelfCaption(c)
		a.dropIntoComposer(c, d)
	} else if over {
		until := shelfRevealDeadline(c)
		if !c.Now().Before(*until) {
			c.Invalidate()
		}
		*until = c.Now().Add(640 * time.Millisecond)
	}
	return d, over, drop
}

// Reveal actions in the otherwise unused caption only for the duration of
// a drag. A short grace interval bridges the gaps between individual targets.
// A menu, modal or narrow caption always takes priority.
func (a *desktop) shelfCaptionTargets(c *ui.Context, over, dropped bool) {
	width, _ := c.Size()
	if width < 745 || a.importOpen || a.titleMenuOpen != "" || a.account.loginOpen || a.account.signOutOpen {
		return
	}
	until := shelfRevealDeadline(c)
	if over {
		*until = c.Now().Add(640 * time.Millisecond)
	}
	if dropped || c.KeyDown(ui.KeyEscape) {
		*until = time.Time{}
	}
	if until.IsZero() {
		return
	}
	// Recheck the hovered child before expiring, including when the
	// pointer hasn't moved since the previous timer was scheduled.
	defer func() {
		if remaining := until.Sub(c.Now()); remaining > 0 {
			c.After(remaining)
		} else {
			*until = time.Time{}
			c.Invalidate()
		}
	}()
	ui.Row(c).MarginStart(8).Gap(5).AlignItems(ui.Center).Children(func() {
		for i, t := range []struct {
			label  string
			action shelfIntent
		}{
			{localizedText(c, "引用到草稿", "Quote"), shelfIntent{insert: true, quote: true}},
			{localizedText(c, "存为提示词", "New prompt"), shelfIntent{makePrompt: true}},
			{localizedText(c, "解释", "Explain"), shelfIntent{insert: true, quote: true, instruction: localizedText(c, "请用通俗的语言解释以下内容。", "Explain the following in plain language.")}},
		} {
			if width < 835 && i == 2 {
				break
			}
			zone := ui.Box(c).Label(t.label).Padding(0, 10).Height(28).Center().Radius(7).Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
			d, hover, drop := shelfDrop(zone, true)
			if hover {
				zone.Background(c.Theme().SurfacePressed)
				*until = c.Now().Add(640 * time.Millisecond)
			}
			zone.Children(func() { appText(c, t.label).FontSize(13).SingleLine() })
			if drop {
				*until = time.Time{}
				a.localShelf().take(d, t.action)
			}
		}
	})
}
