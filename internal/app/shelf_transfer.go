package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// The native transfer token carries this Go value only within this process.
// Other applications get standard plain text or a file list, with no
// project, session, or selection metadata and no move permission.
type shelfDrag struct {
	items    shelf.Collection
	original *fileActionSource
	origin   shelf.Origin
	external transfer.Data
	paths    []string
}

var shelfDropOptions = transfer.DropOptions{
	Formats:        []transfer.Format{transfer.FileList, transfer.PNG, transfer.Text, transfer.URIList, transfer.Markdown, transfer.HTML},
	Operations:     transfer.Copy,
	FirstMatchOnly: true,
}

// Browsers may offer an image as an HTML fragment plus a plain text
// placeholder. Keep both representations in that case only. File and native
// PNG sources still have just one provider to materialize.
func shelfTransferFormats(offered []transfer.Format) []transfer.Format {
	f, ok := transfer.PreferredFormat(offered, shelfDropOptions.Formats...)
	if !ok {
		return nil
	}
	if f != transfer.FileList && f != transfer.PNG && f != transfer.HTML && slices.Contains(offered, transfer.HTML) {
		return []transfer.Format{f, transfer.HTML}
	}
	return []transfer.Format{f}
}

func (a *desktop) shelfSource(e ui.Element, items shelf.Collection) {
	if len(items) == 0 {
		return
	}
	e.Drag(shelfDrag{items: items})
	a.shelfNativeDrag(e, items)
}

func (a *desktop) shelfNativeDrag(e ui.Element, items shelf.Collection) {
	a.shelfNativeDragPreview(e, items, nil)
}

// A message dragged from Copy carries text. Use the grip instead of a
// snapshot of the button, which otherwise looks clickable at the destination.
const messageDragGrip = "drag-handle-outline-regular"

var messageDragPreview = sync.OnceValue(func() image.Image {
	return officialIcon(messageDragGrip).Image(20, 20, color.Gray{Y: 143})
})

func (a *desktop) shelfNativeDragPreview(e ui.Element, items shelf.Collection, preview image.Image) {
	// Without a native window there is no OLE loop to complete a data
	// transfer. Keep the local value drag in that case.
	if a.window == nil {
		return
	}
	e.DragDataFrom(func() transfer.Data {
		data, err := a.shelfData(items)
		if err != nil {
			a.localShelf().fail(err)
			return transfer.Data{}
		}
		return data
	}, transfer.DragOptions{Operations: transfer.Copy, Preview: preview})
}

func (a *desktop) shelfData(items shelf.Collection) (transfer.Data, error) {
	var paths, texts []string
	for _, v := range items {
		if v.IsFile() {
			path := v.Path
			if v.Asset != "" {
				path = a.localShelf().files.path(v)
			}
			if path == "" {
				return transfer.Data{}, shelf.ErrPath
			}
			paths = append(paths, path)
			// A mixed text paste must not expose private object locations.
			if v.Asset != "" {
				texts = append(texts, v.Title())
			} else {
				texts = append(texts, path)
			}
		} else {
			texts = append(texts, v.Text)
		}
	}
	if len(paths) == len(items) {
		return transfer.FileData(paths...)
	}
	return transfer.TextData(strings.Join(texts, "\n\n")), nil
}

// A link is safe to move without resolving any remote content on hover.
// Authorized DSH resources and explicit byte providers stay on their own path.
func shelfWebLink(source fileActionSource) bool {
	if source.Bytes != nil || fileActionResourceAddress(source) != "" {
		return false
	}
	scheme, _, ok := strings.Cut(fileActionURL(source), "://")
	return ok && (strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https"))
}

func (a *desktop) shelfFilePayload(source fileActionSource) shelfDrag {
	origin := a.shelfOrigin()
	if source.SessionID != "" && source.SessionID != origin.Session {
		origin.Session = source.SessionID
		origin.Conversation = shelf.SourceTitle(a.knownSessionTitle(source.SessionID))
	}
	if source.ProjectPath != "" {
		origin.Project = source.ProjectPath
	}
	if shelfWebLink(source) {
		link, _ := browserPanelAddress(fileActionURL(source))
		if link == "" {
			return shelfDrag{}
		}
		return shelfDrag{items: shelf.Collection{{Kind: shelf.Link, Text: link, Origin: origin}}}
	}
	if fileActionHasOriginal(source) {
		return shelfDrag{original: &source, origin: origin}
	}
	path := a.fileActionAbsolute(source)
	if path == "" {
		return shelfDrag{}
	}
	return shelfDrag{items: shelf.Collection{{Kind: shelfFileKind(path, source.DirectoryTarget), Path: path, Origin: origin}}}
}

func (a *desktop) shelfFileSource(e ui.Element, source fileActionSource) {
	if !mygoExtras {
		return
	}
	d := a.shelfFilePayload(source)
	if d.original != nil || source.ImageTarget {
		// Images retain their existing original-byte drag provider. It may
		// resolve to a short-lived export; never persist that export's path.
		if d.original != nil || len(d.items) > 0 {
			e.Drag(d)
		}
		return
	}
	a.shelfSource(e, d.items)
}

// Only the actual collection zones accept external file/data offers. The
// main composer keeps DSH's normal external attachment handling elsewhere.
func shelfDrop(e ui.Element, external bool) (shelfDrag, bool, bool) {
	if v, ok := ui.Drop[shelfDrag](e); ok {
		return v, false, true
	}
	if v, ok := ui.DragOver[shelfDrag](e); ok {
		return v, true, false
	}
	return shelfExternalDrop(e, external)
}

func shelfExternalDrop(e ui.Element, external bool) (shelfDrag, bool, bool) {
	if external {
		options := shelfDropOptions
		offer, over := ui.DataDragOver(e, options)
		if over {
			if formats := shelfTransferFormats(offer.Formats); len(formats) > 1 {
				options.Formats, options.FirstMatchOnly = formats, false
			}
		}
		if drop, ok := ui.DropData(e, options); ok {
			return shelfDrag{external: drop.Data}, false, true
		}
		if over {
			return shelfDrag{}, true, false
		}
		// Some platforms only provide the older path-based file events.
		if paths := e.DroppedFiles(); len(paths) > 0 {
			return shelfDrag{paths: slices.Clone(paths)}, false, true
		}
		if e.FileDragOver() {
			return shelfDrag{}, true, false
		}
	}
	return shelfDrag{}, false, false
}

func (s *shelfController) readTransfer(ctx context.Context, d shelfDrag, policy fileSourcePolicy) (shelf.Collection, error) {
	if d.original != nil {
		src := *d.original
		body, err := policy.open(ctx, src)
		if err != nil {
			return nil, err
		}
		defer body.Close()
		if src.Name == "" && body.Name != "" {
			src.Name = body.Name
		}
		if src.MediaType == "" {
			src.MediaType = body.MediaType
		}
		v, err := s.files.capture(ctx, body, fileActionSourceName(src), src.MediaType, d.origin)
		if err != nil {
			return nil, err
		}
		return shelf.Collection{v}, nil
	}
	if len(d.paths) > 0 {
		return shelfPaths(d.paths, d.origin)
	}
	if len(d.items) > 0 {
		return d.items, nil
	}
	data := d.external
	format, ok := data.Preferred(shelfDropOptions.Formats...)
	if !ok {
		return nil, errShelfFormat
	}
	if format == transfer.FileList || format == transfer.URIList {
		paths, err := data.Files()
		if err != nil {
			return nil, err
		}
		if len(paths) > 0 {
			return shelfPaths(paths, d.origin)
		}
		if format == transfer.FileList {
			return nil, shelf.ErrPath
		}
	}
	raw, err := data.Read(format)
	if err != nil {
		return nil, err
	}
	if format == transfer.PNG {
		return s.captureShelfImage(ctx, raw, "png", d.origin)
	}
	if uri := shelfDataImage(raw); len(uri) != 0 {
		return s.captureShelfDataImage(ctx, uri, d.origin)
	}
	if format != transfer.HTML {
		if markup, err := data.Read(transfer.HTML); err == nil {
			if uri := shelfDataImage(markup); len(uri) != 0 {
				return s.captureShelfDataImage(ctx, uri, d.origin)
			}
		}
	}
	if len(bytes.TrimSpace(raw)) == 0 || bytes.IndexByte(raw, 0) >= 0 || !utf8.Valid(raw) {
		return nil, shelf.ErrText
	}
	return shelf.Collection{shelf.Plain(string(raw))}, nil
}

// A destination is captured at drop time. A slow original-file provider must
// never redirect its result into the conversation that happens to be open
// when the worker finishes.
type shelfIntent struct {
	editor                *shelf.Item
	favorite, music, dock bool
	gather                bool
	insert                bool
	quote                 bool
	instruction           string
	question              string
	makePrompt            bool
	extend                bool
	show                  bool
	path, session         string
	prepend               shelf.Collection
}

// Only accept local files on the editor. Text drops and selections still
// belong to the editor itself. Never turn a path into Markdown source.
func (s *shelfController) editorDrop(c *ui.Context, field ui.Element, entry *shelf.Item) {
	if c.HasOpenDialog() || c.HasOpenPopover() {
		return
	}
	opts := transfer.DropOptions{Formats: []transfer.Format{transfer.FileList}, Operations: transfer.Copy}
	_, over := ui.DataDragOver(field, opts)
	if over || field.FileDragOver() {
		field.Background(c.Theme().Accent.Alpha(.075)).Radius(8)
	}
	if drop, ok := ui.DropData(field, opts); ok {
		s.take(shelfDrag{external: drop.Data}, shelfIntent{editor: entry})
	} else if paths := field.DroppedFiles(); len(paths) > 0 {
		s.take(shelfDrag{paths: slices.Clone(paths)}, shelfIntent{editor: entry})
	}
}

func (s *shelfController) attachEditorFiles(entry *shelf.Item, items shelf.Collection) {
	for _, item := range items {
		if (item.Kind != shelf.File && item.Kind != shelf.Image) || item.Path == "" {
			s.fail(errors.New(s.tr("请拖入本地文件或图片", "Drop local files or images")))
			return
		}
	}
	files, _, err := shelf.Collection(nil).Add(items)
	if err != nil {
		s.fail(err)
		return
	}
	next := slices.Clone(entry.Sources())
	for _, item := range files {
		if !slices.ContainsFunc(next, func(prev shelf.Item) bool {
			return prev.IsFile() && strings.EqualFold(prev.Path, item.Path)
		}) {
			next = append(next, item)
		}
	}
	if len(next) > shelf.MaxBatch || entry.Kind == shelf.Text && len(next) >= shelf.MaxBatch {
		s.fail(shelf.ErrBatch)
		return
	}
	if len(next) != len(entry.Sources()) {
		*entry = entry.WithSources(next)
	}
	s.status, s.problem = "", false
}

func (s *shelfController) take(d shelfDrag, intent shelfIntent) {
	if s.closed {
		return
	}
	if s.busy {
		s.fail(errors.New(s.tr("请等上一项处理完成", "Wait until the previous item is ready")))
		return
	}
	if intent.insert && intent.instruction == "" && len(d.items) == 1 &&
		d.items[0].Kind == shelf.Prompt && len(d.items[0].Sources()) > 0 {
		// Dragging a saved task within MyGo carries its references. The
		// operating system text representation only contains the template.
		intent.instruction, intent.quote = d.items[0].Text, true
		d.items = d.items[0].Sources()
	}
	if intent.insert {
		// Expand before validation, including the async file path. A missing
		// attachment must fail the entire insertion without changing the draft.
		intent.prepend = intent.prepend.ExpandNotes()
		d.items = d.items.ExpandNotes()
	}
	a := s.app
	target := a.shelfDestination()
	apply := func(items shelf.Collection, err error) {
		if s.closed {
			return
		}
		s.busy = false
		s.files.publish(items)
		defer s.changed()
		if intent.editor != nil && intent.editor != s.entry {
			return // Canceled or switched to a different edit during file I/O.
		}
		if err != nil {
			s.fail(err)
			return
		}
		if intent.editor != nil {
			s.attachEditorFiles(intent.editor, items)
			return
		}
		if intent.music {
			direct := s.pocket.page == "home" && len(items) > 0 && items[0].IsFile() && items[0].Asset == "" && pocketAudioFile(items[0].Path)
			if !direct {
				if s.pocket.page == "home" || s.pocket.mini {
					s.changePocketFace(faceQueue)
				} else {
					s.openPocket("music")
				}
			}
			var inputs []string
			for _, item := range items {
				if item.IsFile() && item.Asset == "" {
					inputs = append(inputs, item.Path)
					continue
				}
				if text := strings.TrimSpace(item.Text); text != "" && len(items) == 1 {
					if pocketShare.MatchString(text) {
						s.pocket.source = text
						s.pocket.adding = true
						s.importMusic([]string{text}, false)
					} else {
						s.pocket.prompt = text
					}
					return
				}
				s.pocket.notice = errPocketSource.Error()
				s.report(s.pocket.notice, true)
				return
			}
			s.importMusic(inputs, len(inputs) > 0 && pocketAudioFile(inputs[0]))
			return
		}
		if intent.makePrompt {
			if len(items) != 1 || items[0].IsReference() {
				s.fail(errors.New(s.tr("请拖入一段文字作为提示词", "Drop one text item to create a prompt")))
				return
			}
			s.openPocket("prompts")
			s.editPromptWithFiles(items[0])
			s.show(true)
			return
		}
		if !intent.insert {
			// A saved template owns its sources. A separate copy dragged
			// out of it does not inherit that persistence implicitly.
			if slices.ContainsFunc(items, func(v shelf.Item) bool { return v.Pinned && v.Kind != shelf.Prompt }) {
				items = slices.Clone(items)
				for i := range items {
					if items[i].Kind != shelf.Prompt {
						items[i].Pinned = false
					}
				}
			}
			s.addToBook(items, intent)
			return
		}
		// An imported binary must have an owner while it is in use.
		if slices.ContainsFunc(items, func(v shelf.Item) bool { return v.Asset != "" && v.ID == "" }) {
			if !s.collect(items, false) {
				return
			}
		}
		if !a.shelfDestinationMatches(target) {
			s.fail(errors.New(s.tr("对话已切换，请重新选择目标", "Conversation changed. Choose the destination again.")))
			return
		}
		s.writeDraft(shelfJoined(intent.prepend, items), intent)
	}
	if len(d.items) > 0 && !slices.ContainsFunc(d.items, shelf.Item.IsFile) && !slices.ContainsFunc(intent.prepend, shelf.Item.IsFile) {
		apply(d.items, nil)
		return
	}
	var policy fileSourcePolicy
	if d.original != nil {
		policy = a.originalFileOperations().policy
	}
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	if d.original != nil && d.original.lifetime != nil {
		stop := context.AfterFunc(d.original.lifetime, cancel)
		deferCancel := cancel
		cancel = func() { stop(); deferCancel() }
	}
	s.busy = true
	s.refresh()
	work := func() (shelf.Collection, error) {
		defer cancel()
		items, err := s.readTransfer(ctx, d, policy)
		if err != nil {
			return nil, err
		}
		for _, v := range shelfJoined(intent.prepend, items) {
			if v.IsFile() {
				path := s.files.path(v)
				if !filepath.IsAbs(path) || hasMentionControlRune(path) {
					return items, shelf.ErrPath
				}
				info, err := os.Stat(path)
				if err != nil || info.IsDir() != (v.Kind == shelf.Folder) || !info.IsDir() && !info.Mode().IsRegular() {
					return items, &shelfMissingFile{name: v.Title()}
				}
			}
		}
		return items, ctx.Err()
	}
	if a.window == nil {
		apply(work())
		return
	}
	window := a.window
	go func() {
		items, err := work()
		window.Update(func() { apply(items, err) })
	}()
}

func (s *shelfController) paste(c *ui.Context) {
	service := c.Services()
	formats := shelfTransferFormats(service.ClipboardFormats())
	if len(formats) == 0 {
		s.fail(errors.New(s.tr("剪贴板没有可暂存的内容", "No supported clipboard content")))
		return
	}
	data := service.ReadClipboardData(formats...)
	s.gather(shelfDrag{external: data})
}

func (s *shelfController) copy(items shelf.Collection) {
	if len(items) == 0 {
		return
	}
	data, err := s.app.shelfData(items)
	if err == nil {
		err = mygo.Clipboard.Write(data)
	}
	if err != nil {
		s.fail(err)
		return
	}
	s.report(s.tr("已复制", "Copied"), false)
}
