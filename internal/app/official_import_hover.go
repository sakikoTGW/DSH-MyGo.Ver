package app

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/importer"
)

// The import picker's row card. A picker row has room for one fact, so the rest
// — the full title, the session id, the size, both times, the format version,
// the agent it was spawned from and where its log sits — is shown on a card
// that opens beside the row the pointer rests on.

// importHoverDelay is the pointer rest before a row's card appears. The picker is
// a scanning surface: a card that opened on entry would chase the pointer down
// every row.
const importHoverDelay = 400 * time.Millisecond

// importHoverLinger covers the gap between the row and the card, and a pointer
// that comes back to the row.
const importHoverLinger = 150 * time.Millisecond

// importHoverRest is the row whose card is waiting out importHoverDelay, and
// whether that card is open. One card is open at a time: the window is a
// singleton, as the sidebar's card already assumes.
type importHoverRestState struct {
	key   string
	since time.Time
	open  bool
}

var importHoverRest importHoverRestState

// resetImportHoverCardRest puts the picker's card back in its closed state, for
// tests that start from no pointer.
func resetImportHoverCardRest() { importHoverRest = importHoverRestState{} }

// importSessionHoverCard shows one session row's card beside it.
func (a *desktop) importSessionHoverCard(c *ui.Context, row ui.Element, workspaceKey string, session importSessionRow) {
	key := session.Session.Log
	if !row.Hovered() {
		if importHoverRest.key != key || !importHoverRest.open {
			if importHoverRest.key == key {
				importHoverRest = importHoverRestState{}
			}
			return
		}
	} else if importHoverRest.key != key {
		importHoverRest = importHoverRestState{key: key, since: c.Now()}
		c.After(importHoverDelay)
		return
	} else if !importHoverRest.open {
		if waited := c.Now().Sub(importHoverRest.since); waited < importHoverDelay {
			c.After(importHoverDelay - waited)
			return
		}
		importHoverRest.open = true
		c.Invalidate()
	}
	if !importHoverRest.open {
		return
	}
	log := session.Session
	version := session.Info.Header.Version
	open := true
	ui.PopoverBaseHover(c, row, &open, importHoverLinger, func(panel ui.Element) {
		// Above the row: a card hung below it would sit over the next rows and the
		// pointer would walk into it instead of down the list.
		panel.AttachTo(row, ui.AnchorTopStart, ui.AnchorBottomStart)
		panel.Column().Width(300).Padding(12, 14).Gap(5).Radius(14).Background(hoverCardSurface).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, .18)).Selectable().Children(func() {
			appText(c, importSessionLabel(log, session.Info, session.Known)).FontSize(13.5).FixedLineHeight(19).
				TextColor(hoverCardLabelPrimary)
			hoverCardLine := func(label, value string) {
				if value == "" {
					return
				}
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
					appText(c, officialText(c, label)).FontSize(11).FixedLineHeight(16).Width(40).Shrink(0).
						TextColor(hoverCardLabelTertiary)
					appText(c, value).FontSize(11).FixedLineHeight(16).Grow(1).MinWidth(0).
						TextColor(hoverCardLabelSecondary)
				})
			}
			created := log.Modified
			if session.Known && !session.Info.Header.CreatedAt.IsZero() {
				created = session.Info.Header.CreatedAt
			}
			hoverCardLine("会话", log.ID)
			hoverCardLine("大小", importSizeLabel(log.Bytes))
			hoverCardLine("创建", created.Format("2006-01-02 15:04"))
			hoverCardLine("交互", log.Modified.Format("2006-01-02 15:04"))
			if version > 0 {
				hoverCardLine("格式", fmt.Sprintf("v%d", version))
			}
			hoverCardLine("上级", session.Info.Header.Parent)
			hoverCardLine("目录", session.Info.Header.CWD)
			hoverCardLine("位置", filepath.Dir(log.Log))
		})
	})
	importHoverRest.open = open
	if !open {
		importHoverRest = importHoverRestState{}
	}
}

// importWorkspaceHoverCard shows one workspace row's card: where it lives, what
// it holds, and the same summary the source home reported.
func (a *desktop) importWorkspaceHoverCard(c *ui.Context, row ui.Element, home importer.Home, workspace importer.Workspace) {
	key := importWorkspaceKey(home.Path, workspace.Key)
	if !row.Hovered() {
		if importHoverRest.key != key || !importHoverRest.open {
			if importHoverRest.key == key {
				importHoverRest = importHoverRestState{}
			}
			return
		}
	} else if importHoverRest.key != key {
		importHoverRest = importHoverRestState{key: key, since: c.Now()}
		c.After(importHoverDelay)
		return
	} else if !importHoverRest.open {
		if waited := c.Now().Sub(importHoverRest.since); waited < importHoverDelay {
			c.After(importHoverDelay - waited)
			return
		}
		importHoverRest.open = true
		c.Invalidate()
	}
	if !importHoverRest.open {
		return
	}
	var bytes int64
	subagents := 0
	for _, session := range workspace.Sessions {
		bytes += session.Bytes
		if info, ok := a.importInfos[key][session.Log]; ok && info.Header.IsSubagent() {
			subagents++
		}
	}
	open := true
	ui.PopoverBaseHover(c, row, &open, importHoverLinger, func(panel ui.Element) {
		panel.AttachTo(row, ui.AnchorTopStart, ui.AnchorBottomStart)
		panel.Column().Width(300).Padding(12, 14).Gap(5).Radius(14).Background(hoverCardSurface).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, .18)).Selectable().Children(func() {
			appText(c, workspace.Label).FontSize(13.5).FixedLineHeight(19).TextColor(hoverCardLabelPrimary)
			for _, line := range [][2]string{
				{"home", home.Path},
				{"目录", filepath.Join(home.Path, "sessions", workspace.Key)},
				{"会话", fmt.Sprintf(officialText(c, "%d 个会话 · 共 %s"), len(workspace.Sessions), importSizeLabel(bytes))},
			} {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
					appText(c, officialText(c, line[0])).FontSize(11).FixedLineHeight(16).Width(40).Shrink(0).
						TextColor(hoverCardLabelTertiary)
					appText(c, line[1]).FontSize(11).FixedLineHeight(16).Grow(1).MinWidth(0).
						TextColor(hoverCardLabelSecondary)
				})
			}
			if subagents > 0 {
				appText(c, fmt.Sprintf(officialText(c, "其中 %d 个是子智能体会话"), subagents)).FontSize(11).
					FixedLineHeight(16).TextColor(hoverCardLabelTertiary)
			}
		})
	})
	importHoverRest.open = open
	if !open {
		importHoverRest = importHoverRestState{}
	}
}
