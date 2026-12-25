package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/ui/contextmenus"
)

// The session header's more-actions menu is composed from the registry, not a
// built-in list: the official client's items are registered through
// `ctx.contextMenus` by separate plugins (session-log-export registers
// 复制会话为 Markdown / 下载 Session 日志 / 反馈, ui-open-in-app registers the
// 在应用中打开 submenu). We register the same contributions here so the shell
// only iterates what plugins published.
func (a *desktop) ensureContextMenus() {
	if a.contextMenus != nil {
		return
	}
	registry := contextmenus.New()
	a.contextMenus = registry
	a.ensureBridge()
	exportAvailable := false
	if a.bridge != nil && a.bridge.Export != nil {
		_, unavailable := a.bridge.Export.(unavailableBridge)
		exportAvailable = !unavailable
	}
	_, _ = registry.Register(contextmenus.Menu{Scope: contextmenus.ScopeSession, Items: []contextmenus.Item{
		{ID: "copy-markdown", Label: officialTextForLocale("复制会话为 Markdown"), IconKey: "copy", Disabled: !exportAvailable,
			Run: func(contextmenus.Session) { a.runSessionMenuAction("copy-markdown") }},
		{ID: "download-log", Label: officialTextForLocale("下载 Session 日志"), IconKey: "download", Disabled: !exportAvailable,
			Run: func(contextmenus.Session) { a.runSessionMenuAction("download-log") }},
	}})
	// Only register the permanent fallback. The submenu reads the file
	// header's live catalog on demand, without rebuilding this registry.
	submenu := []contextmenus.Item{{ID: "reveal-folder", Label: officialTextForLocale("在文件夹中显示"),
		Run: func(contextmenus.Session) { a.runSessionMenuAction("reveal-folder") }}}
	_, _ = registry.Register(contextmenus.Menu{Scope: contextmenus.ScopeSession, Items: []contextmenus.Item{
		{ID: "open-in-app", Label: officialTextForLocale("在应用中打开"), IconKey: "right-up-outline-regular", Submenu: submenu},
		{ID: "feedback", Label: officialTextForLocale("反馈"), IconKey: "paper-plane", SeparatorBefore: true,
			Run: func(contextmenus.Session) { a.runSessionMenuAction("feedback") }},
	}})
}

// officialTextForLocale resolves copy without a render context; the fallback is
// the Chinese source string, matching the dictionaries used elsewhere.
func officialTextForLocale(zh string) string { return zh }

// conversationMoreActions renders the session header's trailing more button and
// the popover built from the registry.
func (a *desktop) conversationMoreActions(c *ui.Context) {
	button := iconButton(c, "ellipsis-outline-medium", "更多操作")
	if button.Clicked() {
		a.moreMenuOpen = !a.moreMenuOpen
		a.moreSubmenu = ""
	}
	ui.PopoverBase(c, button, &a.moreMenuOpen, func(panel ui.Element) {
		a.ensureContextMenus()
		panel.Column().Width(220).Padding(6).Gap(2).Radius(12).
			Background(a.adaptiveSurface(c, "#28282b")).Border(.5, c.Theme().Border).Children(func() {
			items := a.contextMenus.Items(contextmenus.ScopeSession)
			if len(items) == 0 {
				return
			}
			visible := items
			if a.moreSubmenu != "" {
				for _, item := range items {
					if item.ID == a.moreSubmenu {
						visible = item.Submenu
						if item.ID == "open-in-app" {
							visible = a.sessionDirectoryItems(c, visible)
						}
						break
					}
				}
			}
			for _, item := range visible {
				item := item
				if item.SeparatorBefore && a.moreSubmenu == "" {
					ui.Box(c).Height(1).FillWidth().Margin(4, 8).Background(c.Theme().Border)
				}
				row := ui.ButtonBase(c).Row().FillWidth().Height(32).Padding(0, 8).Gap(8).Radius(8).
					AlignItems(ui.Center).Label(item.Label).Cursor(ui.CursorPointer)
				labelColor := c.Theme().Text
				if item.Disabled {
					row.Disabled(true)
					labelColor = c.Theme().TextMuted
				}
				if row.Hovered() && !item.Disabled {
					row.Background(c.Theme().SurfaceHover)
				}
				row.Children(func() {
					if item.Icon != nil {
						ui.Image(c, item.Icon).Size(14, 14).Fit(ui.Contain)
					} else if item.IconKey != "" {
						glyph(c, item.IconKey, 14).TextColor(c.Theme().TextMuted)
					}
					appText(c, item.Label).FontSize(13).FixedLineHeight(20).TextColor(labelColor).Grow(1).MinWidth(0)
					if len(item.Submenu) > 0 {
						glyph(c, "chevron-right-outline-regular", 12).TextColor(c.Theme().TextMuted)
					}
				})
				if row.Clicked() {
					switch {
					case len(item.Submenu) > 0:
						if item.ID == "open-in-app" {
							a.retryDirectoryDiscovery()
						}
						a.moreSubmenu = item.ID
						c.Invalidate()
					case item.Run != nil:
						a.moreMenuOpen = false
						item.Run(nil)
					}
				}
			}
		})
	})
}

// A fresh gesture retries failures. Rendering a pending or failed answer never
// issues another request, even when icons complete on different frames.
func (a *desktop) retryDirectoryDiscovery() {
	if state := a.fileActions.directories; state != nil && state.ready && state.apps == nil {
		state.ready = false
	}
	for id, icon := range a.openAppIcons {
		if icon == nil {
			delete(a.openAppIcons, id)
		}
	}
}

func (a *desktop) sessionDirectoryItems(c *ui.Context, fallback []contextmenus.Item) []contextmenus.Item {
	state := a.fileHeaderDirectoryApplications()
	if state.pending {
		return append(fallback, contextmenus.Item{ID: "loading-apps", Label: localizedText(c, "正在查找应用…", "Finding applications…"), Disabled: true})
	}
	for _, app := range state.apps {
		a.loadOpenAppIcon(app.ID)
		fallback = append(fallback, contextmenus.Item{
			ID: "open:" + app.ID, Label: app.Label, Icon: a.openAppIcons[app.ID], IconKey: "right-up-outline-regular",
			Disabled: state.busy,
			Run: func(contextmenus.Session) {
				source := fileActionSource{Path: a.project.Path, DirectoryTarget: true, SessionID: a.sessionID, ProjectPath: a.project.Path}
				a.fileLaunchDirectory(source, app, state, officialTextForLocale("打开失败，请重试"), true)
			},
		})
	}
	return fallback
}

func (a *desktop) loadOpenAppIcon(id string) {
	if _, cached := a.openAppIcons[id]; cached || id == "" || a.openAppIconLoading[id] || a.bridge == nil || a.bridge.OpenIn == nil {
		return
	}
	opener, win, parent := a.bridge.OpenIn, a.window, a.appContext()
	if win == nil || win.IsDestroyed() || parent.Err() != nil {
		return
	}
	if a.openAppIconLoading == nil {
		a.openAppIconLoading = make(map[string]bool)
	}
	a.openAppIconLoading[id] = true
	go func() {
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		icon, err := opener.Icon(ctx, id)
		cancel()
		if parent.Err() != nil || win.IsDestroyed() {
			return
		}
		a.updateRuntimeUI(func() {
			delete(a.openAppIconLoading, id)
			if parent.Err() != nil || a.window != win || win.IsDestroyed() {
				return
			}
			if a.openAppIcons == nil {
				a.openAppIcons = make(map[string]ui.ImageSource)
			}
			if err != nil {
				icon = nil
			}
			a.openAppIcons[id] = icon
		})
	}()
}

// runSessionMenuAction dispatches one registered action through the bridge
// interfaces. A capability the bridging layer has not connected yet reports
// ErrBridgeNotConnected; the UI never pretends the action ran.
func (a *desktop) runSessionMenuAction(id string) {
	a.ensureBridge()
	ctx := a.ctx
	switch id {
	case "copy-markdown":
		a.copySessionMarkdown()
	case "download-log":
		a.downloadSessionLog(ctx)
	case "feedback":
		// The session-targeted feedback dialog is shared with the /feedback
		// command (conversation feedback owns the one dialog).
		a.openSessionFeedback()
	case "reveal-folder":
		if err := mygo.Shell.OpenPath(a.project.Path); err != nil {
			a.notice = err.Error()
		}
	}
}

// downloadSessionLog follows the official desktop download controller: HEAD for
// the filename, stream the ZIP into a staging file, then hand it to the system
// save dialog. The staging file keeps large archives out of memory; the dialog
// owns the final path.
func (a *desktop) downloadSessionLog(ctx context.Context) {
	a.ensureBridge()
	if a.bridge == nil {
		a.notice = "下载 Session 日志：桥接层尚未接入"
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	sessionID := a.sessionID
	if sessionID == "" {
		a.notice = "下载 Session 日志失败：尚未打开会话"
		return
	}
	if a.window == nil {
		return
	}
	exporter := a.bridge.Export
	a.notice = "正在准备 Session 日志…"
	go func() {
		downloadCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		filename, err := exporter.HeadLog(downloadCtx, sessionID)
		if err != nil {
			a.window.Update(func() {
				if errors.Is(err, ErrBridgeNotConnected) {
					a.notice = "下载 Session 日志：桥接层尚未接入"
					return
				}
				a.notice = "下载 Session 日志失败：" + err.Error()
			})
			return
		}
		a.window.Update(func() { a.notice = "正在下载 Session 日志…" })
		dir := filepath.Join(a.stateDir, "exports")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			a.window.Update(func() { a.notice = "保存 Session 日志失败：" + err.Error() })
			return
		}
		name := filepath.Base(filename)
		if name == "." || name == string(filepath.Separator) || name == "" {
			name = "dsh-session-export.zip"
		}
		staged, err := os.CreateTemp(dir, "session-export-*.zip")
		if err != nil {
			a.window.Update(func() { a.notice = "保存 Session 日志失败：" + err.Error() })
			return
		}
		stagedPath := staged.Name()
		_, downloadErr := exporter.DownloadLogTo(downloadCtx, sessionID, staged)
		closeErr := staged.Close()
		if downloadErr == nil {
			downloadErr = closeErr
		}
		if downloadErr != nil {
			removeStagedSessionExport(stagedPath, "")
			a.window.Update(func() { a.notice = "下载 Session 日志失败：" + downloadErr.Error() })
			return
		}
		saved, saveErr := mygo.Dialog.Save(mygo.SaveDialogOptions{DefaultPath: name})
		if saveErr == nil && saved != "" {
			saveErr = saveExportAtomically(stagedPath, saved, io.Copy, replaceOfficialShortcutFile)
		}
		preservedPath := saved
		if saveErr != nil {
			preservedPath = ""
		}
		removeStagedSessionExport(stagedPath, preservedPath)
		a.window.Update(func() {
			switch {
			case saveErr != nil:
				a.notice = "保存 Session 日志失败：" + saveErr.Error()
			case saved == "":
				a.notice = "已取消保存 Session 日志"
			default:
				a.notice = "Session 日志已保存：" + saved
			}
		})
	}()
}

// saveExportAtomically copies an already-complete export beside its
// destination, then replaces the chosen path only after the copy is flushed and
// closed. A failed copy or replacement leaves the user's previous file intact.
func saveExportAtomically(source, destination string, copyContents func(io.Writer, io.Reader) (int64, error), replace func(string, string) error) error {
	sourceInfo, err := os.Stat(source)
	if err != nil {
		return fmt.Errorf("检查导出源文件：%w", err)
	}
	if destinationInfo, statErr := os.Stat(destination); statErr == nil && os.SameFile(sourceInfo, destinationInfo) {
		return nil
	}
	sourceFile, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("打开导出源文件：%w", err)
	}
	defer sourceFile.Close()

	temporary, err := os.CreateTemp(filepath.Dir(destination), ".dsh-export-*.tmp")
	if err != nil {
		return fmt.Errorf("创建目标临时文件：%w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)

	if err := preserveExportDestinationDACL(temporaryPath, destination); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("保留目标文件访问权限：%w", err)
	}
	if _, err := copyContents(temporary, sourceFile); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("写入目标临时文件：%w", err)
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("刷新目标临时文件：%w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("关闭目标临时文件：%w", err)
	}
	if err := replace(temporaryPath, destination); err != nil {
		return fmt.Errorf("替换目标文件：%w", err)
	}
	return nil
}

// removeStagedSessionExport removes the private download after the save dialog
// unless the user chose that exact filesystem object as the destination. The
// app-level copy permits a same-file destination, so deleting it would erase
// the successful save.
func removeStagedSessionExport(stagedPath, savedPath string) {
	if stagedPath == "" {
		return
	}
	if savedPath != "" {
		staged, stagedErr := os.Stat(stagedPath)
		saved, savedErr := os.Stat(savedPath)
		if stagedErr == nil && savedErr == nil && os.SameFile(staged, saved) {
			return
		}
	}
	_ = os.Remove(stagedPath)
}

// saveExportFile writes one export next to the state directory, keeping the
// suggested name and refusing path separators from the bridge.
func (a *desktop) saveExportFile(filename string, content []byte) (string, error) {
	name := filepath.Base(filename)
	if name == "." || name == string(filepath.Separator) || name == "" {
		name = "dsh-session-export.zip"
	}
	dir := filepath.Join(a.stateDir, "exports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(dir, name)
	if err := os.WriteFile(target, content, 0o644); err != nil {
		return "", err
	}
	return target, nil
}
