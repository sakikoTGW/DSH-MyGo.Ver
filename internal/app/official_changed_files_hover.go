package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	changedFileHoverDelay = 500 * time.Millisecond
	changedFileHoverFade  = 100 * time.Millisecond
	changedFileHoverGap   = 100 * time.Millisecond
	changedFileHoverMaxH  = float32(420)
)

type changedFileHoverState struct {
	since     time.Time
	hovered   bool
	open      bool
	dismissed bool
	requested bool
	entry     *changesDiffEntry
	rect      ui.Rect
}

func changedFileHoverWidth(cardWidth float32) float32 {
	return max(float32(0), cardWidth-48)
}

func changedFileHoverHeight(viewportHeight float32) float32 {
	return min(changedFileHoverMaxH, max(float32(0), viewportHeight-32))
}

// changedFileHoverDwell advances the pointer-rest state. It returns true only
// on the first frame at or after the full dwell; leaving cancels that wait and
// releases a prior dismissal so the same row can be hovered again.
func changedFileHoverDwell(state *changedFileHoverState, now time.Time, hovered bool) bool {
	if !hovered {
		state.since = time.Time{}
		state.hovered = false
		state.dismissed = false
		return false
	}
	if state.open || state.dismissed {
		return false
	}
	if !state.hovered {
		state.hovered = true
		state.since = now
		return false
	}
	if waited := now.Sub(state.since); waited < changedFileHoverDelay {
		return false
	}
	state.open = true
	return true
}

// changedFileHover adds a lazy unified diff preview to a ChangedFiles row (or
// the single-file header). The Host comparison is requested only once, after
// the 500ms dwell opens the preview; an unopened/quickly crossed row never
// calls changesIndex.diffFor.
func (a *desktop) changedFileHover(c *ui.Context, anchor ui.Element, turn, index int, cardWidth float32, file changedFile) {
	state := ui.Local(anchor, "changed-file-hover", func() changedFileHoverState { return changedFileHoverState{} })
	anchorHovered := anchor.Hovered()
	if anchor.Clicked() {
		state.open = false
		state.since = time.Time{}
		state.dismissed = true
		state.requested = false
		state.entry = nil
		state.rect = ui.Rect{}
		state.hovered = anchorHovered
		return
	}
	if !state.open {
		if !changedFileHoverDwell(state, c.Now(), anchorHovered) {
			if anchorHovered && !state.dismissed {
				remaining := changedFileHoverDelay - c.Now().Sub(state.since)
				if remaining > 0 {
					c.After(remaining)
				}
			}
			return
		}
		state.rect = ui.Rect{}
	}

	if !state.requested {
		var ready bool
		state.entry, ready = a.requestChangedFileHoverDiff(turn, index)
		if ready {
			state.requested = true
		} else {
			c.After(100 * time.Millisecond)
		}
	}

	width := changedFileHoverWidth(cardWidth)
	if width <= 0 {
		width = changedFileHoverWidth(anchor.Bounds().W)
	}
	maxHeight := changedFileHoverHeight(c.Root().Bounds().H)
	open := true
	ui.PopoverBaseHover(c, anchor, &open, changedFileHoverGap, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTopStart, ui.AnchorBottomStart).Margin(4, 0, 0, 24)
		panel.Column().Width(width).MaxHeight(maxHeight).Padding(10, 12).Gap(6).
			Radius(12).Background(hoverCardSurface).Border(.5, ui.Hex("#4a4a4c")).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, .22)).Selectable().
			Transition(ui.ElementTransition{
				Duration: changedFileHoverFade,
				Ease:     ui.Linear,
				Enter:    &ui.Motion{Opacity: 0},
				Exit:     &ui.Motion{Opacity: 0},
			}).Children(func() {
			path := file.path
			if path == "" {
				path = file.display
			}
			if state.entry != nil && state.entry.loaded && state.entry.diff != nil && state.entry.diff.Path != "" {
				path = state.entry.diff.Path
			}
			ui.ScrollHorizontal(c).FillWidth().Height(20).Scrollbars(false).Children(func() {
				appText(c, path).Font(a.chatFonts().codeFamily).FontSize(12).FixedLineHeight(20).
					TextColor(hoverCardLabelTertiary).SingleLine().Shrink(0)
			})
			a.changedFileHoverDiffBody(c, state.entry, !state.requested, max(float32(0), maxHeight-48))
		})
		state.rect = panel.Bounds()
	})
	state.open = open
	if !open {
		state.entry = nil
		state.requested = false
		state.rect = ui.Rect{}
		state.since = time.Time{}
		state.dismissed = anchorHovered
		state.hovered = anchorHovered
	}
}

// requestChangedFileHoverDiff resolves the Host announcement and asks for one
// file comparison. A nil result is an ordinary unavailable state, not a panic.
func (a *desktop) requestChangedFileHoverDiff(turn, fileIndex int) (*changesDiffEntry, bool) {
	index := a.ensureChangesIndex()
	if index == nil {
		return nil, true
	}
	if index.loading || !index.loaded {
		return nil, false
	}
	seq, ok := index.byTurn[turn]
	if !ok {
		return nil, true
	}
	return index.diffFor(a, seq, fileIndex), true
}

func (a *desktop) changedFileHoverDiffBody(c *ui.Context, entry *changesDiffEntry, pending bool, maxBodyHeight float32) {
	if pending {
		appText(c, officialStreamText(c, "正在读取改动…", "Reading changes…")).
			FontSize(12).FixedLineHeight(18).TextColor(hoverCardLabelSecondary)
		return
	}
	if entry == nil {
		appText(c, officialStreamText(c, "无法读取改动", "Unable to read changes")).
			FontSize(12).FixedLineHeight(18).TextColor(hoverCardLabelSecondary)
		return
	}
	if !entry.loaded || entry.loading {
		appText(c, officialStreamText(c, "正在读取改动…", "Reading changes…")).
			FontSize(12).FixedLineHeight(18).TextColor(hoverCardLabelSecondary)
		return
	}
	if entry.err != "" || entry.diff == nil || entry.diff.Kind != "text" {
		appText(c, officialStreamText(c, "无法读取改动", "Unable to read changes")).
			FontSize(12).FixedLineHeight(18).TextColor(hoverCardLabelSecondary)
		return
	}
	if len(entry.diff.Hunks) == 0 {
		appText(c, officialStreamText(c, "没有文本改动", "No text changes")).
			FontSize(12).FixedLineHeight(18).TextColor(hoverCardLabelSecondary)
		return
	}
	body := ui.ScrollBoth(c).FillWidth().MinHeight(min(float32(18), maxBodyHeight)).
		MaxHeight(maxBodyHeight).Scrollbars(false)
	body.Children(func() {
		column := ui.Column(c).Shrink(0)
		column.Children(func() {
			for _, hunk := range entry.diff.Hunks {
				for _, line := range hunk.Lines {
					line := strings.TrimSuffix(line, "\r")
					color := hoverCardLabelSecondary
					if strings.HasPrefix(line, "+") {
						color = ui.Hex("#7ee787")
					} else if strings.HasPrefix(line, "-") {
						color = ui.Hex("#ff7b72")
					}
					appText(c, line).Font(a.chatFonts().codeFamily).FontSize(a.chatFonts().codeSize).
						FixedLineHeight(18).TextColor(color).SingleLine().Shrink(0)
				}
			}
		})
	})
}
