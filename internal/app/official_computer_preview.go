package app

import (
	"strconv"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// A single compositor surface follows the last validated CUA window in the
// visible conversation. DWM owns the pixels; Go retains no screenshot/history.
type computerPreview struct {
	session          string
	generation       uint64
	source           uint32
	name             string
	deadline         time.Time
	collapsed, large bool
	surface          computerThumbnail
}

type computerThumbnail interface {
	present(dest uintptr, slot ui.Rect, width, height float32) bool
	alive() bool
	release()
}

func (a *desktop) closeComputerPreview() {
	if p := a.computerPreview; p != nil {
		p.surface.release()
		a.computerPreview = nil
	}
}

func (p *computerPreview) finish(now time.Time) {
	if end := now.Add(10 * time.Second); end.Before(p.deadline) {
		p.deadline = end
	}
}

// Dismissal applies to this window across turns until the agent is disposed
// or previews are disabled. Retain only IDs, never the DWM registration.
func (a *desktop) dismissComputerPreview(p *computerPreview) {
	if a.dismissedPreviews == nil {
		a.dismissedPreviews = make(map[string]map[uint32]struct{})
	}
	if a.dismissedPreviews[p.session] == nil {
		a.dismissedPreviews[p.session] = make(map[uint32]struct{})
	}
	a.dismissedPreviews[p.session][p.source] = struct{}{}
	a.closeComputerPreview()
}

func (a *desktop) clearComputerPreviews(session string) {
	if session == "" {
		a.dismissedPreviews = nil
	} else {
		delete(a.dismissedPreviews, session)
	}
	if p := a.computerPreview; p != nil && (session == "" || session == p.session) {
		a.closeComputerPreview()
	}
}

func (a *desktop) handleComputerPreview(e dsh.Event) {
	if e.Status == "clear" {
		a.clearComputerPreviews(e.SessionID)
		return
	}
	if e.Status != "show" || e.SessionID == "" || e.SessionID != a.sessionID || a.readOnlySession || a.opening {
		return
	}
	id, err := strconv.ParseUint(e.WindowID, 10, 32)
	if err != nil || id == 0 {
		return
	}
	if _, dismissed := a.dismissedPreviews[e.SessionID][uint32(id)]; dismissed {
		return
	}
	name := strings.TrimSpace(e.Text)
	if name == "" {
		return
	}
	p := a.computerPreview
	if p != nil && p.session == e.SessionID && p.generation == a.workspaceGeneration && p.source == uint32(id) && p.surface.alive() {
		p.deadline = time.Now().Add(time.Minute)
		return
	}
	a.closeComputerPreview()
	surface := newComputerThumbnail(uint32(id))
	if surface == nil {
		return
	}
	a.computerPreview = &computerPreview{session: e.SessionID, generation: a.workspaceGeneration, source: uint32(id), name: name, deadline: time.Now().Add(time.Minute), surface: surface}
}

func (a *desktop) computerPreviewView(c *ui.Context) {
	p := a.computerPreview
	if p == nil {
		return
	}
	if p.session != a.sessionID || p.generation != a.workspaceGeneration || a.readOnlySession || !p.deadline.After(c.Now()) || !p.surface.alive() {
		a.closeComputerPreview()
		return
	}
	if a.opening || a.panel != "" || a.activeTab != "" || a.nativeMainPanelKey != "" || a.paletteOpen || a.previewOpen || c.HasOpenDialog() || c.HasOpenPopover() {
		p.surface.release()
		return
	}
	// The clock checks only source lifetime and size. The compositor refreshes
	// continuously between these checks, including when the chat is idle.
	c.After(400 * time.Millisecond)
	w, h := c.Size()
	right := float32(12)
	available := w - a.sidebarWidth(c) - a.rightbarColumnWidth(c) - 24
	if panel := a.sessionPanelPresentation(c); panel.shown {
		right += panel.width + sessionPanelEdge
		available -= panel.width + sessionPanelEdge
	}
	top := a.sessionPanelContentTop() + 12
	width := min(float32(336), available)
	height := min(width*.59, h*.32)
	if p.large {
		width = min(float32(648), available)
		height = min(width*.62, h*.5)
	}
	if width < 208 || height < 80 {
		p.surface.release()
		return
	}
	card := ui.Column(c.Key(p)).Absolute().Right(right).Top(top).Width(width).
		Radius(14).Padding(6).Gap(4).Background(composerInputSurface(c.Theme().Dark)).
		Border(.5, officialBorderL2(c.Theme().Dark)).Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .16)).
		Label(localizedText(c, "实时窗口预览", "Live window preview"))
	card.OnUnmount(p.surface.release)
	card.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(0, 0, 0, 6).Gap(4).Children(func() {
			ui.Box(c).Size(7, 7).Radius(4).Background(c.Theme().Accent).Shrink(0)
			appText(c, p.name).FontSize(13).FontWeight(500).SingleLine().Grow(1).MinWidth(0).Tooltip(p.name)
			if !p.collapsed {
				label := localizedText(c, "放大预览", "Enlarge preview")
				if p.large {
					label = localizedText(c, "还原预览", "Restore preview")
				}
				if iconButton(c, "fullscreen-outline-regular", label).Clicked() {
					p.large = !p.large
					c.Invalidate()
				}
			}
			icon, label := "chevron-up-outline-regular", localizedText(c, "收起预览", "Collapse preview")
			if p.collapsed {
				icon, label = "chevron-down-outline-regular", localizedText(c, "展开预览", "Expand preview")
			}
			if iconButton(c, icon, label).Clicked() {
				p.collapsed = !p.collapsed
				c.Invalidate()
			}
			if iconButton(c, "close-outline-regular", localizedText(c, "关闭预览", "Close preview")).Clicked() {
				a.dismissComputerPreview(p)
				c.Invalidate()
			}
		})
		if p.collapsed || a.computerPreview != p {
			p.surface.release()
			return
		}
		slot := ui.Box(c.Key("live-window")).FillWidth().Height(height).Radius(8).Background(ui.Hex("#141416")).Center()
		bounds := slot.Bounds()
		if bounds.W <= 0 || bounds.H <= 0 {
			c.Invalidate()
			return
		}
		if a.window == nil || a.window.IsDestroyed() || !a.window.IsVisible() || a.window.IsMinimized() {
			p.surface.release()
			return
		}
		if !p.surface.present(a.window.NativeHandle(), bounds, w, h) {
			slot.Children(func() {
				appText(c, localizedText(c, "窗口预览暂不可用", "Window preview unavailable")).FontSize(13).TextColor(ui.Hex("#dddde0"))
			})
		}
	})
}
