package app

import (
	"strings"

	"dsh-mygo/internal/features/conversation/secretmask"
	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func (a *desktop) shelfMessageOrigin(message transcriptMessage) shelf.Origin {
	origin := a.shelfOrigin()
	origin.Message, origin.Role = message.ID, message.Role
	if turn, ok := a.sessionMeta.turnOfMessage(message); ok {
		origin.Turn = turn
	}
	return origin
}

func (a *desktop) shelfMessageItem(message transcriptMessage, kind shelf.Kind, text, language string) shelf.Item {
	if message.Role == "user" || message.Role == "tool" {
		text = secretmask.Mask(text)
	}
	return shelf.Item{Kind: kind, Text: text, Language: language, Origin: a.shelfMessageOrigin(message)}
}

func (a *desktop) shelfDraftMenu(c *ui.Context, doc *richtext.Document) func(*ui.Menu) {
	if !a.shelfEnabled() {
		return nil
	}
	return func(m *ui.Menu) {
		m.EditItems()
		anchor, caret := doc.Selection()
		if anchor == caret || a.composerComposing {
			return
		}
		if items, hasRefs := a.shelfRichSelection(doc.Text(), min(anchor, caret), max(anchor, caret)); hasRefs {
			m.Separator()
			if m.Item(localizedText(c, "暂存选区和引用", "Collect selection with references")).ID("shelf-references").Disabled(len(items) == 0).Chosen() && len(items) > 0 {
				a.localShelf().gather(shelfDrag{items: items})
			}
			return
		}
		content := shelfSelectionText([]ui.SelectedText{{Text: secretmask.Mask(doc.Text().String()), Start: min(anchor, caret), End: max(anchor, caret)}})
		if strings.TrimSpace(content) == "" {
			return
		}
		item := a.shelfMessageItem(transcriptMessage{Role: "user"}, shelf.Text, content, "")
		m.Separator()
		if m.Item(localizedText(c, "暂存选中文字", "Collect selected text")).ID("shelf-selection").Chosen() {
			a.localShelf().gather(shelfDrag{items: shelf.Collection{item}})
		}
		if m.Item(localizedText(c, "选区存为提示词", "Save selection as prompt")).ID("shelf-prompt").Chosen() {
			a.localShelf().take(shelfDrag{items: shelf.Collection{item}}, shelfIntent{makePrompt: true})
		}
	}
}

func (a *desktop) shelfBrowserLink(c *ui.Context, button ui.Element, raw string) {
	if a == nil || !a.shelfEnabled() || raw == "" {
		return
	}
	link, _ := browserPanelAddress(raw)
	if link == "" {
		return
	}
	items := shelf.Collection{{Kind: shelf.Link, Text: link, Origin: a.shelfOrigin()}}
	a.shelfSource(button, items)
	button.Tooltip(localizedText(c, "在系统浏览器中打开，或拖出链接", "Open in system browser or drag link"))
	button.ContextMenu(func(m *ui.Menu) {
		if m.Item(localizedText(c, "暂存网页链接", "Collect page link")).Chosen() {
			a.localShelf().gather(shelfDrag{items: items})
		}
	})
}

func (a *desktop) shelfChangedFile(c *ui.Context, control ui.Element, file changedFile) {
	if a.shelfEnabled() && file.path != "" && file.state != "deleted" {
		a.mountFileActionMenu(c, control, fileActionSource{Path: file.path})
	}
}

// Keep payloads hidden by the DSH action-card renderer out of collected
// text, including incomplete streaming cards. An example nested inside an
// ordinary code fence is still visible prose.
func shelfVisibleReply(text string) string {
	if !(strings.Contains(text, "```") || strings.Contains(text, "~~~")) || !strings.Contains(text, "-") {
		return text
	}
	var fence *actionCardFenceState
	var out strings.Builder
	for line := range strings.SplitAfterSeq(text, "\n") {
		body := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if fence == nil {
			fence = actionCardOpened(body)
			if fence != nil && fence.content != nil {
				continue
			}
		} else {
			hidden := fence.content != nil
			if fence.closing.MatchString(body) {
				fence = nil
			}
			if hidden {
				continue
			}
		}
		out.WriteString(line)
	}
	return out.String()
}

// Reuse only the visible text while this row is mounted. Streaming updates
// and recycled rows invalidate it. Origin and turn are always sampled anew.
type shelfMessageText struct {
	role, raw, visible string
}

func shelfVisibleMessage(owner ui.Element, role, text string) string {
	cache := ui.Local(owner, "shelf-visible", func() shelfMessageText { return shelfMessageText{} })
	if cache.role != role || cache.raw != text {
		*cache = shelfMessageText{role: role, raw: text}
		if role == "assistant" {
			cache.visible = shelfVisibleReply(text)
		} else {
			cache.visible = secretmask.Mask(text)
		}
		if strings.TrimSpace(cache.visible) == "" {
			cache.visible = ""
		}
	}
	return cache.visible
}

func (a *desktop) shelfMessageAction(c *ui.Context, owner ui.Element, m transcriptMessage, raw string, idle bool) {
	if !a.shelfEnabled() || m.Role != "assistant" && m.Role != "user" {
		return
	}
	if text := shelfVisibleMessage(owner, m.Role, raw); text != "" {
		item := shelf.Item{Kind: shelf.Message, Text: text, Origin: a.shelfMessageOrigin(m)}
		// Both adjacent actions are safe drag origins. A tap still copies
		// the original, but a drag carries only the same visible text as Pocket.
		items := shelf.Collection{item}
		owner.Drag(shelfDrag{items: items})
		a.shelfNativeDragPreview(owner, items, messageDragPreview())
		if idle {
			owner.Tooltip(localizedText(c, "点击复制，或拖入草稿", "Click to copy or drag into a draft"))
		}
		a.shelfTextAction(c, item)
	}
}

func (a *desktop) shelfCodeAction(c *ui.Context, m transcriptMessage, language, code string) {
	if a.shelfEnabled() && code != "" {
		a.shelfTextAction(c, a.shelfMessageItem(m, shelf.Code, code, language))
	}
}

func (a *desktop) shelfTextAction(c *ui.Context, item shelf.Item) {
	title := localizedText(c, "暂存消息", "Collect message")
	size, glyphSize := float32(28), float32(16)
	if item.Kind == shelf.Code {
		title = localizedText(c, "暂存代码", "Collect code")
	} else if item.Kind == shelf.Message {
		metrics := a.messageMetrics()
		size, glyphSize = metrics.button, metrics.glyph
	}
	b := iconButtonWithSize(c, "layers-outline-regular", title, glyphSize, false).Size(size, size).
		TabStop(false).KeepFocus().Tooltip(localizedText(c, "点击暂存，或拖入提示词、材料一起用", "Click to collect, or drop a prompt or material here"))
	if b.Pressed() {
		b.Background(c.Theme().SurfacePressed)
	}
	a.shelfContentButton(c, b, item)
}

func (a *desktop) shelfContentButton(c *ui.Context, b ui.Element, item shelf.Item) {
	batch := shelf.Collection{item}
	a.shelfSource(b, batch)
	d, over, drop := shelfDrop(b, false)
	if over {
		shelfCombinationHint(c, b, d)
	}
	b.ContextMenu(func(m *ui.Menu) {
		if m.Item(localizedText(c, "加入暂存板", "Add to Shelf")).Chosen() {
			a.localShelf().gather(shelfDrag{items: batch})
		}
		if m.Item(localizedText(c, "存为提示词", "Save as prompt")).Chosen() {
			a.localShelf().take(shelfDrag{items: batch}, shelfIntent{makePrompt: true})
		}
		if m.Item(localizedText(c, "带来源引用", "Quote with source")).Chosen() {
			a.localShelf().take(shelfDrag{items: batch}, shelfIntent{insert: true, quote: true})
		}
		if s := a.rightbarWindowRoot().shelf; s != nil && len(s.selection) > 0 {
			if m.Item(localizedText(c, "与已选材料一起引用", "Quote with selected items")).Chosen() {
				s.combineHere(item, shelfDrag{items: s.selected()})
			}
		}
	})
	if drop {
		a.localShelf().combineHere(item, d)
	} else if b.Clicked() {
		a.localShelf().gather(shelfDrag{items: batch})
	}
}

// Keep the existing Markdown context menu, including Copy as Markdown. The
// floating action is a separate handle, so selecting a new range never
// starts a drag. Its position sticks while the pointer moves to the handle.
type shelfSelectionAnchor struct {
	first, last uint64
	from, to    int
	x, y        float32
}

func shelfSelectionText(parts []ui.SelectedText) string {
	var out strings.Builder
	for _, p := range parts {
		if p.Start < 0 || p.End <= p.Start {
			continue
		}
		runes := []rune(p.Text)
		if p.End > len(runes) {
			continue
		}
		if out.Len() > 0 {
			out.WriteString("\n\n")
		}
		out.WriteString(string(runes[p.Start:p.End]))
	}
	// Markdown attaches the joiner after a link icon. Other inline
	// objects may have one before it. Neither belongs to the selection.
	text := strings.ReplaceAll(out.String(), "\uFFFC\u2060", "")
	return strings.ReplaceAll(strings.ReplaceAll(text, "\u2060\uFFFC", ""), "\uFFFC", "")
}

// Standalone text uses the editor's rune offsets. Only a Selectable
// container (such as Markdown) has a multi-paragraph SelectedTexts scope.
func (a *desktop) shelfParagraph(c *ui.Context, root ui.Element, m transcriptMessage, visible func() string) {
	if !a.shelfEnabled() {
		return
	}
	first, last := root.TextSelection()
	if first == last {
		return
	}
	a.shelfSelectionHandle(c, root, m, []ui.SelectedText{{ID: root.ID(), Text: visible(), Start: first, End: last}})
}

func (a *desktop) shelfToolParagraph(c *ui.Context, root ui.Element, tool *toolRecord, text string) {
	a.shelfParagraph(c, root, transcriptMessage{Role: "tool", Tool: tool}, func() string { return secretmask.Mask(text) })
}

func (a *desktop) shelfSelection(c *ui.Context, root ui.Element, m transcriptMessage) {
	if !a.shelfEnabled() {
		return
	}
	a.shelfSelectionHandle(c, root, m, root.SelectedTexts())
}

func (a *desktop) shelfSelectionHandle(c *ui.Context, root ui.Element, m transcriptMessage, parts []ui.SelectedText) {
	if len(parts) == 0 {
		return
	}
	first, last := parts[0], parts[len(parts)-1]
	pos := ui.Local(root, "shelf-anchor", func() shelfSelectionAnchor { return shelfSelectionAnchor{} })
	bounds := root.Bounds()
	if pos.first != first.ID || pos.from != first.Start || pos.last != last.ID || pos.to != last.End {
		x, y, ok := root.PointerPosition()
		if !ok {
			x, y = bounds.W/2, 0
		}
		*pos = shelfSelectionAnchor{first.ID, last.ID, first.Start, last.End, x, y}
	}
	w, h := c.Size()
	x, y := pos.x+bounds.X, pos.y+bounds.Y
	if y < 40 || y > h || x < 0 || x > w {
		return
	}
	text := shelfSelectionText(parts)
	if strings.TrimSpace(text) == "" {
		return
	}
	item := a.shelfMessageItem(m, shelf.Text, text, "")
	if y > h-66 {
		y -= 54
	} else {
		y += 16
	}
	ui.Overlay(c, func() {
		ui.Row(c).Absolute().Left(max(8, min(w-194, x-16))).Top(y).Padding(3, 5).Gap(2).
			Background(c.Theme().Surface).Border(1, c.Theme().Border).Radius(10).
			Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, .2)).Children(func() {
			b := shelfButton(c, localizedText(c, "暂存", "Collect"), false).KeepFocus().Tooltip(localizedText(c, "点击暂存，或拖走选中文字", "Click to collect or drag the selection"))
			a.shelfContentButton(c, b, item)
			if shelfButton(c, localizedText(c, "引用", "Quote"), false).KeepFocus().Clicked() {
				a.localShelf().take(shelfDrag{items: shelf.Collection{item}}, shelfIntent{insert: true, quote: true})
			}
			if shelfIcon(c, "sparkle-regular", localizedText(c, "存为提示词", "Save as prompt"), false).KeepFocus().Clicked() {
				a.localShelf().take(shelfDrag{items: shelf.Collection{item}}, shelfIntent{makePrompt: true})
			}
		})
	})
}

func (a *desktop) shelfFileMenu(c *ui.Context, m *ui.Menu, source fileActionSource, available bool) {
	if !a.shelfEnabled() {
		return
	}
	d := a.shelfFilePayload(source)
	if d.original == nil && len(d.items) == 0 {
		return
	}
	m.Separator()
	if m.Item(localizedText(c, "加入暂存板", "Add to Shelf")).ID("mygo:shelf").Disabled(!available).Chosen() && available {
		a.localShelf().gather(d)
	}
}

// A private marker is enough for the native drag loop to carry the typed
// value while a remote original is still being prepared. It has no private
// content and isn't a file name, link or text paste.
func shelfMarker() transfer.Data {
	return transfer.New(transfer.NewItem(transfer.Bytes("application/x-mygo-shelf", []byte{1})))
}

func (a *desktop) shelfComposerTarget(c *ui.Context, card ui.Element) (shelfDrag, bool) {
	if !mygoExtras {
		return shelfDrag{}, false
	}
	// Protect the whole composer including its placeholder when no other
	// editor has focus. Other panels use the focused editor's own bounds.
	if a.pocketInput.Width == 0 || card.FocusWithin() {
		a.pocketInput = pocketInputRect(card.Bounds(), c.Zoom())
		if a.pocketInput.Width == 0 && a.window != nil {
			// Bounds arrive one frame after mounting. A hidden composer
			// must never leave the main window in a repaint loop.
			requested := ui.Local(card, "composer bounds requested", func() bool { return false })
			if !*requested {
				*requested = true
				c.Invalidate()
			}
		}
	}
	d, over, dropped := shelfDirectDrop(card, false)
	if over || dropped {
		dismissShelfCaption(c)
	}
	if dropped {
		a.dropIntoComposer(c, d)
	}
	return d, over
}

func (a *desktop) dropIntoComposer(c *ui.Context, d shelfDrag) {
	if reason := a.chatDropBlocked(c, d, a.project.Path, a.sessionID); reason != "" {
		a.notice = reason
		return
	}
	a.localShelf().take(d, shelfIntent{insert: true})
}

func (a *desktop) shelfConversationTarget(c *ui.Context, d shelfDrag, dropped bool, row ui.Element, path, id string) sidebarQuoteCue {
	dismissShelfCaption(c)
	reason := a.chatDropBlocked(c, d, path, id)
	if id == "" || a.archivedSessions[id] {
		reason = localizedText(c, "此会话不可编辑", "This conversation is read-only")
	}
	if dropped {
		if reason != "" {
			a.notice = reason
		} else {
			a.localShelf().take(d, shelfIntent{insert: true, quote: true, path: path, session: id})
		}
		return sidebarQuoteCue{}
	}
	if reason != "" {
		row.Background(c.Theme().SurfaceHover)
		return sidebarQuoteCue{label: reason, blocked: true}
	}
	row.Background(c.Theme().SurfacePressed)
	return sidebarQuoteCue{label: localizedText(c, "松开后引用到草稿", "Drop to quote in draft")}
}
