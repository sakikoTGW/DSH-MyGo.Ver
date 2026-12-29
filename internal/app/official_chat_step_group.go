package app

import (
	"math"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

type stepGroupScrollState struct {
	scroll     ui.ScrollState
	sweepStart time.Time
}

// chatStepGroupView renders one ChatGroupSeat: a 24px process disclosure, its
// own initially collapsed body, and the official capped scrollport with edge
// fades. A running group replaces the idle activity glyph with a chevron on
// hover/focus and shimmers its title.
func (a *desktop) chatStepGroupView(c *ui.Context, row flowRow) {
	detail := a.chatTranscriptMode() == "standard" || a.chatTranscriptMode() == "detailed"
	title, icon := chatStepTitle(c, row.messages, row.stepClosed, detail)
	key := "step:" + row.key
	open := a.expanded[key]
	root := ui.Column(c.Key("step-root/" + a.sessionID + "/" + row.key)).FillWidth()
	state := ui.Local(root, "step-scroll", func() stepGroupScrollState { return stepGroupScrollState{} })
	fonts := a.chatFonts()
	active := !row.stepClosed && title != "" && !c.Preferences().ReduceMotion && !c.WindowHidden() && !c.Instant()
	var progress float32
	if active {
		// The highlight is off the text for the last half second. Skip
		// those frames instead of keeping the entire conversation repainting.
		const cycle = 1500 * time.Millisecond
		if state.sweepStart.IsZero() {
			state.sweepStart = c.Now()
		}
		elapsed := c.Now().Sub(state.sweepStart) % cycle
		progress = float32(elapsed) / float32(cycle)
		if elapsed < time.Second {
			c.After(time.Second / 60)
		} else {
			c.After(cycle - elapsed)
		}
	} else {
		state.sweepStart = time.Time{}
	}
	root.Children(func() {
		header := ui.ButtonBase(c.Key("step-header/" + row.key)).Row().Justify(ui.Start).FillWidth().
			Height(24).Padding(0).Gap(0).AlignItems(ui.Center).Label(title).
			Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
		if open {
			header.Height(32).Padding(0, 0, 8, 0)
		}
		hovered := header.Hovered()
		color := disclosureColor(c, hovered)
		header.TextColor(color)
		header.Children(func() {
			disclosureLeadingBox(c, icon, open, hovered || header.FocusWithin(), color)
			titleElement := chatStepGroupTitle(c, fonts, title, color, active, progress)
			titleElement.Grow(1).MinWidth(0)
		})
		if header.Clicked() {
			if !open {
				if row.stepClosed {
					state.scroll.Y = 0
				} else {
					state.scroll.Y = math.MaxFloat32
				}
			}
			open = a.toggleChatDetail(key, open)
		}
		if !open {
			return
		}
		maxHeight := min(float32(400), c.Root().Bounds().H*.5)
		if maxHeight <= 0 {
			maxHeight = 240
		}
		scroll := ui.Scroll(c.Key("step-body/" + row.key)).TrackScroll(&state.scroll).
			FillWidth().MaxHeight(maxHeight)
		scroll.Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				for _, m := range row.messages {
					a.messageView(c, m, false)
				}
			})
		})
		if state.scroll.MaxY > 1 {
			opaque := ui.RGBA(0, 0, 0, 1)
			top, bottom := opaque, opaque
			if state.scroll.Y > 1 {
				top = ui.Transparent
			}
			if state.scroll.Y < state.scroll.MaxY-1 {
				bottom = ui.Transparent
			}
			if top != opaque || bottom != opaque {
				height := state.scroll.Bounds(c).H
				if height <= 0 {
					height = maxHeight
				}
				fade := min(float32(.5), 24/height)
				scroll.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
					{Color: top, At: 0}, {Color: opaque, At: fade},
					{Color: opaque, At: 1 - fade}, {Color: bottom, At: 1},
				}})
			}
		}
	})
}

// chatStepGroupTitle builds the title text. A running title runs the same
// 1.5s sweep as TextShimmer over the glyphs, with the decorative content under
// a 105-degree mask; the highlight stays aligned while its band travels.
func chatStepGroupTitle(c *ui.Context, fonts chatFontPreferences, title string, base ui.Color, active bool, progress float32) ui.Element {
	if !active || title == "" {
		return appText(c, title).Font(fonts.textFamily).FontSize(14).FixedLineHeight(24).
			TextColor(base).SingleLine()
	}
	highlight := base.Mix(c.Theme().Text, .45)
	if !c.Theme().Dark {
		highlight = base.Mix(c.Theme().Text, .30)
	}
	sweep := float32(-1)
	const moving = float32(2.0 / 3.0)
	if progress < moving {
		sweep = -1 + 2*(progress/moving)
	} else {
		sweep = 1
	}
	// Borrow each glyph's UTF-8 slice from the title. Avoid creating a
	// separate string per character on every frame of the sweep.
	spans := make([]ui.Span, 0, utf8.RuneCountInString(title))
	widths := make([]float32, 0, cap(spans))
	total := float32(0)
	for len(title) > 0 {
		r, size := utf8.DecodeRuneInString(title)
		width := float32(size) * .5
		if r >= 0x2E80 {
			width = 1
		}
		if r == ' ' {
			width = .3
		}
		spans = append(spans, ui.Span{Text: title[:size]})
		title = title[size:]
		widths = append(widths, width)
		total += width
	}
	at := float32(0)
	for i := range spans {
		center := (at + widths[i]/2) / total
		local := center - sweep
		intensity := float32(0)
		switch {
		case local <= 0 || local >= 1:
		case local < .4:
			intensity = local / .4
		case local <= .6:
			intensity = 1
		default:
			intensity = (1 - local) / .4
		}
		color := base
		if intensity > 0 {
			color = base.Mix(highlight, intensity)
		}
		spans[i].Color = color
		at += widths[i]
	}
	return ui.RichText(c, spans...).Font(fonts.textFamily).FontSize(14).FixedLineHeight(24).SingleLine()
}
