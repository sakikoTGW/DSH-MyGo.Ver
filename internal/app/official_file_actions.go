package app

// 官方：packages/client/ui-file-actions/src/client/context-menus.tsx:18-108 ——
// 原始文件动作的文件菜单与图片菜单：复制图片、下载、另存为，以及完成/失败反馈。
// 官方：packages/client/ui-file-actions/src/client/files.ts:11-96 —— exportName
// 与 BrowserFileActions 的保存语义（浏览器下载只是请求，桌面端返回真实路径）。
// 官方：packages/client/ui-file-actions/src/client/locales.ts:2-36 —— 文案。
// 官方：packages/util/file-drag/src/index.ts:49-89 —— resolveDragFileName：导出名
// 的清洗、保留后缀与 255 字节截断。
//
// 文件表面通过 mountFileActionMenu 挂载原生右键菜单；动作仍由原始文件字节、
// MyGo 剪贴板与保存对话框完成。

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// fileActionText resolves one string in the fileActions dictionary
// (locales.ts:2-36).
func fileActionText(c *ui.Context, text string) string {
	return officialTextFrom(c, "@deepseek-ai/dsh-client-ui-file-actions", text)
}

// fileActionSource is FileActionSource (types.ts:8-16) reduced to a local
// source path and the menu surface's image identity.
type fileActionSource struct {
	// Path is absolute, or relative to the current workspace. URL inputs are
	// retained as URLs rather than joined to the workspace.
	Path                       string
	URL, Name, OutputExtension string
	// A non-nil Bytes value includes an intentionally empty original file.
	Bytes           []byte
	Blob            func(context.Context, string) (fileSourceBytes, error)
	ResourceAddress string
	ResolveResource func(context.Context, string) (fileAuthorizedResource, error)
	Size            *int64
	SHA256          string
	lifetime        context.Context
	// MediaType is the source MIME, empty when unknown.
	MediaType string
	// ImageTarget selects the image surface's menu even when MIME is unknown.
	ImageTarget bool
	// DirectoryTarget selects the directory contribution instead of byte actions.
	DirectoryTarget bool
	// SessionID and ProjectPath capture the draft and dock owning this surface.
	SessionID, ProjectPath string
}

// fileActionItem is one registered menu entry (context-menus.tsx:68-81).
type fileActionItem struct {
	ID              string
	Label           string
	IconKey         string
	FailureLabel    string
	SeparatorBefore bool
	Disabled        bool
}

// fileActionName is context-menus.tsx:64's basename, on either separator.
func fileActionName(path string) string {
	if index := strings.LastIndexAny(path, `/\`); index >= 0 {
		return path[index+1:]
	}
	return path
}

// fileActionExportName is resolveDragFileName without a MIME table: the
// supplied name's suffix survives, the platform-unsafe characters become `_`,
// leading and trailing dots and spaces go, Windows device names gain a
// leading `_`, and the name is cut to 255 bytes while keeping its extension.
func fileActionExportName(name string) string {
	if name == "" {
		name = "file"
	}
	var clean strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20, r == '<', r == '>', r == ':', r == '"', r == '/', r == '\\', r == '|', r == '?', r == '*':
			clean.WriteRune('_')
		default:
			clean.WriteRune(r)
		}
	}
	cleaned := strings.Trim(clean.String(), ". ")
	if cleaned == "" {
		cleaned = "file"
	}
	lowered := strings.ToLower(cleaned)
	for _, device := range [...]string{"con", "prn", "aux", "nul", "com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9", "lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9"} {
		if lowered == device || strings.HasPrefix(lowered, device+".") {
			cleaned = "_" + cleaned
			break
		}
	}
	dot := strings.LastIndexByte(cleaned, '.')
	base, tail := cleaned, ""
	if dot >= 0 {
		base, tail = cleaned[:dot], cleaned[dot:]
	}
	if len(tail) > 32 {
		tail = fileActionTruncateBytes(tail, 32)
	}
	return fileActionTruncateBytes(base, 255-len(tail)) + tail
}

// fileActionTruncateBytes cuts a string to at most max bytes without splitting
// a rune (resolveDragFileName's truncate).
func fileActionTruncateBytes(value string, max int) string {
	if len(value) <= max {
		return value
	}
	end := 0
	for index := range value {
		if index > max {
			break
		}
		end = index
	}
	if end == 0 {
		return ""
	}
	return value[:end]
}

// fileActionItems follows the file and image targets (context-menus.tsx:48-107).
// An image target always offers copy and download; a file target offers them
// only for image MIME. Save as is available on the native adapter. File-target
// operations require metadata; image-target operations report read failures when run.
func (a *desktop) fileActionItems(c *ui.Context, source fileActionSource, available bool) []fileActionItem {
	if source.DirectoryTarget {
		return nil
	}
	if source.ImageTarget {
		// Image menus report a failed original read when invoked, as the official image contribution does.
		available = true
	}
	image := source.ImageTarget || strings.HasPrefix(source.MediaType, "image/")
	items := make([]fileActionItem, 0, 3)
	if image {
		items = append(items, fileActionItem{
			ID: "copyImage", Label: fileActionText(c, "复制图片"), IconKey: "copy-outline-regular",
			FailureLabel:    fileActionText(c, "无法复制，请检查内容是否可用后重试"),
			SeparatorBefore: !source.ImageTarget, Disabled: !available,
		})
	}
	if image || !a.fileActionsCanSaveAs() {
		items = append(items, fileActionItem{
			ID: "download", Label: fileActionText(c, "下载"), IconKey: "download-outline-regular",
			FailureLabel: fileActionText(c, "无法保存文件，请检查源文件和目标位置后重试"),
			Disabled:     !available,
		})
	}
	if a.fileActionsCanSaveAs() {
		items = append(items, fileActionItem{
			ID: "saveAs", Label: fileActionText(c, "另存为…"), IconKey: "save-outline-regular",
			FailureLabel: fileActionText(c, "无法保存文件，请检查源文件和目标位置后重试"),
			Disabled:     !available,
		})
	}
	return items
}

// mountFileActionMenu connects a file surface to the original-file actions.
// The source is resolved when the menu opens and again when an action runs.
func (a *desktop) mountFileActionMenu(c *ui.Context, target ui.Element, source fileActionSource) {
	if source.SessionID == "" {
		source.SessionID = a.sessionID
	}
	if source.ProjectPath == "" {
		source.ProjectPath = a.project.Path
	}
	source = a.fileSourceSurface(target, source)
	if !fileActionHasOriginal(source) {
		source.Path = a.fileActionAbsolute(source)
	}
	if source.MediaType == "" {
		source.MediaType = mime.TypeByExtension(strings.ToLower(filepath.Ext(source.Path)))
	}
	waitUntil := ui.Local(target, "file-menu-first-answer", func() time.Time { return time.Time{} })
	if !source.ImageTarget {
		switch {
		case !fileActionHasOriginal(source) && source.Path != "":
			a.mountLocalFileDrag(c, target, source)
		case a.stateDir != "" && fileActionHasOriginal(source) && !shelfWebLink(source):
			a.mountOriginalFileDrag(c, target, source)
		case a.stateDir != "":
			a.shelfFileSource(target, source)
		}
	}
	pluginMenus := ui.Local(target, "plugin-file-menu", func() nativeFileMenuOccurrence { return nativeFileMenuOccurrence{} })
	menuBuilt := false
	target.ContextMenu(func(m *ui.Menu) {
		menuBuilt = true
		if m.Opened() {
			_ = pluginMenus.Close()
			*pluginMenus = *a.beginNativeFileMenu(source)
			pluginMenus.deadline = c.Now().Add(300 * time.Millisecond)
		}
		if a.renderNativeFileMenu(c, m, pluginMenus) {
			return
		}
		_, available := a.fileActionPath(source)
		if available && !source.DirectoryTarget && !source.ImageTarget {
			state := a.fileMenuApplicationState(source.Path)
			if m.Opened() {
				*waitUntil = time.Time{}
				if !state.cachedReady {
					*waitUntil = c.Now().Add(300 * time.Millisecond)
				}
				a.refreshFileMenuApplication(source.Path)
			}
			if state.pending && !state.cachedReady && c.Now().Before(*waitUntil) && m.Defer() {
				c.After(waitUntil.Sub(c.Now()))
				return
			}
		}
		actionAvailable := available || fileActionHasOriginal(source)
		for index, item := range a.fileMenuItems(c, source, actionAvailable) {
			if index > 0 && item.SeparatorBefore {
				m.Separator()
			}
			if m.Item(item.Label).ID(item.ID).Disabled(item.Disabled).Chosen() && !item.Disabled {
				a.fileActions.saved = nil
				if !a.runFileMenuAction(c, source, item.ID) {
					a.runFileAction(c, source, item.ID)
				}
				c.Invalidate()
			}
		}
		a.shelfFileMenu(c, m, source, actionAvailable)
	})
	if !menuBuilt && !c.HasOpenPopover() {
		_ = pluginMenus.Close()
	}
}

// fileActionsCanSaveAs is BrowserFileActions.canSaveAs (files.ts:18-22): the
// native adapter has a save dialog, so Save as is always offered.
func (a *desktop) fileActionsCanSaveAs() bool { return true }

// fileActionAbsolute captures a Host path even when its source is unavailable.
func (a *desktop) fileActionAbsolute(source fileActionSource) string {
	if fileActionHasOriginal(source) || source.Path == "" {
		return ""
	}
	path := filepath.FromSlash(source.Path)
	if !filepath.IsAbs(path) {
		root := source.ProjectPath
		if root == "" {
			root = a.project.Path
		}
		if root == "" {
			return ""
		}
		path = filepath.Join(root, path)
	}
	return filepath.Clean(path)
}

// fileActionPath verifies the captured file or directory when the action runs.
func (a *desktop) fileActionPath(source fileActionSource) (string, bool) {
	path := a.fileActionAbsolute(source)
	if path == "" {
		return "", false
	}
	if info, err := os.Stat(path); err != nil || info.IsDir() != source.DirectoryTarget {
		return "", false
	}
	return path, true
}

// runFileAction performs one menu item (context-menus.tsx:26-47). Download
// copies the original bytes into the user's Downloads folder, Save as asks for
// a destination (files.ts:52-63 without a desktop bridge), and Copy image puts
// the PNG on the clipboard (files.ts:65-89).
func (a *desktop) runFileAction(c *ui.Context, source fileActionSource, id string) {
	a.fileActions.saved = nil
	if fileActionHasOriginal(source) {
		a.runOriginalFileAction(c, source, id)
		return
	}
	path, ok := a.fileActionPath(source)
	failure := "无法保存文件，请检查源文件和目标位置后重试"
	if id == "copyImage" {
		failure = "无法复制，请检查内容是否可用后重试"
	}
	if !ok || source.DirectoryTarget {
		a.notice = fileActionText(c, failure)
		return
	}
	switch id {
	case "copyImage":
		data, err := os.ReadFile(path)
		if err == nil {
			data, err = fileActionClipboardPNG(data)
		}
		if err == nil {
			err = mygo.Clipboard.WriteImage(data)
		}
		if err != nil {
			a.notice = fileActionText(c, failure)
			return
		}
		a.notice = fileActionText(c, "已复制")
	case "download":
		directory, err := a.fileActionDownloadsDir()
		if err != nil {
			a.notice = fileActionText(c, failure)
			return
		}
		saved, err := fileActionDownload(path, directory, fileActionExportName(fileActionName(source.Path)))
		if err != nil {
			a.notice = fileActionText(c, failure)
			return
		}
		a.fileActionSaved(c, saved, "下载完成")
	case "saveAs":
		name := fileActionExportName(fileActionName(source.Path))
		if directory, err := a.fileActionDownloadsDir(); err == nil && directory != "" {
			name = filepath.Join(directory, name)
		}
		saved, err := mygo.Dialog.Save(mygo.SaveDialogOptions{DefaultPath: name})
		if err != nil {
			a.notice = fileActionText(c, failure)
			return
		}
		if saved == "" {
			return
		}
		if err := saveExportAtomically(path, saved, io.Copy, replaceOfficialShortcutFile); err != nil {
			a.notice = fileActionText(c, failure)
			return
		}
		a.fileActionSaved(c, saved, "已保存")
	}
}

// fileActionDownloadsDir uses the platform Downloads location, never the process directory.
func (a *desktop) fileActionDownloadsDir() (string, error) {
	if a.fileActions.downloadsDir != nil {
		return a.fileActions.downloadsDir()
	}
	return fileActionSystemDownloadsDir()
}

// fileActionDownload reserves a numbered destination without replacing existing files.
func fileActionDownload(from, directory, name string) (string, error) {
	if directory == "" {
		return "", os.ErrNotExist
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return "", err
	}
	source, err := os.Open(from)
	if err != nil {
		return "", err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return "", err
	}
	extension := filepath.Ext(name)
	stem := strings.TrimSuffix(name, extension)
	for index := 0; ; index++ {
		candidate := name
		if index > 0 {
			suffix := fmt.Sprintf(" (%d)", index)
			candidate = fileActionTruncateBytes(stem, 255-len(extension)-len(suffix)) + suffix + extension
		}
		path := filepath.Join(directory, candidate)
		destination, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			// Windows can return access denied for an existing directory.
			// Skip any occupied name; OpenFile still reserves new names exclusively.
			if _, statErr := os.Lstat(path); statErr == nil {
				continue
			}
			return "", err
		}
		_, copyErr := io.Copy(destination, source)
		closeErr := destination.Close()
		if err := errors.Join(copyErr, closeErr); err != nil {
			return "", errors.Join(err, os.Remove(path))
		}
		return path, nil
	}
}

// fileActionClipboardPNG shares the preview's native decoding, EXIF orientation and SVG rasterization.
func fileActionClipboardPNG(data []byte) ([]byte, error) {
	source, err := ui.DecodeImage(data)
	if err != nil {
		return nil, err
	}
	var decoded *image.RGBA
	switch source := source.(type) {
	case *ui.Bitmap:
		decoded = source.RGBA()
	case *ui.SVG:
		width, height := source.Size()
		if width > 0 && height > 0 {
			decoded = source.Image(max(1, int(width)), max(1, int(height)), nil)
		}
	}
	if decoded == nil {
		return nil, errors.New("image pixels unavailable")
	}
	var output bytes.Buffer
	if err := png.Encode(&output, decoded); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

// fileActionCopyFile copies one file's bytes, keeping the source's mode.
func fileActionCopyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(from); err == nil {
		mode = info.Mode().Perm()
	}
	return os.WriteFile(to, data, mode)
}
