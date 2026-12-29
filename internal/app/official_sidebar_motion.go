package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

var (
	sidebarEase     = ui.CubicBezier(.4, 0, .2, 1)
	sidebarRowsEase = ui.CubicBezier(0, 0, .58, 1)
)

type sidebarListIdentity struct {
	query, order           string
	archived, archivedOnly bool
	reduced, loading       bool
}

type sidebarMotionState struct {
	trackReady, trackAnimated bool
	searchWasOpen, keyboard   bool
	trackWidth, viewport      float32
	wideOpacity               float32
	trackAt                   time.Time
	rows                      sidebarListMotion
}

type sidebarListMotion struct {
	mode, reset           string
	armed, ready, animate bool
	frame                 uint64
	items                 map[string]sidebarItemMotion
}

type sidebarItemMotion struct {
	frame    uint64
	born     time.Time
	entering bool
	stopAt   int64 // Live stop receipt in ms, independent of transcript time.
}

// Only an existing row can settle into the stopped state. Restoring an
// unread row from history or expanding the sidebar must not replay it.
func (s *sidebarListMotion) stopped(id string, now time.Time) {
	key := "session:" + id
	if item, visible := s.items[key]; visible {
		item.stopAt = now.UnixMilli()
		s.items[key] = item
	}
}

func (a *desktop) syncSidebarMotion(c *ui.Context, frame ui.Element) {
	state := &a.sidebarMotion
	width, _ := c.Size()
	target := a.sidebarTargetWidth(c)
	snap := !state.trackReady || width != state.viewport || a.sidebarDrag.active || !state.trackAnimated
	if snap {
		state.trackWidth = frame.Jump("sidebar-track", target)
		state.trackAnimated = false
	} else {
		state.trackWidth = frame.AnimateTo("sidebar-track", target, ui.Animation{Duration: 300 * time.Millisecond, Ease: sidebarEase})
		if frame.Settled("sidebar-track") {
			state.trackAnimated = false
		}
	}
	if target == 0 {
		state.wideOpacity = frame.Jump("sidebar-wide", 0)
	} else if snap {
		state.wideOpacity = frame.Jump("sidebar-wide", 1)
	} else {
		state.wideOpacity = frame.AnimateTo("sidebar-wide", 1, ui.Animation{Duration: 200 * time.Millisecond, Ease: sidebarEase})
	}
	if !state.trackReady {
		c.Invalidate()
	}
	state.trackReady, state.viewport, state.trackAt = true, width, c.Now()
	if target == 0 {
		state.rows = sidebarListMotion{}
	}
}

func (a *desktop) sidebarWidth(c *ui.Context) float32 {
	width, _ := c.Size()
	state := &a.sidebarMotion
	if state.trackReady && state.trackAt.Equal(c.Now()) && state.viewport == width {
		return state.trackWidth
	}
	return a.sidebarTargetWidth(c)
}

func (a *desktop) beginSidebarRows(c *ui.Context, list ui.Element) {
	if c.Root().PressedInside() {
		a.sidebarMotion.keyboard = false
	} else if len(c.KeysDown()) > 0 {
		a.sidebarMotion.keyboard = true
	}
	state := &a.sidebarMotion.rows
	mode := "tree"
	if strings.TrimSpace(a.workspaceQuery) != "" {
		mode = "search"
	}
	if state.mode != mode {
		*state = sidebarListMotion{mode: mode, items: map[string]sidebarItemMotion{}}
	}
	if list.PressedInside() || list.FocusWithin() && len(c.KeysDown()) > 0 {
		state.armed = true
	}
	reset := mode + ":" + a.workspaceViewGroupBy() + ":" + a.workspaceQuery + ":" + a.workspaceSort + ":" + strconv.FormatBool(a.showArchived) + ":" + strconv.FormatBool(a.archiveOnly)
	ready := !a.connecting
	state.animate = mode == "tree" && state.armed && state.ready && ready && state.reset == reset && !c.Preferences().ReduceMotion
	state.ready, state.reset = ready, reset
	state.frame++
	for key, item := range state.items {
		if item.frame+1 < state.frame {
			delete(state.items, key)
		}
	}
}

func (a *desktop) sidebarPositionTransition() ui.ElementTransition {
	transition := ui.ElementTransition{Duration: -1, ExitDuration: -1, Position: true}
	if a.sidebarMotion.rows.animate {
		transition.Duration = 200 * time.Millisecond
		transition.Ease = sidebarRowsEase
	}
	return transition
}

func (a *desktop) sidebarAnimatedRow(c *ui.Context, key string) ui.Element {
	state := &a.sidebarMotion.rows
	if state.items == nil {
		state.items = map[string]sidebarItemMotion{}
	}
	row := ui.ButtonBase(c.Key(key))
	transition := a.sidebarPositionTransition()
	if state.animate {
		transition.ExitDuration = 100 * time.Millisecond
		transition.ExitEase = sidebarRowsEase
		transition.Exit = &ui.Motion{}
	}
	item, known := state.items[key]
	if !known || item.frame+1 < state.frame {
		item = sidebarItemMotion{born: c.Now(), entering: state.animate}
		// A returning key may still own an exit ghost. Settle that pose;
		// opacity below owns the complete 100ms entry, including reversals.
		transition.Duration = -1
	}
	row.Transition(transition)
	if !state.animate {
		item.entering = false
	}
	if item.entering {
		progress := float32(c.Now().Sub(item.born)) / float32(100*time.Millisecond)
		if progress < 1 {
			row.Opacity(sidebarRowsEase(max(float32(0), progress)))
			c.AnimationFrame()
		} else {
			item.entering = false
		}
	}
	item.frame = state.frame
	state.items[key] = item
	return row
}
