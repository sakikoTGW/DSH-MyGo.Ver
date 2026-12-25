package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *desktop) shelfEnabled() bool {
	return mygoExtras && a != nil && a.stateDir != ""
}

// shelfController belongs to the desktop, not a workspace, a plugin, or one
// of the transient UI windows. Only the app's UI thread mutates the book.
type shelfController struct {
	app         *desktop
	book        shelf.Book
	files       shelfFiles
	ctx         context.Context
	cancel      context.CancelFunc
	loadErr     error
	window      *mygo.Window
	opening     bool
	closed      bool
	bounds      mygo.Rectangle
	pocketInput mygo.Rectangle
	hotkey      bool
	busy        bool
	selection   []string
	status      string
	problem     bool
	undoNotice  bool
	statusUntil time.Time
	shelfSurface
	pocket pocketState
	jump   *shelfJump
}

func (a *desktop) localShelf() *shelfController {
	a = a.rightbarWindowRoot()
	if a.shelf == nil {
		s := &shelfController{app: a}
		s.ctx, s.cancel = context.WithCancel(a.appContext())
		s.book, s.loadErr = s.files.load(a.stateDir)
		a.shelf = s
	}
	return a.shelf
}

func (s *shelfController) dispose() {
	if s.closed {
		return
	}
	s.closed = true
	s.flushPocketPosition()
	s.cancel()
	s.pocket.closeMusic()
	s.collectShelfAssets(true)
}

func (s *shelfController) english() bool {
	id := officialLanguageID(s.app.settings.locale)
	return id != "" && id != "zh"
}

func (s *shelfController) tr(zh, en string) string {
	return localizedTextForLanguage(s.app.settings.locale, zh, en)
}

func (s *shelfController) refresh() {
	if s.closed {
		return
	}
	if s.window != nil {
		s.window.Invalidate()
	}
	if s.app.window != nil {
		s.app.window.Invalidate()
	}
}

func (s *shelfController) report(message string, problem bool) {
	s.status, s.problem = message, problem
	s.undoNotice = false
	s.statusUntil = time.Now().Add(4 * time.Second)
	s.refresh()
}

func (s *shelfController) fail(err error) {
	if err == nil || s.closed {
		return
	}
	s.report(s.errorText(err), true)
	// A failed drop on the main window must not disappear behind a
	// minimized shelf. This never clears or submits a conversation draft.
	if s.window == nil || s.window.IsMinimized() {
		s.show(false)
	}
}

func (s *shelfController) changed() {
	s.selection = slices.DeleteFunc(s.selection, func(id string) bool {
		v, ok := s.book.Items.Get(id)
		return !ok || v.Kind == shelf.Prompt
	})
	s.collectShelfAssets(false)
	s.refresh()
}

func (s *shelfController) change(next shelf.Collection) bool {
	if err := s.book.Change(next); err != nil {
		s.fail(err)
		return false
	}
	s.changed()
	return true
}

func (s *shelfController) collect(items shelf.Collection, show bool) bool {
	return s.collectInto(items, show, false)
}

func (s *shelfController) collectInto(items shelf.Collection, show, extend bool) bool {
	return s.addToBook(items, shelfIntent{show: show, extend: extend})
}

// Collecting from the main window builds one ordered selection without
// moving focus, changing a filter or closing a prompt currently being edited.
func (s *shelfController) gather(d shelfDrag) {
	s.take(d, shelfIntent{gather: true})
}

func (s *shelfController) clearSelection() {
	s.selection = nil
	s.status = ""
	s.review = false
	s.refresh()
}

func (s *shelfController) addToBook(items shelf.Collection, intent shelfIntent) bool {
	show, extend := intent.show, intent.extend
	// A template is already saved. Dropping it back on a collection
	// surface must never replace the material selection or duplicate it.
	if len(items) == 1 && items[0].Kind == shelf.Prompt && !extend {
		s.tab, s.search = shelfPrompts, ""
		s.scroll = ui.ListState{}
		s.review = false
		s.report(s.tr("已在提示词列表中", "Already in Prompts"), false)
		if show {
			s.show(false)
		}
		return true
	}
	next, ids, err := s.book.Items.Add(items)
	if err != nil {
		s.fail(err)
		return false
	}
	count := len(ids)
	if intent.dock {
		layout := s.pocketLayoutVisible()
		if s.pocket.layoutErr != nil {
			s.fail(s.pocket.layoutErr)
			return false
		}
		for _, id := range ids {
			var ok bool
			if layout, ok = layout.moveDock("item:"+id, ""); !ok {
				s.report(s.tr("常用栏空间不足，右键可移出", "Not enough room. Right-click to remove an item."), true)
				return false
			}
		}
		for i := range next {
			if slices.Contains(ids, next[i].ID) {
				next[i].Pinned = true
			}
		}
		if !s.change(next) {
			return false
		}
		s.setPocketLayout(layout)
		return true
	}
	if intent.favorite {
		for i := range next {
			if slices.Contains(ids, next[i].ID) {
				next[i].Pinned = true
			}
		}
		if !s.change(next) {
			return false
		}
		s.report(s.tr("已收藏", "Added to Favorites"), false)
		return true
	}
	recollected := ids
	if extend || intent.gather {
		order := slices.Clone(s.selection)
		for _, id := range ids {
			if item, _ := next.Get(id); item.Kind == shelf.Prompt {
				s.fail(errors.New(s.tr("请拖入素材，提示词可以在下方套用", "Drop source material. Apply prompts below.")))
				return false
			}
			if !slices.Contains(order, id) {
				order = append(order, id)
			}
		}
		if len(order) > shelf.MaxBatch {
			s.fail(shelf.ErrBatch)
			return false
		}
		ids = order
	}
	if !s.change(next) {
		return false
	}
	s.pictures.forget(recollected)
	s.selection = ids
	if intent.gather {
		if s.review {
			s.reviewScroll.ScrollToEnd()
		}
		s.report(fmt.Sprintf(s.tr("已选 %d 项", "%d selected"), len(ids)), false)
		return true
	}
	s.search = ""
	s.tab = shelfAll
	s.review = extend
	s.scroll = ui.ListState{}
	if extend {
		s.reviewScroll.ScrollToEnd()
		s.report(fmt.Sprintf(s.tr("已选 %d 项，可拖动排序", "%d selected. Drag to reorder."), len(ids)), false)
	} else {
		s.report(fmt.Sprintf(s.tr("已暂存 %d 项", "Collected %d"), count), false)
	}
	if show {
		s.show(false)
	}
	return true
}

func (s *shelfController) toggle(id string) {
	if i := slices.Index(s.selection, id); i >= 0 {
		s.selection = slices.Delete(s.selection, i, i+1)
	} else if len(s.selection) < shelf.MaxBatch {
		s.selection = append(s.selection, id)
	} else {
		s.fail(shelf.ErrBatch)
		return
	}
	s.status = ""
	s.refresh()
}

func (s *shelfController) pin(v shelf.Item) {
	if v.Kind == shelf.Prompt && !v.Pinned && len(s.favorites()) >= shelfFavoriteLimit {
		s.fail(errors.New(s.tr("最多固定 3 条快捷提示词", "Pin up to three quick prompts")))
		return
	}
	v.Pinned = !v.Pinned
	next, err := s.book.Items.Replace(v)
	if err != nil {
		s.fail(err)
		return
	}
	if !s.change(next) {
		return
	}
	if v.Kind == shelf.Prompt && v.Pinned {
		s.report(s.tr("已固定到「全部」下方，可直接拖入", "Pinned below All. Drop materials onto it."), false)
	} else if v.Pinned {
		s.report(s.tr("已固定到本机", "Pinned on this device"), false)
	} else {
		s.report(s.tr("已取消固定", "Unpinned"), false)
	}
}

func (s *shelfController) remove(ids []string) {
	if len(ids) == 0 {
		return
	}
	if s.change(s.book.Items.Remove(ids)) {
		s.report(s.tr("已移除，可撤销", "Removed. Undo available."), false)
		s.undoNotice = true
	}
}

func (s *shelfController) history(redo bool) {
	if redo && !s.book.CanRedo() || !redo && !s.book.CanUndo() {
		return
	}
	before := s.book.Items
	var err error
	if redo {
		err = s.book.Redo()
	} else {
		err = s.book.Undo()
	}
	if err != nil {
		s.fail(err)
		return
	}
	s.changed()
	s.search = ""
	s.scroll = ui.ListState{}
	s.status = ""
	s.undoNotice = false
	// Keep the restored item in sight, even if a prompt was removed
	// while another tab was selected.
	for _, item := range s.book.Items {
		if previous, ok := before.Get(item.ID); ok && previous == item {
			continue
		}
		if item.Kind == shelf.Prompt {
			s.tab = shelfPrompts
		} else if s.tab != shelfPinned || !item.Pinned {
			s.tab = shelfAll
		}
		break
	}
}

func (s *shelfController) saveEntry(v shelf.Item) bool {
	v.Name = strings.TrimSpace(v.Name)
	var next shelf.Collection
	var err error
	if v.ID == "" {
		next, _, err = s.book.Items.Add(shelf.Collection{v})
	} else {
		next, err = s.book.Items.Replace(v)
	}
	if err != nil {
		s.fail(err)
		return false
	}
	if !s.change(next) {
		return false
	}
	s.search = ""
	s.tab = shelfAll
	s.scroll = ui.ListState{}
	s.review = false
	if v.Kind == shelf.Prompt {
		s.tab = shelfPrompts
		s.report(s.tr("提示词已保存到本机", "Prompt saved on this device"), false)
	} else {
		s.report(s.tr("已更新暂存板", "Shelf updated"), false)
	}
	return true
}

func (s *shelfController) selected() shelf.Collection {
	out, _ := s.book.Items.Pick(s.selection)
	return out
}

func (a *desktop) shelfOrigin() shelf.Origin {
	title := a.sessionTitle
	if title == "" && a.sessionID != "" {
		title = a.knownSessionTitle(a.sessionID)
	}
	if a.shelfTitle.raw != title {
		a.shelfTitle.raw, a.shelfTitle.safe = title, shelf.SourceTitle(title)
	}
	return shelf.Origin{Project: a.project.Path, Session: a.sessionID, Conversation: a.shelfTitle.safe}
}

func (s *shelfController) openOrigin(item shelf.Item) {
	o := item.Origin
	a := s.app
	if o.Project == "" || o.Session == "" || a.client == nil || a.archivedSessions[o.Session] || a.opening {
		s.fail(errors.New(s.tr("原会话暂时无法打开", "Source conversation unavailable")))
		return
	}
	a.showConversationPage()
	a.openSessionTargetWithPreset(o.Project, o.Session, "", func() {
		if a.sessionID == o.Session && a.project.Path == o.Project {
			if o.Job != "" {
				a.revealShelfJob(o.Job)
			} else {
				s.locate(o)
			}
			s.focusConversation()
		}
	}, func(msg string) { s.fail(errors.New(msg)) }, nil)
}

func (s *shelfController) focusConversation() {
	if s.app.window == nil || s.app.window.IsDestroyed() {
		return
	}
	go mygo.RunOnMain(func() {
		if !s.closed && s.app.window != nil && !s.app.window.IsDestroyed() {
			s.app.activate()
		}
	})
}
