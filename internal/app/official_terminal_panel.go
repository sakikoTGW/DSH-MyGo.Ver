package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
	nativeterm "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

type terminalCaller interface {
	Call(context.Context, string, string, ...any) (json.RawMessage, error)
}
type terminalShell struct {
	Path string   `json:"path"`
	Name string   `json:"name"`
	Args []string `json:"args"`
}

type terminalPanelState struct {
	id, title, session, shellPath string
	shells                        []terminalShell
	shellMenu, starting, closed   bool
	created                       bool
	focus                         bool
	notice, phase, cwd            string
	exitCode                      *int
	writable                      bool
	revision                      uint64
	cancel                        context.CancelFunc
	client                        *dsh.Client
	view                          *nativeterm.Terminal
	conn                          *terminalConnection
	font                          nativeterm.Font
	theme                         nativeterm.Theme
	persist                       func()
	startDone                     <-chan struct{}
	closing, closeConfirmed       bool
}

func terminalCall(ctx context.Context, client terminalCaller, method string, out any, args ...any) error {
	if client == nil {
		return fmt.Errorf("终端服务尚未连接")
	}
	data, err := client.Call(ctx, "terminal", method, args...)
	if err != nil {
		return err
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

func terminalPanelBody(a *desktop, c *ui.Context) {
	tab := a.rightbarCurrentTab()
	if tab == nil {
		return
	}
	state := &tab.terminal
	if (state.phase == rightbarTerminalRecoveryPhase || state.phase == terminalReplacementPhase) && a.client != nil && a.window != nil && !state.starting {
		a.startTerminalRecord(tab)
	}
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Padding(rightbarTabBodyInset, 0, 0, 0).Children(func() {
		if state.id == "" {
			terminalPanelGuide(a, c, tab)
			return
		}
		status := ""
		switch state.phase {
		case "creating":
			status = officialText(c, "正在启动…")
		case "closing":
			status = rightbarCopy(c, "正在关闭…", "Closing…")
		case "connecting", "restoring":
			status = rightbarCopy(c, "正在连接…", "Connecting…")
		case "disconnected":
			status = rightbarCopy(c, "连接已断开。", "Disconnected.")
		case "exited":
			code := "—"
			if state.exitCode != nil {
				code = fmt.Sprint(*state.exitCode)
			}
			status = strings.ReplaceAll(rightbarCopy(c, "进程已退出（{code}）", "Process exited ({code})"), "{code}", code)
		case "failed", rightbarTerminalMissingPhase:
			status = rightbarCopy(c, "不可用", "Unavailable")
		}
		readOnly := state.phase == "running" && !state.writable
		// The status slot exists in every frame, even when empty: the terminal
		// view below must keep one element identity so its keyboard focus
		// survives the connecting -> running transition.
		ui.Column(c).FillWidth().Shrink(0).Children(func() {
			if status == "" && !readOnly {
				return
			}
			ui.Row(c).FillWidth().Shrink(0).Padding(5, 12).Gap(8).AlignItems(ui.Center).Background(c.Theme().Surface).Children(func() {
				if status != "" {
					appText(c, status).FontSize(13)
				}
				if readOnly {
					appText(c, rightbarCopy(c, "此页面当前只读。", "This view is read-only.")).FontSize(13)
				}
				if state.phase == "disconnected" || state.phase == "failed" || readOnly {
					label := rightbarCopy(c, "重新连接", "Reconnect")
					if readOnly {
						label = rightbarCopy(c, "接管输入", "Take control")
					}
					if ui.Button(c, label).Height(28).Disabled(state.starting).Clicked() {
						a.startTerminalRecord(tab)
					}
				}
				if state.phase == "exited" || state.phase == rightbarTerminalMissingPhase {
					if ui.Button(c, officialText(c, "新建终端")).Height(28).Clicked() {
						a.replaceTerminalRecord(tab, nil)
					}
				}
			})
		})
		if state.view != nil {
			font := a.terminalFont()
			if font.Family != state.font.Family || font.Size != state.font.Size {
				state.view.SetFont(font)
				state.font = font
			}
			theme := terminalTheme(c)
			if theme != state.theme {
				state.view.SetTheme(&theme, &theme)
				state.theme = theme
			}
			terminalView := nativeterm.View(c, state.view).Key("terminal-view").Label(officialText(c, "终端")).FillWidth().Grow(1).MinHeight(0).AutoFocus()
			if state.focus {
				// AutoFocus only lands in the element's first frame; the click
				// that started the shell can still own the focus then. Keep
				// asking until the terminal actually holds it, then stop.
				terminalView.Focus()
				if terminalView.Focused() {
					state.focus = false
				}
			}
			if terminalView.Clicked() {
				terminalView.Focus()
			}
		}
		if state.notice != "" {
			appText(c, terminalPanelFailed(c, state.notice)).FillWidth().Padding(10, 12).FontSize(13).Wrap().Background(c.Theme().Surface)
		}
	})
}

func terminalPanelGuide(a *desktop, c *ui.Context, tab *rightbarTabRecord) {
	state := &tab.terminal
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Padding(12).Gap(8).Children(func() {
		appText(c, officialText(c, "新建终端")).FontSize(13).FixedLineHeight(20).FontWeight(500)
		appText(c, officialText(c, "在会话工作区运行命令")).FontSize(12).TextColor(c.Theme().TextMuted)
		if state.notice != "" {
			appText(c, terminalPanelFailed(c, state.notice)).FontSize(12).Wrap()
		}
		ui.Row(c).FillWidth().Shrink(0).Wrap().Gap(8).Children(func() {
			label := officialText(c, "选择 Shell")
			for _, shell := range state.shells {
				if shell.Path == state.shellPath {
					label = shell.Name
				}
			}
			if ui.Button(c, label).Height(28).Disabled(state.starting).Clicked() {
				state.shellMenu = !state.shellMenu
				if state.shellMenu && len(state.shells) == 0 {
					a.loadTerminalShells(tab)
				}
			}
			label = officialText(c, "新建终端")
			if state.starting {
				label = officialText(c, "正在启动…")
			}
			if ui.Button(c, label).Height(28).Disabled(state.starting).Clicked() {
				a.startTerminalRecord(tab)
			}
		})
		if state.shellMenu && len(state.shells) != 0 {
			// Keep the launcher in place when there are more shells than
			// fit in the pane. Selecting one must not start a terminal.
			ui.Scroll(c.Key("terminal-shells")).FillWidth().Grow(1).MinHeight(0).KeepScrollbars(true).Children(func() {
				ui.Column(c).FillWidth().Padding(0, 8, 0, 0).Gap(4).Children(func() {
					for _, shell := range state.shells {
						selected := shell.Path == state.shellPath
						item := ui.ButtonBase(c.Key(shell.Path)).Row().FillWidth().Height(32).Padding(0, 8).Gap(8).
							AlignItems(ui.Center).Radius(8).Label(shell.Name).Tooltip(shell.Path).
							AccessSelected(selected).Cursor(ui.CursorPointer)
						if item.Hovered() || selected {
							item.Background(c.Theme().SurfaceHover)
						}
						item.Children(func() {
							appText(c, shell.Name).FontSize(13).SingleLine().Grow(1).MinWidth(0)
							if selected {
								glyph(c, "check-outline-regular", 14)
							}
						})
						if item.Clicked() {
							state.shellPath, state.shellMenu = shell.Path, false
							c.Invalidate()
						}
					}
				})
			})
		}
	})
}

func (a *desktop) terminalContext() (context.Context, context.CancelFunc) {
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	return context.WithCancel(parent)
}

func (a *desktop) loadTerminalShells(tab *rightbarTabRecord) {
	state := &tab.terminal
	if a.client == nil || a.window == nil {
		state.notice = "终端服务尚未连接"
		return
	}
	client, session, revision := a.client, a.sessionID, state.revision
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		var shells []terminalShell
		err := terminalCall(ctx, client, "shells", &shells, session)
		a.updateRightbarUI(func() {
			if state.closed || state.revision != revision {
				return
			}
			if err != nil {
				state.notice = err.Error()
			} else {
				state.shells = shells
			}
		})
	}()
}

// The official GUI consumes terminal/attach snapshots and output. The native
// terminal draws that same stream; only the official controller owns the shell.
func (a *desktop) startTerminalRecord(tab *rightbarTabRecord) {
	state := &tab.terminal
	if state.starting || state.closed {
		return
	}
	if a.client == nil || a.window == nil {
		state.notice = "终端服务尚未连接"
		return
	}
	if state.id == "" {
		var bytes [16]byte
		if _, err := rand.Read(bytes[:]); err != nil {
			state.notice = err.Error()
			return
		}
		state.id = hex.EncodeToString(bytes[:])
	}
	if state.cancel != nil {
		state.cancel()
	}
	previous := state.view
	state.view, state.conn = nil, nil
	if previous != nil {
		go previous.Close()
	}
	state.revision++
	revision := state.revision
	state.session, state.client, state.starting, state.notice = a.sessionID, a.client, true, ""
	state.phase, state.writable = "creating", false
	ctx, cancel := a.terminalContext()
	state.cancel = cancel
	if state.persist != nil {
		state.persist()
	}
	client, session, id, shellPath, font := state.client, state.session, state.id, state.shellPath, a.terminalFont()
	created := state.created
	startDone := make(chan struct{})
	state.startDone = startDone
	go func() {
		defer close(startDone)
		request := map[string]any{"id": id, "cols": 80, "rows": 24}
		if shellPath != "" {
			request["shellPath"] = shellPath
		}
		var info dsh.TerminalInfo
		var err error
		if created {
			info, err = findRightbarTerminalForRecovery(ctx, client, session, id)
		} else {
			var environment terminalEnvironment
			err = terminalCall(ctx, client, "environment", &environment, session)
			if err == nil {
				request["cols"], request["rows"] = environment.size(80, 24)
			}
			// Let allocation settle after cancellation. Explicit close waits on
			// startDone before asking the Host to terminate the allocated shell.
			createCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			if err == nil {
				err = terminalCall(createCtx, client, "create", &info, session, request)
			}
			done()
			created = err == nil
		}

		if ctx.Err() != nil {
			return
		}
		var view *nativeterm.Terminal
		var conn *terminalConnection
		if err == nil {
			var stream *dsh.TerminalStream
			stream, err = client.AttachTerminal(ctx, session, id)
			if err == nil {
				conn = newTerminalConnection(stream, func(frame dsh.TerminalFrame) {
					a.updateRightbarUI(func() {
						if !state.closed && state.revision == revision {
							state.applyFrame(frame)
						}
					})
				})
				view, err = nativeterm.New(nativeterm.Options{Conn: conn, ResizeByConn: true, NoExitMessage: true, Font: font, MinimumContrast: 4.5, Padding: nativeterm.Padding{X: 8, Y: 8}})
				if err != nil {
					conn.Close()
				}
			}
		}
		installed := make(chan struct{})
		a.updateRightbarUI(func() {
			defer close(installed)
			if state.closed || state.revision != revision || ctx.Err() != nil {
				if view != nil {
					go view.Close()
				}
				return
			}
			state.starting = false
			state.created = created
			if err != nil {
				state.notice, state.phase = err.Error(), "failed"
				if errors.Is(err, errRightbarTerminalMissing) {
					markRightbarTerminalMissing(state)
				}
				return
			}
			state.view, state.conn, state.font = view, conn, font
			if info.ID != "" {
				applyRightbarTerminalInfo(state, info)
			}
			state.phase, state.focus = "connecting", true
			if state.persist != nil {
				state.persist()
			}
		})
		if conn != nil && view != nil {
			conn.bind(view)
		}
		// Window.Update only queues the callback. Keep ownership here until
		// the UI installs the view, or cancellation requires final cleanup.
		select {
		case <-installed:
		case <-ctx.Done():
		}
	}()
}

func (s *terminalPanelState) applyFrame(frame dsh.TerminalFrame) {
	if frame.Info != nil {
		s.title, s.cwd, s.phase, s.exitCode = frame.Info.Title, frame.Info.CWD, frame.Info.State, frame.Info.ExitCode
		if frame.Type == "snapshot" {
			// A screen baseline is the attach handshake; focus the terminal
			// once it is live, even if the connecting status row delayed the
			// view's first stable frame.
			s.focus = true
		}
		s.writable = frame.Writable
		if frame.Info.Error != "" {
			s.notice = frame.Info.Error
		}
	}
	if frame.Type == "error" {
		s.phase, s.writable, s.notice = "disconnected", false, frame.Error
	}
	if frame.Info != nil && s.persist != nil {
		s.persist()
	}
}

func (a *desktop) detachTerminalRecord(tab *rightbarTabRecord) {
	state := &tab.terminal
	state.closed = true
	state.revision++
	if state.cancel != nil {
		state.cancel()
		state.cancel = nil
	}
	if state.view != nil {
		view := state.view
		state.view, state.conn = nil, nil
		go view.Close()
	}
}

func (a *desktop) terminalFont() nativeterm.Font {
	values := a.settings.drafts["ui-theme"]
	if values == nil {
		if entry, ok := a.settingsNamespace("ui-theme"); ok {
			_ = json.Unmarshal(entry.Value, &values)
		}
	}
	return nativeterm.Font{Family: chatFontFamily(values["terminalFontFamily"], "Consolas"), Size: chatFontSize(values["terminalFontSize"], 10, 20, 13)}
}

func terminalTheme(c *ui.Context) nativeterm.Theme {
	bg, fg := c.Theme().Background, c.Theme().Text
	return nativeterm.Theme{Background: bg, Foreground: fg, Cursor: fg, CursorText: bg, Selection: fg, SelectionText: bg,
		Palette: [16]ui.Color{ui.Hex("#2e3436"), ui.Hex("#cc0000"), ui.Hex("#4e9a06"), ui.Hex("#c4a000"), ui.Hex("#3465a4"), ui.Hex("#75507b"), ui.Hex("#06989a"), ui.Hex("#d3d7cf"), ui.Hex("#555753"), ui.Hex("#ef2929"), ui.Hex("#8ae234"), ui.Hex("#fce94f"), ui.Hex("#729fcf"), ui.Hex("#ad7fa8"), ui.Hex("#34e2e2"), ui.Hex("#eeeeec")}}
}

func terminalPanelFailed(c *ui.Context, message string) string {
	return strings.ReplaceAll(officialText(c, "终端错误：{message}"), "{message}", message)
}

func init() {
	registerRightbarTab(rightbarTabDefinition{Kind: "terminal", ID: "@deepseek-ai/dsh-client-ui-sidebar-terminal", Title: "终端", Order: 20,
		Priority: "builtin", Multiple: true, GuideTitle: "新建终端", GuideDescription: "在会话工作区运行命令", Body: terminalPanelBody})
}
