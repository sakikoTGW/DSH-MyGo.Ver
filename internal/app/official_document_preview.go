package app

// The document-preview tab (official
// @deepseek-ai/dsh-client-ui-sidebar-documentpreview): it previews a file of the
// Session workspace with the renderer registered for its extension, falling back
// to plain text for an unknown one.
//
// Official sources:
//   - packages/client/ui-sidebar-documentpreview/src/client/definition.ts:20-46 —
//     the tab type: id `@deepseek-ai/dsh-client-ui-sidebar-documentpreview`, kind
//     `text`, claim band `fallback`, and the tab title is the file's basename.
//   - .../README.zh.md:12,36 — the tab provides the file path, the renderer
//     choice, line wrapping and reload in its header, and it renders text,
//     Markdown, code, images, PDF, Office and HTML; unknown suffixes fall back to
//     plain text.
//   - .../README.zh.md:36 — a known binary container suffix with no registered
//     renderer shows the file-type icon and the unsupported notice under the path
//     header, and no read is started.
//   - .../src/client/TextPreview.module.css and .../code/CodeBody.module.css — the
//     header row, its tertiary path label and the code body that sits on the
//     pane's own background.
//   - .../src/client/locales.ts (the zh block) — the copy used below:
//     文档渲染中..., 重新读取文件, 自动换行, 该格式文件暂时无法预览,
//     文件不存在，可能已被移动或删除, 单页内容超过 {limit} 上限，无法读取,
//     读取失败：{message} and 重试.
//
// MyGo adaptation: native text/image/PDF/Office viewers keep their existing
// readers. HTML uses complete Host bytes and a separately owned opaque sandbox;
// its static/script policy follows pinned README.zh.md:53,64 and html/*.ts.
// Each tab owns its reader, wrap preference and scroll position.

import (
	"errors"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// documentPreviewState is the open document: its path, the text read for it, the
// load state and the wrap toggle the official header owns (README.zh.md:36: the
// preference is per tab and starts on).
type documentPreviewState struct {
	session  string
	file     string
	text     string
	err      error
	loading  bool
	binary   bool
	wrap     bool
	revision uint64
	scroll   ui.ScrollState
	// A file link may arrive before the asynchronous read or first layout.
	// Keep its source line until the native text geometry can reveal it.
	revealLine    int
	revealVersion uint64
	revealY       float32
	revealReady   bool
	markdown      *markdown.Options
	image         documentImageViewportState
	html          *documentHTMLState
	// pdf is the embedded viewer for a PDF document, kept per tab and rebuilt
	// when the path changes.
	pdf     *mygo.WebView
	pdfPath string

	// Office documents are converted asynchronously and then shown through the
	// same embedded PDF viewer as native PDF files.
	officePDF        string
	officeSource     string
	officeConverting bool
	officeErr        error
}

func (a *desktop) rightbarDocument() *documentPreviewState {
	tab := a.rightbarCurrentTab()
	if tab == nil || tab.kind != "text" {
		tab = a.openRightbarRecord("text", "", false)
	}
	return &tab.document
}

// documentPreviewBinarySuffixes are containers whose bytes must not fall through
// to the text reader. PDF has its own renderer; other entries keep the official
// unsupported notice until this build registers a renderer for them.
var documentPreviewBinarySuffixes = map[string]bool{
	// video (mpg/mpeg stay out: the official list leaves them to the text fallback)
	".mp4": true, ".mov": true, ".avi": true, ".mkv": true, ".webm": true,
	".flv": true, ".wmv": true, ".m4v": true,
	// audio
	".mp3": true, ".wav": true, ".flac": true, ".ogg": true, ".m4a": true,
	".aac": true, ".wma": true, ".opus": true,
	// archives
	".zip": true, ".gz": true, ".tgz": true, ".bz2": true, ".xz": true,
	".zst": true, ".7z": true, ".rar": true, ".tar": true, ".jar": true,
	// PDF and this build's unrendered containers
	".pdf": true, ".pages": true, ".numbers": true,
	// executables and compiled objects
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".bin": true,
	".o": true, ".class": true, ".pyc": true, ".wasm": true,
	// fonts
	".ttf": true, ".otf": true, ".woff": true, ".woff2": true, ".eot": true,
	// disk images and databases
	".dmg": true, ".iso": true, ".img": true, ".sqlite": true, ".db": true,
	// design documents and image formats without a renderer
	".psd": true, ".ai": true, ".sketch": true, ".tiff": true, ".tif": true,
	".heic": true, ".heif": true, ".avif": true,
}

// documentPreviewImageSuffixes are the image types the tab renders inline, the
// same set the official image renderer registers (README.zh.md:66).
var documentPreviewImageSuffixes = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".webp": true, ".bmp": true, ".ico": true, ".svg": true,
}

// documentPreviewTitle is the tab chip text: the official `title(address)` is the
// file's decoded basename (definition.ts:20-38).
func documentPreviewTitle(a *desktop) string {
	pane := a.nativeWorkspace.sessions[a.sessionID]
	if pane == nil || pane.file == "" {
		return ""
	}
	return filepath.Base(pane.file)
}

// documentPreviewBody is the tab body: the path header, then the renderer.
func documentPreviewBody(a *desktop, c *ui.Context) {
	pane := a.nativeWorkspace.sessions[a.sessionID]
	path := ""
	if pane != nil {
		path = pane.file
	}
	if tab := a.rightbarCurrentTab(); tab != nil && tab.resource != "" {
		path = tab.resource
	}
	absPath := a.documentPreviewAbsolute(path)
	a.documentPreviewSync(absPath)
	if documentPreviewHeader(a, c, absPath) {
		if tab := a.rightbarCurrentTab(); tab != nil && tab.kind == "text" {
			a.rightbarCloseTab(c, tab.id)
		}
		return
	}
	a.sidebarFilesPreview(c, func(frame *ui.Context) {
		switch {
		case absPath == "":
			a.rightbarNote(frame, rightbarCopy(frame,
				"在「文件」标签页里选择一个文件，这里会显示它的内容。",
				"Select a file in the Files tab to preview it here."))
		case documentPreviewIsHTML(absPath):
			documentPreviewHTML(a, frame, absPath)
		case a.rightbarDocument().loading:
			a.rightbarNote(frame, officialText(frame, "文档渲染中..."))
		case documentPreviewSuffix(absPath) == ".pdf":
			documentPreviewPDF(a, frame, absPath)
		case documentOfficeSuffixes[documentPreviewSuffix(absPath)]:
			documentPreviewOffice(a, frame, absPath)
		case a.rightbarDocument().binary:
			documentPreviewUnsupported(a, frame)
		case a.rightbarDocument().err != nil:
			documentPreviewFailure(a, frame)
		case documentPreviewImageSuffixes[documentPreviewSuffix(absPath)]:
			documentPreviewImage(a, frame, absPath)
		case documentPreviewSuffix(absPath) == ".md" || documentPreviewSuffix(absPath) == ".markdown":
			documentPreviewMarkdown(a, frame)
		default:
			documentPreviewText(a, frame)
		}
	})
}

// documentPreviewPDF shows a PDF in the system webview, whose built-in viewer
// renders pages, as the official tab's PDF renderer does. The viewer is kept per
// tab and replaced when the tab opens another file.
func documentPreviewPDF(a *desktop, c *ui.Context, path string) {
	// Without a window (headless tests) the tab keeps the unsupported notice.
	if a.window == nil {
		documentPreviewUnsupported(a, c)
		return
	}
	state := a.rightbarDocument()
	if state.pdf == nil || state.pdfPath != path || state.pdf.IsDestroyed() {
		if state.pdf != nil && !state.pdf.IsDestroyed() {
			state.pdf.Destroy()
		}
		state.pdf, state.pdfPath = nil, ""
		if a.window == nil {
			a.rightbarNote(c, officialText(c, "无法显示 PDF：窗口尚未就绪"))
			return
		}
		view, err := a.window.NewWebView(mygo.WebViewOptions{
			URL:  documentFileURL(path),
			Page: mygo.PageOptions{Untrusted: true},
		})
		if err != nil {
			a.rightbarNote(c, officialText(c, "无法显示 PDF")+"："+err.Error())
			return
		}
		state.pdf, state.pdfPath = view, path
	}
	ui.WebView(c, state.pdf).FillWidth().Grow(1).MinHeight(0)
}

// documentFileURL is the file:// URL the webview loads for a local document.
func documentFileURL(path string) string {
	slash := filepath.ToSlash(path)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	return (&url.URL{Scheme: "file", Path: slash}).String()
}

// documentPreviewAbsolute resolves the navigator's path (relative to the
// workspace root, slash-separated) into the file the preview reads.
func (a *desktop) documentPreviewAbsolute(path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(a.project.Path, filepath.FromSlash(path))
}

// Keep the close action and renderer controls reachable in narrow panes.
// Returning the request lets the caller unmount the renderer immediately.
func documentPreviewHeader(a *desktop, c *ui.Context, path string) bool {
	closeRequested := false
	ui.Row(c).Height(38).FillWidth().Shrink(0).Padding(0, 6).Gap(4).
		AlignItems(ui.Center).BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		closeRequested = iconButton(c.Key("close-preview"), "close-outline-regular", officialText(c, "关闭预览")).Clicked()
		displayPath := a.documentPreviewPathLabel(path)
		pathLabel := ui.Row(c).Grow(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Clip().Focusable().Label(path).Tooltip(displayPath)
		pathLabel.Children(func() {
			name := appText(c, filepath.Base(path)).FontSize(13).FixedLineHeight(20).MinWidth(0).
				SingleLine().TruncateMiddle().TextColor(c.Theme().Text)
			if folder := filepath.ToSlash(filepath.Dir(displayPath)); folder != "." {
				name.MaxWidthPercent(72)
				appText(c, folder).FontSize(12).FixedLineHeight(17).
					Grow(1).MinWidth(0).SingleLine().TruncateStart().TextColor(c.Theme().TextMuted)
			}
		})
		if path != "" {
			a.mountFileActionMenu(c, pathLabel, fileActionSource{Path: path, SessionID: a.sessionID, ProjectPath: a.project.Path})
			// Only a renderer that declares wrap:true exposes the toggle
			// (TextPreview.tsx:318-339): the plain-text and code bodies do, and
			// Markdown, HTML, image, PDF and Office do not.
			if documentPreviewShowsWrap(path) {
				wrap := ui.ButtonBase(c).Size(28, 28).Center().Radius(sessionPanelRowRadius).
					Label(officialText(c, "自动换行")).Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
				icon, tip := "wrap-fill-regular", "自动换行"
				if a.rightbarDocument().wrap {
					// The control shows the action it performs: wrapped lines offer
					// unwrapping (TextPreview.tsx:321-337).
					icon, tip = "nowrap-fill-regular", "取消换行"
					wrap = wrap.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
				}
				wrap = wrap.Tooltip(officialText(c, tip))
				if wrap.Hovered() {
					wrap = wrap.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
				}
				wrap.Children(func() { glyph(c, icon, 15) })
				if wrap.Clicked() {
					a.rightbarDocument().wrap = !a.rightbarDocument().wrap
					c.Invalidate()
				}
			}
			reload := iconButton(c, "refresh-outline-regular", officialText(c, "重新读取文件"))
			if reload.Clicked() {
				// A reload is also the second attempt for an image whose decode
				// failed (ImageBody.tsx:95-101 has no retry of its own).
				if file := a.rightbarDocument().file; file != "" {
					delete(a.images, file)
					delete(a.imageErrors, file)
				}
				a.rightbarDocument().closeHTML()
				a.rightbarDocument().file = ""
				a.rightbarDocument().err = nil
				a.rightbarDocument().text = ""
				c.Invalidate()
			}
			a.fileHeaderOpenAction(c, fileActionSource{Path: path, SessionID: a.sessionID, ProjectPath: a.project.Path})
		}
		a.sidebarFilesPreviewToggle(c)
	})
	return closeRequested
}

// documentPreviewShowsWrap reports whether the renderer chosen for a path
// consumes the wrap preference. Only the plain-text and code bodies register
// wrap:true; the Markdown body is wrap:false, and binary/unsupported files draw
// no body at all (documentpreview text/index.ts, markdown/index.ts,
// TextPreview.tsx:318-339).
func documentPreviewShowsWrap(path string) bool {
	suffix := documentPreviewSuffix(path)
	if documentPreviewBinarySuffixes[suffix] || documentOfficeSuffixes[suffix] {
		return false
	}
	if documentPreviewImageSuffixes[suffix] || documentPreviewIsHTML(path) {
		return false
	}
	return suffix != ".md" && suffix != ".markdown"
}

// documentPreviewPathLabel is the header's path text: the path relative to the
// workspace when the file is inside it, the absolute path otherwise.
func (a *desktop) documentPreviewPathLabel(path string) string {
	if path == "" {
		return ""
	}
	if a.project.Path != "" {
		if rel, err := filepath.Rel(a.project.Path, path); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(path)
}

// documentPreviewSync loads the file the files tab has open, dropping a late
// answer once another file was selected (the official preview's request epoch,
// README.zh.md:41).
func (a *desktop) documentPreviewSync(path string) {
	state := a.rightbarDocument()
	if tab := a.rightbarCurrentTab(); tab != nil && tab.kind == "text" {
		tab.resource = path
	}
	if state.session != a.sessionID {
		state.closeHTML()
		*state = documentPreviewState{session: a.sessionID, wrap: true}
	}
	if state.file == path {
		return
	}
	state.closeHTML()
	state.file = path
	state.markdown = nil
	state.revealLine, state.revealReady = 0, false
	state.image.scroll, state.image.panning = ui.ScrollState{}, false
	state.text, state.err, state.binary, state.loading = "", nil, false, false
	state.officePDF, state.officeSource = "", ""
	state.officeConverting, state.officeErr = false, nil
	if path == "" {
		return
	}
	if documentPreviewIsHTML(path) {
		// Complete Host bytes and dependency reads begin only when mounted.
		state.revision++
		return
	}
	if documentOfficeSuffixes[documentPreviewSuffix(path)] {
		// Office conversion is started only when its body is mounted, keeping the
		// files list from launching work for a preview that is never opened.
		state.revision++
		return
	}
	if documentPreviewBinarySuffixes[documentPreviewSuffix(path)] {
		// No read starts for a container suffix with no renderer (README.zh.md:36).
		state.binary = true
		return
	}
	if documentPreviewImageSuffixes[documentPreviewSuffix(path)] {
		// Image bytes are decoded by requestImage; they are not UTF-8 preview
		// text and must bypass readNativeWorkspace's text validation.
		state.revision++
		state.loading = false
		return
	}
	state.revision++
	revision := state.revision
	state.loading = true
	project := a.project.Path
	apply := func(contents nativeWorkspaceContents) {
		if state.revision != revision || state.file != path {
			return
		}
		state.text, state.err, state.loading = contents.text, contents.err, false
	}
	rel, err := filepath.Rel(project, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		// A path outside the workspace comes from a message-linked file. Keep
		// its disk read off the UI thread, just like workspace reads below.
		read := func() nativeWorkspaceContents {
			text, err := readNativeWorkspaceExternalFile(path)
			return nativeWorkspaceContents{text: text, err: err}
		}
		if a.window == nil {
			apply(read())
			return
		}
		go func() {
			contents := read()
			a.updateRightbarUI(func() { apply(contents) })
		}()
		return
	}
	dir, name := filepath.Dir(rel), filepath.Base(rel)
	win := a.window
	if win == nil {
		apply(readNativeWorkspace(project, dir, name))
		return
	}
	go func() {
		contents := readNativeWorkspace(project, dir, name)
		a.updateRightbarUI(func() { apply(contents) })
	}()
}

// documentPreviewSuffix is the lowercase extension used to pick the renderer.
func documentPreviewSuffix(path string) string {
	return strings.ToLower(filepath.Ext(path))
}

// Options caches images by their original URL. Give each document its own
// cache and resolve relative targets from the document's directory.
func (a *desktop) newDocumentMarkdown(path string) *markdown.Options {
	dir := filepath.Dir(path)
	resolve := func(dest string) string {
		name, line, ok := markdownFileLocation(dest)
		if !ok || filepath.IsAbs(name) {
			return dest
		}
		return codeFileLink(filepath.Join(dir, name), line)
	}
	return &markdown.Options{
		LoadImage: markdown.FileImages(dir),
		OnLink:    func(dest string) { a.openMarkdownLink(resolve(dest)) },
		LinkTarget: func(c *ui.Context, link ui.Element, dest string) {
			a.markdownLinkTarget(c, link, resolve(dest))
		},
	}
}

func documentPreviewMarkdown(a *desktop, c *ui.Context) {
	state := a.rightbarDocument()
	if state.markdown == nil {
		state.markdown = a.newDocumentMarkdown(state.file)
	}
	opts, shared := state.markdown, a.markdownStyle()
	opts.Theme, opts.CodeBlock, opts.LanguageNamed = shared.Theme, shared.CodeBlock, shared.LanguageNamed
	opts.LinkIcon, opts.CodeLink = shared.LinkIcon, shared.CodeLink
	opts.Anchor, opts.AnchorVersion, opts.AnchorBlock = "", 0, nil
	if state.revealLine > 0 {
		opts.Anchor = "L" + strconv.Itoa(state.revealLine)
		opts.AnchorVersion = state.revealVersion
		opts.AnchorBlock = documentPreviewLineBlock
	}
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().TrackScroll(&state.scroll).Children(func() {
		ui.Column(c).FillWidth().Padding(12).Children(func() {
			markdown.View(c, state.text, opts)
		})
	})
}

// documentPreviewRevealLine is called after the destination tab is selected.
// Sync first: selecting a file in a new session initializes its per-tab state.
func (a *desktop) documentPreviewRevealLine(path string, line int) {
	if line < 1 {
		return
	}
	a.documentPreviewSync(path)
	state := a.rightbarDocument()
	state.revealLine = line
	state.revealReady = false
	state.revealVersion++
}

func documentPreviewLineByte(source string, line int) int {
	at := 0
	for line > 1 {
		next := strings.IndexByte(source[at:], '\n')
		if next < 0 {
			return len(source)
		}
		at += next + 1
		line--
	}
	return at
}

func documentPreviewLineBlock(document *parser.Document, anchor string) int {
	line, err := strconv.Atoi(strings.TrimPrefix(anchor, "L"))
	if err != nil || line < 1 {
		return -1
	}
	at := documentPreviewLineByte(document.Source(), line)
	best := -1
	for i := 1; i < document.Len(); i++ {
		block := document.Block(i)
		if block.Start > at {
			if best < 0 {
				return i
			}
			break
		}
		if at < block.End || best < 0 || document.Block(best).End <= at {
			best = i
		}
	}
	return best
}

// documentPreviewText is the plain-text and code body: the shared code font on
// the pane's own background, with the header's wrap preference (CodeBody).
func documentPreviewText(a *desktop, c *ui.Context) {
	fonts := a.chatFonts()
	state := a.rightbarDocument()
	if state.revealReady {
		// Apply on the next build, after the first layout has established the
		// actual scroll extent. A ScrollTo during first paint clamps to zero.
		state.scroll.X, state.scroll.Y = 0, state.revealY
		state.revealLine, state.revealReady = 0, false
	}
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().TrackScroll(&state.scroll).Children(func() {
		text := appText(c, state.text).Font(fonts.codeFamily).
			FontSize(fonts.codeSize).FillWidth().Padding(12).LineHeight(1.5)
		if state.wrap {
			text = text.Wrap()
		}
		if state.revealLine > 0 {
			text.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
				if bounds.W <= 24 {
					c.Invalidate()
					return
				}
				width := float32(0)
				if state.wrap {
					width = bounds.W - 24
				}
				offset := documentPreviewLineByte(state.text, state.revealLine)
				layout := ui.ShapeText(state.text, ui.Font{Family: fonts.codeFamily, Size: fonts.codeSize, LineHeight: 1.5}, width)
				caret := layout.CaretAt(ui.TextCaretPosition{Index: len(utf16.Encode([]rune(state.text[:offset]))), Affinity: ui.TextDownstream})
				state.revealY, state.revealReady = caret.Y, true
				c.Invalidate()
			})
		}
	})
}

// documentPreviewImage renders an image file with the official 12px inset and
// rounded corners (README.zh.md:66). A failed decode ends the loading state with
// the official unsupported-image line instead of staying on 「文档渲染中...」
// (ImageBody.tsx:95-101, 175-176).
func documentPreviewImage(a *desktop, c *ui.Context, path string) {
	a.requestImage(path)
	image := a.images[path]
	if image == nil {
		if a.imageErrors[path] != "" {
			documentPreviewImageFailure(a, c)
			return
		}
		a.rightbarNote(c, officialText(c, "文档渲染中..."))
		return
	}
	width, height := ui.ImageSize(image)
	if width <= 0 || height <= 0 {
		documentPreviewImageFailure(a, c)
		return
	}
	a.documentImageViewport(c, path, image, &a.rightbarDocument().image)
}

// documentPreviewImageFailure is the image renderer's failed state: the
// official 「无法显示这张图片」 line (ImageBody.tsx:101, 175-176). The header's
// reload is the retry.
func documentPreviewImageFailure(a *desktop, c *ui.Context) {
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Center().Gap(8).Padding(24).Children(func() {
		glyph(c, "warning-outline-regular", 24).TextColor(c.Theme().Warning)
		appText(c, officialText(c, "无法显示这张图片")).FontSize(13).
			FixedLineHeight(20).TextAlign(ui.Center).TextColor(c.Theme().TextMuted)
	})
}

// documentPreviewUnsupported is the official notice for a container suffix with
// no renderer. It keeps the selected file's type icon and offers the OS opener.
func documentPreviewUnsupported(a *desktop, c *ui.Context) {
	state := a.rightbarDocument()
	message, canOpen := documentPreviewFallbackFor(state.file, state.officeErr)
	english := "This format can't be previewed yet"
	if errors.Is(state.officeErr, errOfficeSofficeNotFound) {
		english = "LibreOffice not found. Office preview is unavailable."
	}
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Center().Gap(8).Padding(24).Children(func() {
		fileTypeImage(c, classifyFileType(state.file), 24).TextColor(c.Theme().TextMuted)
		appText(c, localizedText(c, message, english)).FontSize(13).
			FixedLineHeight(20).TextColor(c.Theme().TextMuted)
		if canOpen {
			documentPreviewOpenSystemButton(a, c)
		}
	})
}

// documentPreviewFailure shows the concise fallback reason and retry action; the
// OS opener is independent of the retry and is invoked synchronously on click.
func documentPreviewFailure(a *desktop, c *ui.Context) {
	state := a.rightbarDocument()
	message, canOpen := documentPreviewFallbackFor(state.file, state.err)
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Center().Gap(8).Padding(24).Children(func() {
		glyph(c, "warning-outline-regular", 24).TextColor(c.Theme().Warning)
		appText(c, localizedText(c, message, "Preview failed")).FontSize(13).FixedLineHeight(20).
			TextAlign(ui.Center).MaxWidth(320).TextColor(c.Theme().TextMuted).Wrap()
		if canOpen {
			documentPreviewOpenSystemButton(a, c)
		}
		if ui.Button(c, officialText(c, "重试")).Height(28).Padding(0, 12).Clicked() {
			state.file = ""
			state.err = nil
			c.Invalidate()
		}
	})
}

// documentPreviewFallbackFor is the content-independent fallback policy used by
// the view and tests. Supported renderers don't get the system-open action unless
// their text read failed; binary containers, oversize and non-text inputs do.
func documentPreviewFallbackFor(path string, err error) (message string, canOpenWithSystem bool) {
	if documentOfficeSuffixes[documentPreviewSuffix(path)] {
		if errors.Is(err, errOfficeSofficeNotFound) {
			return "未找到 LibreOffice，Office 预览不可用", true
		}
		return "该格式文件暂时无法预览", true
	}
	if documentPreviewBinarySuffixes[documentPreviewSuffix(path)] {
		return "该格式文件暂时无法预览", true
	}
	switch {
	case err == nil:
		return "", false
	case errors.Is(err, errNativeWorkspacePreviewTooLarge):
		return "单页内容超过 256 KiB 上限，无法读取", true
	case errors.Is(err, errNativeWorkspacePreviewNotText):
		return "该格式文件暂时无法预览", true
	default:
		return "读取失败", true
	}
}

func documentPreviewOpenSystemButton(a *desktop, c *ui.Context) {
	label := localizedText(c, "用系统应用打开", "Open with system app")
	if ui.Button(c, label).Height(28).Padding(0, 12).Clicked() {
		if err := openExternalPath(a.rightbarDocument().file); err != nil {
			a.notice = localizedText(c, "打开失败", "Failed to open file")
		}
	}
}

// init registers the document-preview tab type with the official identity, claim
// band and basename title (definition.ts:20-46).
func init() {
	registerRightbarTab(rightbarTabDefinition{
		Kind:     "text",
		ID:       "@deepseek-ai/dsh-client-ui-sidebar-documentpreview",
		Title:    "文档预览",
		Order:    40,
		Priority: "fallback",
		RetainText: func(a *desktop, c *ui.Context) string {
			if title := documentPreviewTitle(a); title != "" {
				return title
			}
			return rightbarCopy(c, "文档预览", "Document preview")
		},
		Body: documentPreviewBody,
	})
}
