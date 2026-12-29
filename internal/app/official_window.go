package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo"
)

// Windows window behavior, mirroring apps/desktop: closing hides the main
// window while the Host keeps running (README.zh.md:76, main.ts:1337-1347), the
// tray stays for the whole run (README.zh.md:78, tray.ts:17), and every ordinary
// quit entry first asks the Host what it would interrupt before asking the user
// (README.zh.md:80, quit-confirmation.ts, main.ts:1535-1557).

// desktopProductName is the product name the tray tooltip and the confirmation
// title carry: the official shell uses messages.aboutProduct (tray.ts:34,
// quit-confirmation.ts:84, locale.ts:36).
const desktopProductName = "DSH-MyGo"

// quitInspectionDeadline bounds one Host inspection. A slower Host counts as
// unknown work and the shell asks before quitting (host-process.ts:59-60,
// QUIT_INSPECTION_DEADLINE_MS = 2_000).
const quitInspectionDeadline = 2 * time.Second

// quitInspection is what quitting now would interrupt: running agents (child
// sessions and turns waiting for an answer included), queued messages and
// running or stopping background tasks, plus the scheduled reminders that
// loaded sessions armed (README.zh.md:80, host-process.ts:53-57).
type quitInspection struct {
	ActiveTasks    bool
	ScheduledTasks bool
}

// quitPrompt names the explanation shown before quitting, or none when quitting
// interrupts nothing (quit-confirmation.ts:7-8).
type quitPrompt int

const (
	quitPromptNone quitPrompt = iota
	quitPromptActive
	quitPromptScheduled
	quitPromptActiveAndScheduled
)

// resolveQuitPrompt chooses the confirmation copy for one inspection result. An
// unknown inspection (failed or past its deadline) warns about running tasks
// rather than quitting silently (quit-confirmation.ts:10-21).
func resolveQuitPrompt(inspection quitInspection, unknown bool) quitPrompt {
	if unknown {
		return quitPromptActive
	}
	switch {
	case inspection.ActiveTasks && inspection.ScheduledTasks:
		return quitPromptActiveAndScheduled
	case inspection.ActiveTasks:
		return quitPromptActive
	case inspection.ScheduledTasks:
		return quitPromptScheduled
	}
	return quitPromptNone
}

// The quit copy is apps/desktop/src/locale.ts's Chinese dictionary: quitTitle
// :243, quitActiveTasks :244, quitScheduledTasks :245,
// quitActiveAndScheduledTasks :246; the buttons are 退出 (:241) and 取消 (:242).
func quitPromptText(prompt quitPrompt) string { return quitPromptTextForLocale("zh", prompt) }

func quitPromptTextForLocale(locale string, prompt quitPrompt) string {
	key := ""
	switch prompt {
	case quitPromptActive:
		key = "quitActiveTasks"
	case quitPromptScheduled:
		key = "quitScheduledTasks"
	case quitPromptActiveAndScheduled:
		key = "quitActiveAndScheduledTasks"
	}
	return nativeDesktopText(locale, key)
}

// quitConfirmation runs one quit decision at a time: a repeated quit request
// while the box is open joins the open decision instead of stacking another
// (quit-confirmation.ts:37-59).
type quitConfirmation struct {
	mu       sync.Mutex
	pending  bool
	disposed bool

	// available reports whether a Host connection exists. Without one nothing
	// can be running and the quit proceeds silently
	// (quit-confirmation.ts:26-27,69-70).
	available bool
	// inspect answers what quitting would interrupt; a failure stands for the
	// official 'unknown' answer (quit-confirmation.ts:71-74).
	inspect func() (quitInspection, error)
	// show displays the native confirmation and reports whether the user chose
	// to quit (quit-confirmation.ts:81-94).
	show func(quitPrompt) bool
	// focus brings an already open confirmation to the front; Windows exposes no
	// handle to the task dialog, so the shell only joins the open decision
	// (quit-confirmation.ts:30-31, main.ts:1269-1271).
	focus func()
}

// confirm reports whether the quit may proceed. The inspection runs once per
// decision and approval never re-inspects (quit-confirmation.ts:45-50).
func (q *quitConfirmation) confirm() bool {
	q.mu.Lock()
	if q.disposed {
		q.mu.Unlock()
		return false
	}
	if q.pending {
		q.mu.Unlock()
		if q.focus != nil {
			q.focus()
		}
		return false
	}
	q.pending = true
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		q.pending = false
		q.mu.Unlock()
	}()

	if !q.available {
		return true
	}
	inspection, err := q.inspect()
	prompt := resolveQuitPrompt(inspection, err != nil)
	if prompt == quitPromptNone {
		q.mu.Lock()
		defer q.mu.Unlock()
		return !q.disposed
	}
	q.mu.Lock()
	disposed := q.disposed
	q.mu.Unlock()
	if disposed {
		return false
	}
	accepted := q.show(prompt)
	q.mu.Lock()
	defer q.mu.Unlock()
	return accepted && !q.disposed
}

// dispose makes later quit decisions refuse without a box: a path that does not
// ask is already stopping the application (quit-confirmation.ts:61-66).
func (q *quitConfirmation) dispose() {
	q.mu.Lock()
	q.disposed = true
	q.mu.Unlock()
}

// windowChrome is the process-wide tray and quit state. The application holds
// the single-instance lock and owns one main window (main.go:64), so one desktop
// owns it.
type windowChrome struct {
	mu                     sync.Mutex
	tray                   *mygo.Tray
	quitConfirmed          bool   // the user approved the quit: the window may close and the app stop
	quitPending            bool   // one quit confirmation is open
	hidePending            bool   // the first-hide notice is open
	backgroundStateDir     string // state directory captured by the open notice
	backgroundAcknowledged bool   // this run already acknowledged hiding
	quitEpoch              uint64
	exclusiveQuit          bool
}

var shellWindow windowChrome

// quitting reports whether an approved quit is under way.
func (w *windowChrome) quitting() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.quitConfirmed
}

// Exclusive recovery or update ownership invalidates ordinary quit results.
func (w *windowChrome) beginExclusiveQuit() uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.quitEpoch++
	w.exclusiveQuit = true
	return w.quitEpoch
}

func (w *windowChrome) releaseExclusiveQuit(epoch uint64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.quitEpoch == epoch {
		w.exclusiveQuit = false
	}
}

func (w *windowChrome) ordinaryQuitCurrent(epoch uint64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.quitEpoch == epoch && !w.exclusiveQuit && !w.quitConfirmed
}

// installWindowChrome wires the main window's close and quit behavior and adds
// the tray. It runs once, from WhenReady, before the user can reach either.
func (a *desktop) installWindowChrome() {
	// A first paint during NewWindow can precede assignment of a.window.
	if a.titleButtonsTheme != "" {
		a.window.SetWindowButtonsTheme(a.titleButtonsTheme)
	}
	a.window.OnClose(func(e *mygo.CloseEvent) {
		// The acceptance harness cannot reach the tray or a native confirmation
		// dialog, so the instrumentation build closes for real; the shipped build
		// hides into the tray (main.ts:1337-1347, README.zh.md:76).
		if automationBuild {
			return
		}
		// An approved quit closes the window for real. Every other close hides:
		// the page and the Host keep running, and the tray brings the window
		// back (main.ts:1337-1347, README.zh.md:76).
		if shellWindow.quitting() {
			return
		}
		e.PreventDefault()
		if a.devRestartRequested() {
			a.requestQuit()
			return
		}
		// The draft lives in this process, unlike the official page's state, so
		// an unwritable draft keeps the window visible instead of losing it
		// (main.go's previous close handler).
		if !a.flushDraft() {
			a.window.Invalidate()
			return
		}
		a.hideMainWindow()
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		// The instrumentation build quits without a native confirmation: the
		// harness asserts a normal exit code and cannot press a MessageBox.
		if automationBuild {
			return
		}
		// The operating system ends the session: that quit cannot be canceled
		// and asks nothing (main.ts:1550, third_party/mygo/app.go:571-583).
		if e.SessionEnding || shellWindow.quitting() {
			return
		}
		e.PreventDefault()
		a.requestQuit()
	})
	// Windows keeps the tray for the whole run (README.zh.md:78, main.ts:1253).
	// Elsewhere the official shell has no menu-bar icon and the Dock or taskbar
	// activation brings the hidden window back (main.ts:1505-1507).
	if runtime.GOOS == "windows" {
		a.installTray()
		if !automationBuild {
			a.installSessionNotifications()
		}
	} else {
		mygo.App.OnActivate(func(hasVisibleWindows bool) {
			if !hasVisibleWindows {
				a.activate()
			}
		})
	}
}

// requestQuit asks the Host what quitting would interrupt and then the user.
// The tray's 退出, the caption's 应用 > 退出, the command palette's quit command
// and a second-instance quit all reach this path through App.Quit
// (README.zh.md:80).
func (a *desktop) requestQuit() { a.requestQuitWithAction(mygo.App.Quit) }

// requestQuitWithAction runs quit or relaunch only after confirmation and CLI idle.
func (a *desktop) requestQuitWithAction(finish func()) {
	// The draft lives in this process, unlike the official page's state: an
	// unwritable draft keeps the application open so the user can act on the
	// notice, as the close handler does before hiding (main.go's previous
	// OnClose guard).
	if !a.flushDraft() {
		a.activate()
		return
	}
	shellWindow.mu.Lock()
	if shellWindow.quitPending || shellWindow.exclusiveQuit || shellWindow.quitConfirmed {
		shellWindow.mu.Unlock()
		return
	}
	shellWindow.quitPending = true
	epoch := shellWindow.quitEpoch
	shellWindow.mu.Unlock()

	// The Session maps belong to the main thread; take the answer now and leave
	// only the Host calls to the goroutine.
	active := a.activeTasksNow()
	hosts := a.quitHosts()
	confirmation := quitConfirmation{
		available: len(hosts) > 0,
		inspect: func() (quitInspection, error) {
			inspection, err := inspectQuitHosts(hosts, quitInspectionDeadline)
			inspection.ActiveTasks = inspection.ActiveTasks || active
			return inspection, err
		},
		show: a.showQuitConfirmation,
	}
	go func() {
		defer func() {
			shellWindow.mu.Lock()
			shellWindow.quitPending = false
			shellWindow.mu.Unlock()
		}()
		if !confirmation.confirm() || !shellWindow.ordinaryQuitCurrent(epoch) {
			return
		}
		// Stop new command operations before taking the idle snapshot. Keep
		// quitPending in force until the worker settles: approving the native
		// quit too early would let a repeated App.Quit bypass this wait.
		cliManagementOperation.Lock()
		cliManagementOperation.stopping = true
		cliManagementOperation.Unlock()
		a.waitCLIManagement()
		mygo.RunOnMain(func() {
			if !shellWindow.ordinaryQuitCurrent(epoch) {
				return
			}
			shellWindow.mu.Lock()
			shellWindow.quitConfirmed = true
			tray := shellWindow.tray
			shellWindow.tray = nil
			shellWindow.mu.Unlock()
			// No dead tray icon outlives the quit (tray.ts:42-47, main.ts:1518).
			if tray != nil {
				tray.Destroy()
			}
			finish()
		})
	}()
}

// quitApplication is an ordinary quit entry: it asks for confirmation before the
// application stops (README.zh.md:80, main.ts:1535-1556).
func (a *desktop) quitApplication() { mygo.App.Quit() }

// showQuitConfirmation is the native confirmation of quit-confirmation.ts:81-94:
// no owner window, so a hidden window stays hidden; the product name is the
// title, 退出 <product>？ the message and the explanation the detail. 退出 is the
// default button and 取消 (also Esc and closing the box) cancels; on Windows the
// task dialog keeps that order and stays light (README.zh.md:80).
//
// A dialog that cannot open does not keep the application alive: the official
// before-quit handler finishes the quit when the confirmation fails
// (main.ts:1551-1556).
func (a *desktop) showQuitConfirmation(prompt quitPrompt) bool {
	kind := mygo.MessageNone
	if runtime.GOOS != "windows" {
		kind = mygo.MessageWarning // quit-confirmation.ts:82
	}
	result, err := mygo.Dialog.Message(mygo.MessageOptions{
		Type:          kind,
		Title:         desktopProductName,
		Message:       nativeDesktopText(a.nativeLocale(), "quitTitle"),
		Detail:        quitPromptTextForLocale(a.nativeLocale(), prompt),
		Buttons:       []string{nativeDesktopText(a.nativeLocale(), "quit"), nativeDesktopText(a.nativeLocale(), "cancel")},
		DefaultButton: 0,
		CancelButton:  1,
	})
	if err != nil {
		return true
	}
	return result.Button == 0
}

// activeTasksNow reports work this process already knows about: a Session whose
// turn runs (the runtime also marks child Sessions there), a message still being
// delivered, or an interaction waiting for the user's answer
// (README.zh.md:80, host-process.ts:53-57).
func (a *desktop) activeTasksNow() bool {
	for _, busy := range a.running {
		if busy {
			return true
		}
	}
	for _, busy := range a.sending {
		if busy {
			return true
		}
	}
	return len(a.pending) > 0
}

// A foreground workspace, its management role and other shared projects can
// all reference the same process. Isolated background Hosts still own tasks.
func (a *desktop) connectedHosts() []*dsh.Client {
	hosts := make([]*dsh.Client, 0, len(a.runtimes)+1)
	seen := map[*dsh.Client]bool{}
	add := func(client *dsh.Client) {
		if client == nil || seen[client] {
			return
		}
		seen[client] = true
		hosts = append(hosts, client)
	}
	add(a.client)
	add(a.admin.client)
	for _, runtime := range a.runtimes {
		if runtime != nil {
			add(runtime.client)
		}
	}
	return hosts
}

func (a *desktop) quitHosts() []quitHost {
	clients := a.connectedHosts()
	hosts := make([]quitHost, len(clients))
	for i, client := range clients {
		hosts[i] = client
	}
	return hosts
}

// quitHost is the part of a connected runtime the quit inspection reads;
// *dsh.Client implements it (internal/dsh/dsh.go List and Call).
type quitHost interface {
	InspectQuit(ctx context.Context) (dsh.QuitInspection, error)
}

// inspectQuitHosts asks every connected Host what quitting would interrupt,
// within deadline. A runtime Session that runs, one with a running child, or an
// armed schedule counts; a failed or late answer returns an error, which the
// confirmation treats as unknown work (quit-confirmation.ts:69-76,
// README.zh.md:80).
func inspectQuitHosts(hosts []quitHost, deadline time.Duration) (quitInspection, error) {
	var inspection quitInspection
	if len(hosts) == 0 {
		return inspection, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	type result struct {
		facts dsh.QuitInspection
		err   error
	}
	answers := make(chan result, len(hosts))
	for _, host := range hosts {
		go func(host quitHost) { facts, err := host.InspectQuit(ctx); answers <- result{facts, err} }(host)
	}
	for range hosts {
		select {
		case answer := <-answers:
			inspection.ActiveTasks = inspection.ActiveTasks || answer.facts.ActiveTasks
			inspection.ScheduledTasks = inspection.ScheduledTasks || answer.facts.ScheduledTasks
			if answer.err != nil {
				return inspection, answer.err
			}
		case <-ctx.Done():
			return inspection, ctx.Err()
		}
	}
	return inspection, nil
}

// hideMainWindow hides the window into the tray. The first hide confirms once,
// as Windows requires: 正在运行的任务不会中断，可在系统托盘中重新打开窗口, with only
// 确认 (README.zh.md:78, locale.ts:247-248). Esc, the close button and a
// dismissal keep the window visible and record nothing; a failed write only
// loses the next launch's memory of a confirmation the user gave
// (background-notice.ts:30-55). The acknowledgement is kept in
// <userData>/background-close-confirmed (main.ts:1261-1262).
func (a *desktop) hideMainWindow() {
	if runtime.GOOS != "windows" {
		a.window.Hide()
		return
	}
	if shellWindow.backgroundDone(a.stateDir) {
		a.window.Hide()
		return
	}
	if open, _ := shellWindow.backgroundNotice(); open {
		shellWindow.cancelBackgroundNotice()
		a.window.Invalidate()
		return
	}
	// The first-hide confirmation belongs to the app surface, not a native
	// Windows MessageBox: that keeps the dark workbench theme and lets the
	// native UI own Escape/backdrop dismissal. The notice is rendered by the
	// main view hook (backgroundNoticeView).
	if shellWindow.beginBackgroundNotice(a.stateDir) {
		a.window.Invalidate()
	}
}

// backgroundDone reports whether the first hide was already acknowledged, in
// this run or by an earlier one.
func (w *windowChrome) backgroundDone(stateDir string) bool {
	w.mu.Lock()
	done := w.backgroundAcknowledged
	w.mu.Unlock()
	return done || backgroundCloseConfirmed(stateDir)
}

// backgroundCloseMarker is the acknowledgement file under Electron's userData
// equivalent (main.ts:1261-1262); updates keep it and an uninstall removes it
// (README.zh.md:78).
func backgroundCloseMarker(stateDir string) string {
	return filepath.Join(stateDir, "background-close-confirmed")
}

// backgroundCloseConfirmed reports whether an earlier run recorded the
// acknowledgement.
func backgroundCloseConfirmed(stateDir string) bool {
	if stateDir == "" {
		return false
	}
	_, err := os.Stat(backgroundCloseMarker(stateDir))
	return err == nil
}

// recordBackgroundCloseConfirmed writes the empty acknowledgement file.
func recordBackgroundCloseConfirmed(stateDir string) error {
	if stateDir == "" {
		return errors.New("no user data directory")
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(backgroundCloseMarker(stateDir), nil, 0o600)
}
