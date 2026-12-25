package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/conversation/attachmentdrop"
	"dsh-mygo/internal/features/genui"
	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/importer"
	"dsh-mygo/internal/ui/contextmenus"
	"dsh-mygo/internal/ui/entrycustom"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
)

type interactionChoice struct{ ID, Label string }

type interaction struct {
	ID, Label, Text string
	ToolName        string
	Choices         []interactionChoice
	Questions       []questionForm
	Page            int
	Notice          string
	// Timed questions carry a Host countdown: attachWait supplies the first
	// remaining duration, and the Client rejects the wait at zero.
	Timed, Continued, Held, Engaged bool
	AutoReject, Holding             bool
	Focused                         bool
	Deadline                        time.Time
	Remaining                       time.Duration
	countdown                       *time.Timer
	Minimized, Hidden               bool
	Submitting                      bool
}

type desktop struct {
	ctx                        context.Context
	window                     *mygo.Window
	runtimeUI                  func(func()) // synchronous UI-owner dispatcher for headless hosts
	store                      *workspace.Store
	client                     *dsh.Client // selected project's connection, if ready
	runtimes                   map[string]*projectRuntime
	runtimeDir, node, stateDir string
	isolateWorkspaces          bool // fixed for this process, including background previews
	workspaceGeneration        uint64
	runtimeProvisioning        bool
	providerEnv                bool
	permissionMode             string
	storageError, notice       string
	fileActions                fileActionState
	projects                   []workspace.Project
	project                    workspace.Project
	sessions                   []dsh.Session
	pendingForks               map[sessionForkKey]bool
	sessionID, sessionTitle    string
	transcript                 transcript
	sessionMeta                sessionMeta
	sessionMetas               map[string]*sessionMeta
	expanded                   map[string]bool
	// searchPrefs is the root window's durable workspace search book, shared
	// by retained Files tabs and floating hosts through rightbarWindowRoot.
	searchPrefs map[string]sidebarfiles.SearchPreferences
	pending     map[string]*interaction
	// pendingQueue holds the requests of a Session behind the shown one: an
	// approval or question arriving while another is displayed waits here
	// instead of replacing it (requestKey addressing).
	pendingQueue                           map[string][]*interaction
	running                                map[string]bool
	sending                                map[string]bool
	timeline                               ui.ListState
	selectRevision                         uint64
	modelRequest, presetRequest            uint64
	stopRevision                           uint64
	sessionNavigation                      *foregroundSessionNavigation
	draftSession                           *draftSessionPreparation
	opening, connecting, picking, stopping bool
	// readOnlySession marks a history the shell decoded itself; sending is
	// refused because the kernel never attached the Session.
	readOnlySession bool
	// historyBacklog holds the older half of an opened Session: the newest
	// window renders first and older messages are applied only when the reader
	// scrolls to the top.
	historyBacklog    []dsh.Message
	historyBefore     int64
	historyCancel     context.CancelFunc
	historyPageError  bool
	chatLaidOut       bool
	chatTailSession   string
	chatTailSeen      chatTailStamp
	chatTailUnread    bool
	importOpen        bool
	importLoading     bool
	importError       string
	importHomes       []importer.Home
	importOutcome     *importOutcome
	importBusy        bool
	importRecovery    *importRecovery
	importExpanded    map[string]bool
	importInfos       map[string]map[string]importer.SessionInfo
	importLoadingKeys map[string]bool
	importSelected    map[string]bool
	importScroll      ui.ScrollState
	importGeneration  uint64
	importSort        string
	draft, savedDraft string
	composerState     *composerDraft
	shelf             *shelfController
	pocketCaption     mygo.Rectangle
	pocketInput       mygo.Rectangle
	shelfTitle        struct{ raw, safe string }
	draftTimer        *time.Timer
	draftRevision     uint64
	commandEnter      *hostCommandEnterAttempt
	focusInput        bool
	composerFocused   bool
	composerComposing bool
	// pendingComposerSpaceStrip removes the space character the platform
	// delivers after a claimed KeyDown: Windows sends WM_CHAR after a
	// consumed WM_KEYDOWN, so the editor still inserts the space.
	pendingComposerSpaceStrip bool
	pendingComposerSpaceCaret int
	// composerClaim is the native command claim that owns the current draft
	// once a trigger source answered matchSpace with a claim.
	composerClaim *nativeComposerClaim
	// enterAttempt is the Enter adjudication running over matchEnter sources.
	enterAttempt *nativeEnterAttempt
	// typedRefDoc/typedRefs remember the plain-text decorations the lexicon
	// scan applied, so the next scan can clear the ones no longer matched.
	typedRefDoc                           *richtext.Document
	typedRefDraft                         string
	typedRefRevision                      uint64
	typedRefKey                           string
	typedRefs                             []composerTypedReference
	claimRestore                          *nativeClaimRestore
	claimRestoreKey                       string
	stopEscape                            officialStopShortcutState
	paletteOpen                           bool
	globalSearch                          globalSearchState
	query                                 string
	highlight                             int
	commandList                           ui.ListState
	sidebarCollapsed, tasksExpanded       bool
	narrowExpanded                        bool
	sidebarWidthPref                      sidebarWidthState
	sidebarDrag                           sidebarDragState
	sidebarMotion                         sidebarMotionState
	shortcuts                             officialShortcutState
	welcomeDismissed, launchedWithProject bool
	startupCheckUpdate                    bool
	contextMenus                          *contextmenus.Registry
	bridge                                *shellBridge
	moreMenuOpen                          bool
	moreSubmenu                           string
	statDialog                            string
	contextMeterOpen                      bool
	onboardingStep                        int
	onboardingEnteredStep                 int
	onboardingIconsStarted                map[string]bool
	onboardingMotion                      bool
	onboardingPurpose                     string
	onboardingProcessMode                 string
	pinnedSessions                        map[string]bool
	pinnedOrder                           []string
	archivedSessions                      map[string]bool
	sessionNames                          map[string]string
	sessionOrders                         map[string][]string
	// sessionMenu is the Session row whose context menu is open; it keeps the
	// popover alive across frames.
	sessionMenu string
	// trajectoryFocus is the transcript row the next Trajectory frame scrolls
	// to, set by a tool row's "view trajectory" action.
	trajectoryFocus          string
	sidebarSessionDragActive bool
	renaming                 string
	renameDraft              string
	renameSessionID          string
	// renameSaving and renameError belong to the Host rename of a Session:
	// the dialog keeps the draft until the Host accepts the title.
	renameSaving bool
	renameError  string
	// archiveConfirmID names the Session whose archive is blocked by running
	// work; archiveActivity is the blocked list the dialog shows.
	archiveConfirmID string
	archiveActivity  []sessionArchiveActivity
	workspaceSort    string
	showArchived     bool
	// archiveOnly narrows the list to archived Sessions (the third state of the
	// official All conversations filter); showArchived stays the "include
	// archived" switch.
	archiveOnly                        bool
	completedSessions                  map[string]bool
	failedSessions                     map[string]bool
	onboardingPreview                  bool
	modelPicker                        modelPickerState
	titleButtonsTheme                  mygo.ThemeSource
	titleMenuOpen                      string
	titleMenuItems                     []titleStripItem
	titleMenuSelection                 int
	pins                               *entrycustom.Pins
	welcomePage                        string
	welcomePresentation                welcomePresentationState
	modelLabel                         string
	previewDiff                        *editor.DiffState
	activeTab, panel, runtimeConfigTab string
	previewTitle, previewText          string
	previewOpen                        bool
	previewScroll                      ui.ScrollState
	images                             map[string]ui.ImageSource
	imagePending                       map[string]bool
	imageErrors                        map[string]string
	markdownOptions                    *markdown.Options
	genuiSurfaces                      map[genuiSurfaceKey]*genuiSurface
	genuiPanels                        genuiPanelDesktopState
	genuiMermaid                       func(context.Context, genui.MermaidRequest) (genui.MermaidResult, error)
	workspaceSessions                  map[string][]dsh.Session
	workspaceExpanded                  map[string]bool
	workspaceCollapsed                 map[string]bool
	workspaceSearching                 bool
	workspaceQuery                     string
	nativeWorkspace                    nativeWorkspaceState
	nativeWorkspaces                   *nativeWorkspaceServices
	nativeUiSession                    *nativeUiSessionService
	sidebarFiles                       map[string]*sidebarFilesPane
	composerFiles                      map[string][]*composerAttachment
	composerDrag                       *attachmentdrop.Tracker
	hostDisplay                        hostDisplayPreferences
	hostDisplayLoaded                  bool
	hostDisplayError                   string
	nativeTransparencyAtLaunch         bool
	nativeOpacityAtLaunch              int
	nativeSidebarOnlyAtLaunch          bool
	requestedSession                   string
	sendAfterOpen                      bool
	selectionAfterOpen                 func()
	admin                              administration
	plugins                            pluginState
	computerUse                        *computerUseState
	computerPreview                    *computerPreview
	dismissedPreviews                  map[string]map[uint32]struct{}
	sessionApps                        *sessionAppsWatch
	sessionPanel                       sessionPanelState
	nativePlugins                      nativePluginsState
	schedule                           scheduleState
	settings                           settingsState
	permissionGate                     permissionGateState
	modelEditor                        modelEditorState
	account                            accountState
	platform                           platformWindowState
	optionalFeatures                   nativeOptionalFeaturesState
	jobsPanels                         map[jobsPanelKey]*jobsPanelState
	subagentPanels                     map[subagentPanelKey]*subagentPanelState
	rightbar                           rightbarDesktopState
	detachedRightbar                   *rightbarNativeWindow
	team                               teamState
	analyticsLaunched                  bool
	trajectoryLog                      trajectoryLogState
	trajectoryOlder                    []transcriptMessage
	trajectoryHasMore                  bool
	trajectoryLoading                  bool
	trajectoryError                    string
	trajectorySession                  string
	toolSchemas                        map[string]json.RawMessage
	toolSchemaLoading                  map[string]bool
	toolSchemaError                    map[string]string
	nativeTheme                        *nativeThemeService
	nativeResources                    *nativeResourceService
	nativeLayout                       *nativeLayoutService
	nativeConfigForms                  *nativeConfigFormsService
	nativeShortcutProvider             *nativeShortcutsService
	nativeMainPanelKey                 string
	restartMu                          sync.Mutex
	hostStarts                         sync.WaitGroup
	restartClients                     []*dsh.Client
	hostsClosing                       bool
	nativeRightbarDispose              func()
	workspacePickerOpen                bool
	fileContextOpen                    bool
	fileContextPath                    string
	sessionCatalog                     *nativeSessionCatalog
	workspacePickerPath                string
	nativeShortcutsMu                  sync.Mutex
	pluginShortcuts                    map[string]nativePluginShortcut
	appUpdate                          appUpdateState
	updateContract                     desktopUpdateContractState
	pendingAppUpdate                   *appUpdateManifest
	openAppIcons                       map[string]ui.ImageSource
	openAppIconLoading                 map[string]bool
	openingEvents                      []dsh.Event
	// shellEstablished records that this window already showed the application
	// shell for a connected workspace. The startup screen belongs to the first
	// connection only: releasing a workspace's connection to switch away must
	// reconnect in place instead of replacing the window with 「正在启动 DSH…」.
	// The official client switches workspaces inside its one window (ui-workspace
	// Rows.tsx ProjectRow onClick={onToggle}; apps/desktop main.ts creates the
	// main window once), so a switch reads as a state change, never a relaunch.
	shellEstablished bool
}

func (a *desktop) closeRuntime() {
	// The application context and UI loop have stopped before this finalizer.
	a.globalSearch.close()
	if a.shelf != nil {
		a.shelf.dispose()
	}
	a.restartMu.Lock()
	a.hostsClosing = true
	a.restartMu.Unlock()
	a.disposeUpdateContract()
	a.cancelSessionNavigation()
	a.closeOptionalFeatures()
	_ = a.closeFileSources()
	a.closeNativePlugins()
	a.hostStarts.Wait()
	a.disposeConnectorAccountUI()
	a.disposeRightbar()
	if a.nativeResources != nil {
		a.nativeResources.Dispose()
	}
	a.disposeBrowserStorage()
	a.closePlatformView()
	a.resetAccountBonuses()
	if a.account.timer != nil {
		a.account.timer.Stop()
	}
	if a.draftTimer != nil {
		a.draftTimer.Stop()
	}
	for _, client := range a.connectedHosts() {
		_ = client.Close()
	}
}

func (a *desktop) isRunning() bool { return a.running[a.sessionID] }

func (a *desktop) flushDraft() bool {
	a.draftRevision++
	if a.draftTimer != nil {
		a.draftTimer.Stop()
		a.draftTimer = nil
	}
	state := a.composerDraftState()
	snapshot := a.composerDraftSnapshot()
	if a.store != nil && state.owner.path != "" && !composerSnapshotsEqual(state.saved, snapshot) {
		if err := a.store.SetComposerDraft(state.owner.path, state.owner.session, snapshot); err != nil {
			a.notice = "保存草稿失败：" + err.Error()
			return false
		}
	}
	state.saved, a.savedDraft = snapshot, snapshot.Text
	state.bySession[state.owner] = snapshot
	return true
}

func (a *desktop) scheduleDraft() {
	a.draftRevision++
	revision := a.draftRevision
	if a.draftTimer != nil {
		a.draftTimer.Stop()
	}
	a.draftTimer = time.AfterFunc(750*time.Millisecond, func() {
		a.window.Update(func() {
			if revision == a.draftRevision {
				a.flushDraft()
			}
		})
	})
}

func (a *desktop) pickProject() {
	if a.picking || a.store == nil {
		return
	}
	if a.hasWorkspacePickerContributions() {
		a.openWorkspacePicker()
		return
	}
	a.pickProjectOS()
}

// pickProjectOS opens the native directory chooser.
func (a *desktop) pickProjectOS() {
	if a.picking || a.store == nil {
		return
	}
	a.picking = true
	defaultPath := a.workspacePickerPath
	if defaultPath == "" {
		defaultPath = a.project.Path
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: a.window, Title: "选择项目文件夹", Directory: true, DefaultPath: defaultPath,
		})
		a.window.Update(func() {
			a.picking = false
			if err != nil {
				a.notice = err.Error()
			} else if len(paths) > 0 {
				a.selectProject(paths[0])
			}
		})
	}()
}

func (a *desktop) selectProject(path string) {
	if a.store == nil || path == a.project.Path || !a.flushDraft() {
		return
	}
	p, err := a.store.Activate(path)
	if err != nil {
		a.notice = "选择项目文件夹失败：" + err.Error()
		return
	}
	if p.Path == a.project.Path {
		return
	}
	previous := a.project.Path
	a.draftSession = nil
	a.cancelSessionNavigation()
	a.closeOptionalFeatures()
	_ = a.closeFileSources()
	a.projects = a.store.Snapshot().Projects
	a.loadSessionState()
	// Older builds could leave an archived selection on disk. Choose the
	// unassigned draft before displaying this workspace, including offline.
	if a.archivedSessions[p.SessionID] {
		p.Draft = p.ComposerDraft("").Text
		p.SessionID = ""
	}
	a.project = p
	if a.isolateWorkspaces && (previous != "" || a.admin.client != nil || a.admin.connecting) {
		a.switchWorkspaceServices(nil)
	}
	a.schedule = scheduleState{}
	a.selectionAfterOpen = nil
	a.invalidateModelCatalog()
	a.settings.permissionsLoaded, a.settings.presetsLoaded = false, false
	a.sendAfterOpen = false
	a.restoreProjectComposerDraft(p)
	a.notice = ""
	// A switch away from a connected workspace keeps the shell: reconnect
	// reports its own connecting state in place (view.go awaitingStartup).
	if a.client != nil {
		a.shellEstablished = true
	}
	if sessions, ok := a.workspaceSessions[p.Path]; ok {
		a.sessions = copyWorkspaceSessionRows(sessions)
	} else {
		a.sessions = nil
	}
	a.sessionID, a.sessionTitle = "", ""
	a.opening, a.connecting, a.stopping = false, false, false
	a.readOnlySession = false
	a.refreshNativeSessionCatalog()
	a.resetConversationView()
	a.genuiSurfaces = nil
	a.openingEvents = nil
	a.showConversationPage()
	a.selectRevision++
	// Show the sessions this workspace already has on disk before the kernel
	// finishes mounting, so the first frame is the user's own list rather than
	// an empty shell.
	a.previewSessions(p.Path)
	if a.client != nil {
		// One kernel serves every workspace: the connection stays, and the new
		// workspace's sessions are read from it by cwd.
		a.loadProject()
		return
	}
	a.reconnect()
}

// awaitingStartup reports whether the window must show the startup screen
// instead of the shell. Only the window's first connection uses it: once a
// workspace connected, switching workspaces reconnects in place, and the
// conversation area reports the connection (emptySession's 正在连接 DSH).
func (a *desktop) awaitingStartup() bool {
	return a.client == nil && a.window != nil && a.project.Path != "" && !a.shellEstablished
}

func (a *desktop) withSelectionSession(action func(string, *dsh.Client)) {
	if a.sessionID != "" {
		action(a.sessionID, a.client)
		return
	}
	if a.client == nil {
		a.settings.error = "当前没有打开项目，已停止连接 DSH 运行时。"
		return
	}
	if a.opening {
		a.settings.error = "正在打开项目，请稍候。"
		return
	}
	a.selectionAfterOpen = func() { action(a.sessionID, a.client) }
	a.openSession("")
}

func (a *desktop) newSession() {
	if a.client == nil || a.project.Path == "" || a.opening {
		return
	}
	a.showConversationPage()
	a.openSession("")
}

func (a *desktop) loadProject() {
	if a.nativeWorkspace.sidebar.createIn == a.project.Path {
		a.refreshSessionList()
		a.nativeWorkspace.sidebar.createIn = ""
		a.newSession()
		return
	}
	id := a.requestedSession
	a.requestedSession = ""
	if id == "" {
		id = a.project.SessionID
	}
	if id != "" {
		// Keep the known rows available to native consumers while this Host
		// request and the selected Session open independently.
		listRefresh := a.refreshSessionList()
		a.openSessionWithPresetAndList(id, "", nil, nil, listRefresh)
		return
	}
	a.refreshSessionList()
}

func (a *desktop) refreshSessionList() *workspaceSessionListRefresh {
	client, path := a.client, a.project.Path
	if client == nil || path == "" {
		return nil
	}
	refresh := &workspaceSessionListRefresh{client: client, path: path, revision: a.selectRevision}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		defer cancel()
		sessions, err := client.List(ctx, path)
		if err == nil {
			sessions = a.withTitlesFromDisk(sessions, path)
		}
		// revision is read only inside the UI-owner callback: loadProject may
		// hand this exact request to its subsequent Session open first.
		a.updateRuntimeUI(func() {
			refresh.finished, refresh.err = true, err
			if a.client != client || a.project.Path != path || a.selectRevision != refresh.revision {
				return
			}
			if err != nil {
				a.notice = "刷新会话列表失败：" + err.Error()
				a.retryFailedWorkspaceOpenList(refresh)
				return
			}
			a.sessions = copyWorkspaceSessionRows(sessions)
			a.refreshNativeSessionCatalog()
			for _, session := range sessions {
				if session.ID == a.sessionID {
					a.sessionTitle = session.Title
					break
				}
			}
			if a.workspaceSessions == nil {
				a.workspaceSessions = map[string][]dsh.Session{}
			}
			a.workspaceSessions[path] = copyWorkspaceSessionRows(sessions)
		})
	}()
	return refresh
}

func (a *desktop) openSession(id string) {
	a.openSessionWithPreset(id, "", nil, nil)
}

func (a *desktop) openSessionWithPreset(id, agentPreset string, afterOpen func(), onFailure func(string)) {
	a.openSessionWithPresetAndList(id, agentPreset, afterOpen, onFailure, nil)
}

func (a *desktop) openSessionWithPresetAndList(id, agentPreset string, afterOpen func(), onFailure func(string), listRefresh *workspaceSessionListRefresh) {
	a.openSessionTargetWithPreset(a.project.Path, id, agentPreset, afterOpen, onFailure, listRefresh)
}

func (a *desktop) send() { a.sendWithGesture(false) }

func (a *desktop) composerSubmissionLocked() bool {
	return a.composerClaim != nil && a.composerClaim.pending && a.composerClaim.session == a.sessionID ||
		a.enterAttempt != nil && a.enterAttempt.session == a.sessionID
}

func (a *desktop) sendWithGesture(accelerated bool) {
	// A locked composer owns the line: while a claim submits or an enter
	// adjudication runs, the Send control must not send the raw draft around it.
	if a.composerSubmissionLocked() {
		return
	}
	a.sendDraft(accelerated, a.composerDraftSnapshot(), a.composerPromptText())
}

func (a *desktop) sendDraft(accelerated bool, semanticSnapshot workspace.DraftSnapshot, promptSnapshot string) {
	client, id := a.client, a.sessionID
	prompt := strings.TrimFunc(promptSnapshot, composerWhitespace)
	codecRequired := false
	for _, reference := range semanticSnapshot.References {
		if reference.Source != "" {
			codecRequired = true
			break
		}
	}
	if a.composerUploadsPending() {
		a.notice = "附件上传失败，请重试或删除后再发送"
		if a.composerUploading() {
			a.notice = "附件上传中，请稍候"
		}
		return
	}
	attachments := a.readyComposerAttachments()
	if client == nil || (prompt == "" && len(attachments) == 0) || a.opening || a.sending[id] {
		return
	}
	if id == "" {
		a.sendAfterOpen = true
		a.openSession("")
		a.sendAfterOpen = false // A failed draft flush must not arm a later navigation.
		return
	}
	path := a.project.Path
	mode := a.inputDeliveryMode(accelerated)
	// Freeze placement and attachments before a reference codec can yield.
	queued := a.isRunning() && mode == "queue"
	files := slices.Clone(a.composerAttachmentList())
	records := a.echoAttachments(id)
	if a.readOnlySession {
		a.notice = readOnlyHistoryNotice
		return
	}
	a.trackProductEvent("send_button_click", a.sendAnalyticsAttributes(id, mode))
	a.notice = ""
	a.sending[id] = true
	if codecRequired {
		go func() {
			ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
			defer cancel()
			serialized, err := a.serializeComposerDraft(ctx, semanticSnapshot)
			if err != nil {
				a.updateRuntimeUI(func() {
					delete(a.sending, id)
					if a.client == client && a.project.Path == path && a.sessionID == id {
						a.notice = "引用序列化失败：" + err.Error()
					}
				})
				return
			}
			prompt := strings.TrimFunc(serialized, composerWhitespace)
			a.updateRuntimeUI(func() {
				if prompt == "" && len(attachments) == 0 {
					delete(a.sending, id)
					return
				}
				echoID := ""
				if a.client == client && a.project.Path == path && a.sessionID == id {
					echoID = a.echoComposerSubmission(prompt, records, queued)
				}
				a.sendCapturedComposer(client, id, path, prompt, mode, attachments, files, semanticSnapshot, echoID)
			})
		}()
		return
	}
	// Ordinary text keeps the existing synchronous optimistic echo path.
	echoID := a.echoComposerSubmission(prompt, records, queued)
	a.sendCapturedComposer(client, id, path, prompt, mode, attachments, files, semanticSnapshot, echoID)
}

// Only the local submission requests a jump. Its later acknowledgement and
// incoming stream chunks must respect a reader who has since scrolled away.
func (a *desktop) echoComposerSubmission(prompt string, attachments []attachmentRecord, queued bool) string {
	id := a.transcript.submissionEcho(prompt, attachments, queued)
	if id != "" && !queued {
		a.timeline.ScrollToEnd()
	}
	return id
}

func (a *desktop) sendCapturedComposer(client *dsh.Client, id, path, prompt, mode string, attachments []dsh.AttachmentRef, files []*composerAttachment, semanticSnapshot workspace.DraftSnapshot, echoID string) {
	promptID := a.transcript.echoRPCID(echoID)
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
		defer cancel()
		err := client.SendPromptWithID(ctx, id, prompt, mode, attachments, promptID)
		a.updateRuntimeUI(func() {
			r := a.runtimes[path]
			if r == nil || r.client != client {
				return
			}
			delete(a.sending, id)
			if err != nil {
				if a.client == client && a.project.Path == path && a.sessionID == id {
					if echoID != "" {
						a.transcript.dropEcho(echoID)
					}
					a.notice = "发送消息失败：" + err.Error()
				}
				return
			}
			if a.project.Path == path && a.sessionID == id {
				if a.clearAcceptedComposerSnapshot(semanticSnapshot) {
					a.flushDraft()
					a.focusInput = true
				}
			} else {
				a.clearStoredComposerDraft(path, id, semanticSnapshot)
			}
			a.retireComposerAttachments(id, files)
		})
	}()
}

func (a *desktop) stop() {
	client, id, path := a.client, a.sessionID, a.project.Path
	if client == nil || id == "" || !a.isRunning() || a.stopping {
		return
	}
	a.stopRevision++
	revision := a.stopRevision
	a.stopping = true
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
		defer cancel()
		err := client.Cancel(ctx, id)
		a.updateRuntimeUI(func() {
			if !a.stopping || a.stopRevision != revision || a.client != client || a.project.Path != path || a.sessionID != id {
				return
			}
			a.stopping = false
			if err != nil {
				a.notice = "中断未被确认：" + err.Error()
			}
		})
	}()
}
