package app

import (
	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

// Validate twice: the destination or editor can change while dragging.
// Never open Pocket just to report that the current draft is locked.
func (a *desktop) chatDropBlocked(c *ui.Context, drag shelfDrag, path, id string) string {
	switch {
	case a.opening || a.connecting:
		return localizedText(c, "会话打开后再拖入", "Wait for the conversation to open")
	case a.sending[a.sessionID] || a.sending[id] || a.composerLocked():
		return localizedText(c, "发送完成后再拖入", "Wait until sending finishes")
	case a.composerComposing:
		return localizedText(c, "请先完成输入法选字", "Finish composing text first")
	case !a.shelfCanInsert():
		return localizedText(c, "请先切到可编辑的对话", "Choose an editable conversation")
	}
	for _, item := range drag.items {
		if item.Kind != shelf.Session {
			continue
		}
		if item.Origin.Session == id {
			return localizedText(c, "请选择其他会话，不能引用自身", "Choose a different conversation")
		}
		if a.isolateWorkspaces && item.Origin.Project != path {
			return localizedText(c, "无法跨工作区引用会话", "Cannot reference another workspace")
		}
	}
	return ""
}

func (a *desktop) composerDropHint(c *ui.Context, card ui.Element, drag shelfDrag) {
	label := localizedText(c, "松开放入草稿", "Drop into draft")
	icon := "layers-outline-regular"
	accent := hoverCardLabelSecondary
	if reason := a.chatDropBlocked(c, drag, a.project.Path, a.sessionID); reason != "" {
		icon, label, accent = "warning-outline-regular", reason, c.Theme().Warning
	} else if len(drag.items) == 1 && drag.items[0].Kind == shelf.Session {
		label = localizedText(c, "松开引用会话", "Drop to reference conversation")
	}
	composerDropCue(c, card, icon, label, "", accent)
}

// Use the same transient surface for the drag destination and the sidebar
// hint. Neither should look like another selected control or a focus ring.
func chatDropTip(tip ui.Element) ui.Element {
	return tip.IgnoreInput(true).Radius(8).Padding(6, 10).Background(hoverCardSurface).
		Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, .14))
}

func composerDropCue(c *ui.Context, card ui.Element, icon, label, detail string, accent ui.Color) {
	card.Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .09))
	width, _ := c.Size()
	available := width - 24
	if w := card.Bounds().W; w > 0 {
		available = min(w, available)
	}
	ui.Overlay(c, func() {
		chatDropTip(ui.Row(c)).AttachTo(card, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 9, 0).
			MaxWidth(max(120, available)).AlignItems(ui.Center).Gap(6).Children(func() {
			glyph(c, icon, 14).Shrink(0).TextColor(accent)
			ui.Column(c).MinWidth(0).MaxWidth(max(72, available-40)).Children(func() {
				appText(c, label).FontSize(13).FixedLineHeight(18).TextColor(hoverCardLabelPrimary).MinWidth(0)
				if detail != "" {
					appText(c, detail).FontSize(12).FixedLineHeight(18).TextColor(hoverCardLabelSecondary).MinWidth(0)
				}
			})
		})
	})
}
