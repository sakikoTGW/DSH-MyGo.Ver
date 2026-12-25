package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"dsh-mygo/internal/features/conversation/attachmentdrop"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// composerAttachment is one staged file in the composer rail: its local bytes,
// preparation state, and either the upload receipt or inline image the prompt carries
// (ui-conversation/service.ts:257-277,330-336, ui-attachment/FileCard.tsx).
type composerAttachment struct {
	Path           string
	Name           string
	Size           int64
	ReceiptID      string
	InlineImage    *dsh.AttachmentRef
	Uploading      bool
	Err            string
	MediaType      string
	ClipboardData  []byte
	preview        *ui.Bitmap
	uploadCancel   context.CancelFunc
	uploadRevision uint64
}

// composerClipboardFiles reads the local files on the clipboard for a paste.
// MyGo's clipboard is main-thread only, so the paste handlers call it while
// they run on the event loop, as the editor's own text paste does
// (richtext/clipboard.go:205-241). It is a variable so tests can paste without
// the application the native clipboard belongs to.
var composerClipboardFiles = clipboardFilePaths

// clipboardFilePaths reads the clipboard's file list by the formats it
// actually advertises. Windows maps a copied file list to FileList and
// URIList together (internal/windows/clipboard.go:121-128), where asking for
// both is the same read; a clipboard that carries only a text/uri-list, as a
// browser's copied file links do, still yields its local paths, while asking
// ReadFiles for a format it does not offer fails the whole read with
// transfer.ErrFormat.
func clipboardFilePaths() ([]string, error) {
	var asked []transfer.Format
	for _, format := range mygo.Clipboard.Formats() {
		if format == transfer.FileList || format == transfer.URIList {
			asked = append(asked, format)
		}
	}
	if len(asked) == 0 {
		return nil, nil
	}
	data, err := mygo.Clipboard.Read(asked...)
	if err != nil {
		return nil, err
	}
	return data.Files()
}

// composerStageUpload stages one rail item's file and returns the receipt the
// prompt binds. It is a variable so tests exercise the rail and the send gate
// without a Host bridge.
var composerStageUpload = func(ctx context.Context, client *dsh.Client, sessionID, path string) (composerUpload, error) {
	return uploadPathForClient(ctx, client, sessionID, path)
}

// composerRunUpload starts one staged upload. Tests replace it to stage inline,
// where an answer from another goroutine would arrive after the assertion.
var composerRunUpload = func(run func()) { go run() }

// composerAttachmentCat resolves the catalog's copy in the current locale.
func (a *desktop) composerAttachmentCat(c *ui.Context) *attachmentdrop.Catalog {
	if officialLanguageID(c.Locale()) == "en" {
		return attachmentdrop.English()
	}
	return attachmentdrop.Chinese()
}

// composerAttachmentList is the open Session's rail contents.
func (a *desktop) composerAttachmentList() []*composerAttachment {
	if a.composerFiles == nil || a.sessionID == "" {
		return nil
	}
	return a.composerFiles[a.sessionID]
}

// composerUploading reports whether the rail still has an upload in flight; the
// official composer holds the text until every upload settles.
func (a *desktop) composerUploading() bool {
	for _, item := range a.composerAttachmentList() {
		if item.Uploading {
			return true
		}
	}
	return false
}

// composerUploadsPending holds submission until every staged attachment is ready,
// including failed uploads that must be retried or removed (InputBar.tsx:99-104).
func (a *desktop) composerUploadsPending() bool {
	for _, item := range a.composerAttachmentList() {
		if item.Uploading || item.Err != "" || item.ReceiptID == "" && item.InlineImage == nil {
			return true
		}
	}
	return false
}

// readyComposerReceipts returns the staged receipts the next prompt carries.
func (a *desktop) readyComposerReceipts() []string {
	receipts := make([]string, 0, 4)
	for _, item := range a.composerAttachmentList() {
		if item.ReceiptID != "" && item.Err == "" && !item.Uploading {
			receipts = append(receipts, item.ReceiptID)
		}
	}
	return receipts
}

// readyComposerAttachments preserves intake order for staged ordinary-session
// receipts and child-session images prepared for inline prompt admission.
func (a *desktop) readyComposerAttachments() []dsh.AttachmentRef {
	attachments := make([]dsh.AttachmentRef, 0, len(a.composerAttachmentList()))
	for _, item := range a.composerAttachmentList() {
		if item.Uploading || item.Err != "" {
			continue
		}
		if item.InlineImage != nil {
			attachments = append(attachments, *item.InlineImage)
		} else if item.ReceiptID != "" {
			attachments = append(attachments, dsh.AttachmentRef{Type: "file", ReceiptID: item.ReceiptID})
		}
	}
	return attachments
}

// composerEmpty mirrors InputBar's `empty` (InputBar.tsx:97): a composer with
// neither draft text nor a staged attachment.
func (a *desktop) composerEmpty() bool {
	return strings.TrimSpace(a.draft) == "" && len(a.composerAttachmentList()) == 0
}

// composerSendable mirrors the primary control's disabled rule
// (InputBar.tsx:381-382): nothing to send, no connection, a send under way, or
// an uploading or failed attachment keeps the control off. Prepared receipts or
// inline images alone are enough for an attachment-only draft.
func (a *desktop) composerSendable() bool {
	if a.composerEmpty() || a.client == nil || a.readOnlySession || a.opening || a.sending[a.sessionID] || a.composerSubmissionLocked() {
		return false
	}
	return !a.composerUploadsPending()
}

// echoAttachments is the local record of the Session's ready composer files, for
// the row a send shows before the Host records the message.
func (a *desktop) echoAttachments(sessionID string) []attachmentRecord {
	items := a.composerFiles[sessionID]
	records := make([]attachmentRecord, 0, len(items))
	for _, item := range items {
		if item.Uploading || item.Err != "" || item.Path == "" {
			continue
		}
		records = append(records, attachmentRecord{
			Name: item.Name, MediaType: item.MediaType, Path: item.Path, Bytes: item.Size,
		})
	}
	return records
}

// A late acknowledgement must not discard files added for the next prompt,
// even if the user picked the same file again.
func (a *desktop) retireComposerAttachments(sessionID string, sent []*composerAttachment) {
	if len(sent) == 0 {
		return
	}
	remaining := slices.DeleteFunc(a.composerFiles[sessionID], func(item *composerAttachment) bool {
		if !slices.Contains(sent, item) {
			return false
		}
		item.cancelComposerUpload()
		return true
	})
	if len(remaining) == 0 {
		delete(a.composerFiles, sessionID)
	} else {
		a.composerFiles[sessionID] = remaining
	}
}

func (a *desktop) clearComposerAttachments(sessionID string) {
	if a.composerFiles != nil {
		for _, item := range a.composerFiles[sessionID] {
			item.cancelComposerUpload()
		}
		delete(a.composerFiles, sessionID)
	}
	if a.composerDrag != nil {
		a.composerDrag.Reset()
	}
}

// addComposerFiles follows the desktop path bridge, not the browser fallback.
// preload-app.ts:107-112 supplies paths; apply.ts:498-533 references ordinary
// local files and folders inline, and uploads only PNG/JPEG/WebP/GIF here.
// Preflight is atomic: no valid prefix uploads when a later path cannot be
// represented by the @ grammar (apply-inject.client.spec.tsx:635-648).
func (a *desktop) addComposerFiles(c *ui.Context, paths []string) {
	sessionID := a.sessionID
	if sessionID == "" {
		a.notice = "请先打开会话，再添加附件"
		return
	}
	if a.sending[sessionID] {
		return
	}
	for _, path := range paths {
		if hasMentionControlRune(path) {
			a.notice = officialText(c, "路径含有无法引用的字符，请改名后再试")
			return
		}
	}
	list := a.composerFiles[sessionID]
	seenImages := make(map[string]bool, len(list))
	for _, item := range list {
		seenImages[item.Path] = true
	}
	var refs []composerReference
	var uploads []*composerAttachment
	for _, supplied := range paths {
		path, err := filepath.Abs(supplied)
		if err != nil {
			a.notice = err.Error()
			if c != nil {
				c.Invalidate()
			}
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			a.notice = err.Error()
			if c != nil {
				c.Invalidate()
			}
			continue
		}
		if info.IsDir() || !attachmentdrop.IsImageMediaType(attachmentdrop.MediaTypeForName(info.Name())) {
			refs = append(refs, composerLocalFileReference(path, info.IsDir()))
			continue
		}
		if seenImages[path] {
			continue
		}
		seenImages[path] = true
		uploads = append(uploads, &composerAttachment{
			Path: path, Name: info.Name(), Size: info.Size(), Uploading: true,
			MediaType: attachmentdrop.MediaTypeForName(info.Name()),
		})
	}
	a.insertComposerFileReferences(refs)
	if len(uploads) > 0 {
		if a.composerFiles == nil {
			a.composerFiles = map[string][]*composerAttachment{}
		}
		a.composerFiles[sessionID] = append(list, uploads...)
		for _, item := range uploads {
			a.startComposerUpload(sessionID, item)
		}
	}
	if c != nil && (len(refs) > 0 || len(uploads) > 0) {
		c.Invalidate()
	}
}

// composerSessionUsesInlineImages follows the official distinction between
// ordinary Sessions and child continuations. Resolve it before the worker starts,
// so navigation cannot redirect an attachment to another Session's admission path.
func (a *desktop) composerSessionUsesInlineImages(sessionID string) bool {
	if sessionID == a.sessionID {
		return a.isSubagentSession()
	}
	meta := a.sessionMetas[sessionID]
	return meta != nil && (meta.ParentSession != "" || meta.Origin == subagentOrigin)
}

// prepareComposerInlineImage snapshots file bytes once, just as a browser File
// does, and leaves attachment validation and persistence to prompt admission.
func prepareComposerInlineImage(ctx context.Context, path string, data []byte, mediaType, name string) (dsh.AttachmentRef, error) {
	if err := ctx.Err(); err != nil {
		return dsh.AttachmentRef{}, err
	}
	if data == nil {
		var err error
		data, err = os.ReadFile(path)
		if err != nil {
			return dsh.AttachmentRef{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return dsh.AttachmentRef{}, err
	}
	return dsh.AttachmentRef{Type: "image", MediaType: mediaType, Data: base64.StdEncoding.EncodeToString(data), Name: name}, nil
}

// startComposerUpload prepares one rail item. Ordinary Sessions stage uploads;
// child images keep their bytes for the prompt instead of requesting a forbidden
// file upload (ui-conversation/service.ts:257-277,330-336).
func (a *desktop) startComposerUpload(sessionID string, item *composerAttachment) {
	item.cancelComposerUpload()
	item.Uploading, item.Err, item.ReceiptID, item.InlineImage = true, "", "", nil
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, item.uploadCancel = context.WithCancel(ctx)
	revision := item.uploadRevision
	path, data, mediaType, name, client := item.Path, item.ClipboardData, item.MediaType, item.Name, a.client
	if mediaType == "" {
		mediaType = attachmentdrop.MediaTypeForName(path)
	}
	inline := a.composerSessionUsesInlineImages(sessionID) && attachmentdrop.IsImageMediaType(mediaType)
	composerRunUpload(func() {
		var answer composerUpload
		var inlineImage *dsh.AttachmentRef
		var err error
		if inline {
			var image dsh.AttachmentRef
			image, err = prepareComposerInlineImage(ctx, path, data, mediaType, name)
			if err == nil {
				inlineImage = &image
			}
		} else if data != nil {
			answer, err = uploadComposerClipboardImage(ctx, client, sessionID, data, mediaType, name)
		} else {
			answer, err = composerStageUpload(ctx, client, sessionID, path)
		}
		if err == nil && inlineImage == nil && answer.ReceiptID == "" {
			err = fmt.Errorf("attachment upload returned no receipt")
		}
		apply := func() {
			if item.uploadRevision != revision {
				return
			}
			if item.uploadCancel != nil {
				item.uploadCancel()
				item.uploadCancel = nil
			}
			item.Uploading = false
			if err != nil {
				item.Err = err.Error()
				return
			}
			item.ReceiptID, item.InlineImage = answer.ReceiptID, inlineImage
		}
		if a.window != nil {
			a.window.Update(apply)
			return
		}
		apply()
	})
}

// removeComposerAttachment drops one rail item; a removed upload keeps its
// staged receipt unreferenced only until the session retires it.
func (a *desktop) removeComposerAttachment(c *ui.Context, target *composerAttachment) {
	sessionID := a.sessionID
	list := a.composerFiles[sessionID]
	target.cancelComposerUpload()
	kept := list[:0]
	for _, item := range list {
		if item != target {
			kept = append(kept, item)
		}
	}
	if len(kept) == 0 {
		delete(a.composerFiles, sessionID)
	} else {
		a.composerFiles[sessionID] = kept
	}
	if c != nil {
		c.Invalidate()
	}
}

// pasteComposerFiles adds the clipboard's file list to the rail and reports
// whether the composer took the paste, so the text a file list also carries
// never lands in the draft. It mirrors the official intake: a paste holding
// files adds them, and a plain text paste stays with the editor
// (ui-conversation/src/client/input/file-intake.ts, drop-events.ts:71-81).
func (a *desktop) pasteComposerFiles(c *ui.Context) bool {
	if a.sessionID == "" || a.readOnlySession || a.sending[a.sessionID] {
		return false
	}
	files, err := composerClipboardFiles()
	if err != nil {
		// A file-list read failure must not turn the same paste into a bitmap.
		a.notice = err.Error()
		return false
	}
	if len(files) > 0 {
		a.addComposerFiles(c, files)
		return true
	}
	return a.addComposerClipboardImage(c, composerClipboardImage())
}

// composerAttachmentRailState belongs to the mounted rail, not the draft.
// A rail mounted over held attachments starts at the beginning; growth while
// mounted reveals the new end (AttachmentRail.tsx:62-84).
type composerAttachmentRailState struct {
	scroll      ui.ScrollState
	count       int
	width       float32
	left, right bool
}

type composerAttachmentRailKey struct {
	owner     *desktop
	sessionID string
}

// composerAttachmentRail draws staged files in intake order, with edge paging
// driven by the laid-out viewport and scroll range (AttachmentRail.tsx).
func (a *desktop) composerAttachmentRail(c *ui.Context) {
	items := a.composerAttachmentList()
	if len(items) == 0 {
		return
	}
	cat := a.composerAttachmentCat(c)
	root := ui.Box(c.Key(composerAttachmentRailKey{a, a.sessionID})).FillWidth().MinWidth(0).Height(64).Shrink(0).
		Label(officialStreamText(c, "待发送附件", "Pending attachments"))
	state := ui.Local(root, "rail", func() composerAttachmentRailState {
		return composerAttachmentRailState{count: len(items)}
	})
	if len(items) > state.count {
		// Cancel any in-flight page and let layout clamp against the new extent.
		state.scroll = ui.ScrollState{X: math.MaxFloat32}
	}
	state.count = len(items)
	// Bounds and MaxX are from the last layout while building. Read them after
	// placement too, so a sidebar/panel resize and initial mount publish fresh
	// edges without waiting for another input event (ResizeObserver in TSX).
	root.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
		left := state.scroll.X > 1
		right := state.scroll.X < state.scroll.MaxX-1
		if bounds.W != state.width || left != state.left || right != state.right {
			state.width, state.left, state.right = bounds.W, left, right
			c.Invalidate()
		}
	})
	root.Children(func() {
		ui.ScrollHorizontal(c.Key("rail")).FillWidth().MinWidth(0).Height(64).Scrollbars(false).
			Padding(0, 8).Gap(10).TrackScroll(&state.scroll).
			HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputScroll || ev.DY == 0 {
					return false
				}
				// Native deltas are already DIPs. Preserve a diagonal pan's X;
				// only pure vertical ticks are capped at 60px (TSX:109-120).
				delta := ev.DX
				if delta == 0 {
					delta = min(max(ev.DY, -60), 60)
				}
				state.scroll = ui.ScrollState{
					X:    min(max(state.scroll.X+delta, 0), state.scroll.MaxX),
					MaxX: state.scroll.MaxX,
				}
				c.Invalidate()
				return true
			}).Children(func() {
			for _, item := range items {
				a.composerAttachmentCard(c, item, cat)
			}
		})
		if state.left {
			composerAttachmentRailArrow(c, state, -1)
		}
		if state.right {
			composerAttachmentRailArrow(c, state, 1)
		}
	})
}

// composerAttachmentRailArrow overlays the rail without taking viewport space
// (AttachmentRail.module.css:90-122: 24px circle, centered, 4px edge inset).
func composerAttachmentRailArrow(c *ui.Context, state *composerAttachmentRailState, direction float32) {
	label := officialStreamText(c, "向左滚动附件", "Scroll attachments left")
	icon := "chevron-left-outline-regular"
	if direction > 0 {
		label = officialStreamText(c, "向右滚动附件", "Scroll attachments right")
		icon = "chevron-right-outline-regular"
	}
	button := ui.ButtonBase(c.Key(icon)).Absolute().Top(20).Size(24, 24).Padding(0).Radius(999).Center().
		Label(label).Tooltip(label).Cursor(ui.CursorPointer).
		Background(composerInputSurface(c.Theme().Dark)).
		Shadow(0, 0, 0, .5, c.Theme().Border).
		Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, .03)).
		Shadow(0, 0, 16, 0, ui.RGBA(0, 0, 0, .02))
	if direction < 0 {
		button = button.Left(4)
	} else {
		button = button.Right(4)
	}
	if button.Hovered() {
		fill := ui.RGB(241, 243, 245)
		if c.Theme().Dark {
			fill = ui.RGB(53, 54, 56)
		}
		button = button.Background(fill)
	}
	button.Children(func() { glyph(c, icon, 16).TextColor(c.Theme().TextMuted) })
	if button.Clicked() {
		distance := max(state.width-64, 200)
		state.scroll.ScrollTo(min(max(state.scroll.X+direction*distance, 0), state.scroll.MaxX), 0, ui.Smooth)
		c.Invalidate()
	}
}

// composerAttachmentCard is one 240x64 FileCard: file glyph, name, meta line and
// the remove control, including while an upload is pending.
func (a *desktop) composerAttachmentCard(c *ui.Context, item *composerAttachment, cat *attachmentdrop.Catalog) {
	card := ui.Row(c).Width(240).Height(64).Shrink(0).Padding(12).Gap(10).Radius(12).
		AlignItems(ui.Center).Background(c.Theme().Surface).Border(.5, c.Theme().Border)
	card.Children(func() {
		if item.preview != nil {
			ui.Image(c, item.preview).Size(36, 36).Radius(6).Label(item.Name)
		} else {
			fileTypeIcon(c, item.Name, 28)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			appText(c, item.Name).FontSize(14).FontWeight(500).FixedLineHeight(22).SingleLine()
			switch {
			case item.Err != "":
				appText(c, cat.ErrorText(item.Err, attachmentdrop.DefaultLimits())).FontSize(11).TextColor(c.Theme().Danger).SingleLine().Tooltip(item.Err).Label(item.Err)
			case item.Uploading:
				appText(c, officialText(c, "上传中…")).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
			default:
				appText(c, attachmentdrop.FileCardMeta(item.Name, item.Size)).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
			}
		})
		if !item.Uploading && item.Err != "" {
			label := strings.ReplaceAll(officialText(c, "重试上传 {name}"), "{name}", item.Name)
			if iconButton(c, "refresh-outline-regular", label).Clicked() {
				a.startComposerUpload(a.sessionID, item)
				c.Invalidate()
			}
		}
		if iconButton(c, "close-outline-regular", "移除附件").Clicked() {
			a.removeComposerAttachment(c, item)
		}
	})
}

// composerDropOverlay draws the window-level drop invitation
// (ui-attachment/DropOverlay.tsx, DropOverlay.module.css:1-52): a mask over
// every pane, decoration only, so the file drag stays over the page beneath it
// and the composer keeps an accurate over/leave state from its element. The
// official illustration is an SVG of tilted file cards; the native shell draws
// the upload glyph in its place.
func (a *desktop) composerDropOverlay(c *ui.Context) {
	if a.composerDrag == nil || !a.composerDrag.Active() {
		return
	}
	accepting := a.sessionID != ""
	cat := a.composerAttachmentCat(c)
	title, desc := cat.DropOverlay(accepting, attachmentdrop.DefaultLimits())
	width, height := c.Size()
	if width <= 0 || height <= 0 {
		return
	}
	// --dsw-alias-bg-mask-drop (ui-theme styles/design-platform.css:188, 340).
	mask := ui.RGBA(255, 255, 255, .70)
	glyphColor := c.Theme().Accent
	if c.Theme().Dark {
		mask = ui.RGBA(39, 39, 48, .70)
	}
	ui.Overlay(c, func() {
		ui.Column(c).Absolute().Left(0).Top(0).Width(width).Height(height).
			Background(mask).BackdropBlur(10).IgnoreInput(true).Center().Children(func() {
			ui.Column(c).MaxWidth(max(width-80, 160)).Gap(16).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(115, 84).Center().Children(func() {
					ui.Box(c).Size(72, 72).Radius(20).Center().
						Background(c.Theme().Accent.Alpha(.12)).Children(func() {
						glyph(c, "upload-outline-medium", 38).TextColor(glyphColor)
					})
				})
				appText(c, title).FontSize(20).FontWeight(500).FixedLineHeight(28).
					TextColor(c.Theme().Text).TextAlign(ui.Center).MaxWidth(max(width-80, 160))
				if desc != "" {
					appText(c, desc).FontSize(14).FixedLineHeight(22).
						TextColor(c.Theme().TextMuted).TextAlign(ui.Center)
				}
			})
		})
	})
}

// composerAttachmentIntake feeds the composer from MyGo's native file entry
// points: the window-wide drag-over boolean for the invitation, the dropped
// paths for the batch, and the clipboard's file list for the keyboard route
// (parent packages/client/ui-attachment/src/client/drop-events.ts).
//
// The target is the window root rather than the card: the official listeners
// are document-level, so a file dropped anywhere in the window lands in the
// composer, while an inner element that takes files itself still wins
// (ui/drop.go:26-34).
func (a *desktop) composerAttachmentIntake(c *ui.Context, target ui.Element) {
	if a.composerDrag == nil {
		a.composerDrag = attachmentdrop.NewTracker()
	}
	// Observe every frame: the tracker only reports the transition, and the
	// overlay reads its state afterwards in this same frame.
	if a.importOpen || a.account.loginOpen || a.account.signOutOpen {
		a.composerDrag.Reset()
		return
	}
	// Typed content keeps its original identity and never falls through
	// into a second upload of the drag's system file representation.
	local, handled := a.shelfWindowTarget(c, target)
	opts := transfer.DropOptions{Formats: []transfer.Format{transfer.FileList}, Operations: transfer.Copy}
	_, over := ui.DataDragOver(target, opts)
	native, drop := ui.DropData(target, opts)
	if a.composerDrag.Observe(!local && (over || target.FileDragOver())) {
		c.Invalidate()
	}
	if handled {
		a.composerDrag.Reset()
	} else if drop {
		a.composerDrag.Reset()
		if files, err := native.Data.Files(); err == nil && len(files) > 0 {
			a.addComposerFiles(c, files)
		}
	} else if files := target.DroppedFiles(); len(files) > 0 {
		a.composerDrag.Reset()
		a.addComposerFiles(c, files)
	}
	// The window capture routes non-editable Ctrl+V through
	// captureComposerClipboard; composerRichKey owns the editor's paste.
	// Both routes share this same file/bitmap intake and upload rail.
}
