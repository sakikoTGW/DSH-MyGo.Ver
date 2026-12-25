package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"dsh-mygo/internal/features/genui"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const genuiPanelTabKind = "genui-panel"

// The desktop field is owned by the root window. Detached native rightbar
// renderers reach it through rightbarWindowRoot, so moving a tab keeps its form.
type genuiPanelDesktopState struct {
	store    *genui.PanelStore
	sessions map[string]*genuiPanelSession
}

type genuiPanelSession struct {
	states     map[string]*genui.State
	stateSpecs map[string]genui.Spec
	rows       map[string]string
	collapsed  bool
	scroll     ui.ScrollState
	tabID      string
	owner      genuiSurfaceKey
	client     *dsh.Client
	canSend    bool
	lastSaved  []byte
}

func genuiPanelSessionKey(project, session string) string { return project + "\x00" + session }

func (a *desktop) genuiPanelStore() *genui.PanelStore {
	root := a.rightbarWindowRoot()
	if root.genuiPanels.store == nil {
		root.genuiPanels.store = genui.NewPanelStore()
	}
	return root.genuiPanels.store
}

func (a *desktop) genuiPanelSessionFor(project, session string) *genuiPanelSession {
	root := a.rightbarWindowRoot()
	if root.genuiPanels.sessions == nil {
		root.genuiPanels.sessions = map[string]*genuiPanelSession{}
	}
	key := genuiPanelSessionKey(project, session)
	state := root.genuiPanels.sessions[key]
	if state == nil {
		state = &genuiPanelSession{states: map[string]*genui.State{}, stateSpecs: map[string]genui.Spec{}, rows: map[string]string{}, collapsed: true}
		root.genuiPanels.sessions[key] = state
		root.restoreGenuiPanel(project, session, state)
	}
	return state
}

// genuiPanelSource uses the durable transcript identity, seq[:textBlock]. A
// streaming row or ad-hoc identity never gets a made-up position in history.
func genuiPanelSource(message transcriptMessage, markdownBlock int) (string, genui.PanelOrder, bool) {
	if message.Live {
		return "", genui.PanelOrder{}, false
	}
	parts := strings.Split(message.ID, ":")
	if len(parts) < 1 || len(parts) > 2 {
		return "", genui.PanelOrder{}, false
	}
	seq, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || seq < 0 {
		return "", genui.PanelOrder{}, false
	}
	block := int64(0)
	if len(parts) == 2 {
		block, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || block < 0 {
			return "", genui.PanelOrder{}, false
		}
	}
	order := genui.PanelOrder{seq, block, int64(markdownBlock)}
	id, _ := json.Marshal([]any{"assistant", seq, block, markdownBlock})
	return string(id), order, true
}

// syncGenuiPanels is called before the frame decides its columns. It visits the
// full loaded transcript, including offscreen/virtualized rows, and caches only
// settled text. History prepends cannot change source IDs or operation order.
func (a *desktop) syncGenuiPanels() {
	if a.project.Path == "" || a.sessionID == "" || a.detachedRightbar != nil || !a.genuiPluginActive() {
		return
	}
	state := a.genuiPanelSessionFor(a.project.Path, a.sessionID)
	state.owner.Project, state.owner.Session = a.project.Path, a.sessionID
	state.client, state.canSend = a.client, !a.readOnlySession
	for _, message := range a.transcript.rows {
		if message.Role != "assistant" || message.Live || message.Kind != "" && message.Kind != "text" {
			continue
		}
		if previous, exists := state.rows[message.ID]; exists && previous == message.Text {
			continue
		}
		state.rows[message.ID] = message.Text
		if !strings.Contains(strings.ToLower(message.Text), "dsh-ui") {
			continue
		}
		document := parser.Parse(message.Text)
		for index := 1; index < document.Len(); index++ {
			block := document.Block(index)
			if block.Kind != parser.CodeBlock || !strings.EqualFold(block.Language(), genui.Fence) {
				continue
			}
			code := document.Lines(index)
			specs := genui.Specs("```dsh-ui\n" + code + "\n```")
			if len(specs) != 1 || !specs[0].Panel {
				continue
			}
			owner := genuiSurfaceKey{Project: a.project.Path, Session: a.sessionID, Message: message.ID, Block: index}
			a.publishGenuiPanel(message, owner, code, specs[0])
		}
	}
	a.ensureGenuiPanelTab()
}

func (a *desktop) publishGenuiPanel(message transcriptMessage, owner genuiSurfaceKey, code string, spec genui.Spec) {
	if !spec.Panel || owner.Project == "" || owner.Session == "" {
		return
	}
	source, order, settled := genuiPanelSource(message, owner.Block)
	if !settled || spec.Append && !json.Valid([]byte(code)) {
		return
	}
	state := a.genuiPanelSessionFor(owner.Project, owner.Session)
	mode := genui.PanelReplace
	if spec.Append {
		mode = genui.PanelAppend
	}
	store := a.genuiPanelStore()
	key := genuiPanelSessionKey(owner.Project, owner.Session)
	status := store.Apply(key, genui.PanelOperation{SourceID: source, Order: order, Mode: mode, Spec: spec})
	if status == genui.PanelAccepted {
		state.owner, state.client = owner, a.client
		state.canSend = !message.Interrupted && !a.readOnlySession
	}
	if status != genui.PanelIdempotent && status != genui.PanelBlocked {
		a.persistGenuiPanel(owner.Project, owner.Session, state)
	}
}

// A panel fence always leaves the document flow empty. A rejected operation
// displays its diagnostic and original code, so an over-budget append never
// turns into an inline component or silently pretends to have replaced the dock.
func (a *desktop) renderGenuiPanelFence(c *ui.Context, message transcriptMessage, owner genuiSurfaceKey, code string, spec genui.Spec) bool {
	if !spec.Panel {
		return false
	}
	a.publishGenuiPanel(message, owner, code, spec)
	source, _, settled := genuiPanelSource(message, owner.Block)
	if !settled {
		return true
	}
	key := genuiPanelSessionKey(owner.Project, owner.Session)
	store := a.genuiPanelStore()
	errorText := store.OperationError(key, source)
	if store.OperationOverflow(key, source) {
		errorText = "GenUI 面板已达上限（200 个节点、200 次追加、50 个计算字段），请发送新的替换面板。"
	}
	if errorText != "" {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Text(c, errorText).Wrap().Role(ui.RoleAlert).TextColor(c.Theme().Danger).FontSize(12)
			markdown.View(c, "```dsh-ui\n"+code+"\n```", a.markdownStyle())
		})
	}
	return true
}

func (a *desktop) ensureGenuiPanelTab() {
	if !a.nativeWorkspaceAvailable() {
		return
	}
	store := a.genuiPanelStore()
	key := genuiPanelSessionKey(a.project.Path, a.sessionID)
	if store.Snapshot(key) == nil {
		return
	}
	state := a.genuiPanelSessionFor(a.project.Path, a.sessionID)
	owner := a.rightbarPanelOwner()
	for _, tab := range owner.tabs {
		if tab.kind == genuiPanelTabKind {
			state.tabID = tab.id
			return // respect user's selection/collapse; do not refocus per frame
		}
	}
	if tab := a.openRightbarRecord(genuiPanelTabKind, "", false); tab != nil {
		state.tabID = tab.id
		// A newly published session dock reveals itself once. Subsequent frames
		// keep the user's tab selection and right-column collapse untouched.
		a.nativeSidebarRightSetExpandedIn(owner, true)
	}
}

// closeGenuiPanelTab is the strip close hook. The caller removes the actual
// record; this only establishes the same explicit-clear replay barrier used by
// the dock's own close control. Other tab types are entirely untouched.
func (a *desktop) closeGenuiPanelTab(owner *rightbarPanelState, id string) {
	if owner == nil {
		return
	}
	tab := owner.record(id)
	if tab == nil || tab.kind != genuiPanelTabKind {
		return
	}
	key := genuiPanelSessionKey(owner.project, owner.session)
	_ = a.genuiPanelStore().SetLocal(key, nil)
	state := a.genuiPanelSessionFor(owner.project, owner.session)
	state.tabID = ""
	state.collapsed = true
	a.persistGenuiPanel(owner.project, owner.session, state)
}

func genuiPanelBody(a *desktop, c *ui.Context) {
	if a.genuiMermaid == nil && a.window != nil {
		a.genuiMermaid = genui.NewMermaidEngine(a.window).Render
	}
	owner := a.rightbarPanelOwner()
	state := a.genuiPanelSessionFor(owner.project, owner.session)
	key := genuiPanelSessionKey(owner.project, owner.session)
	if !a.genuiPluginActive() {
		a.rightbarNote(c, rightbarCopy(c, "GenUI 插件当前未启用，此面板不渲染组件。", "The GenUI plugin is currently disabled, so this panel does not render components."))
		return
	}
	spec := a.genuiPanelStore().Snapshot(key)
	if spec == nil {
		a.rightbarNote(c, rightbarCopy(c, "当前会话的 GenUI 面板已关闭。", "The GenUI panel for this session is closed."))
		return
	}
	stateKey := a.genuiPanelStore().StateKey(key)
	interaction := state.states[stateKey]
	if interaction == nil {
		interaction = genui.NewState()
		state.states[stateKey] = interaction
	}
	state.stateSpecs[stateKey] = *spec
	defer a.persistGenuiPanel(owner.project, owner.session, state)
	ui.Column(c.Key("genui-session-dock")).Fill().MinWidth(0).MinHeight(0).Role(ui.RoleGroup).Label("GenUI session dock").Children(func() {
		ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Padding(0, 8).Children(func() {
			label := rightbarCopy(c, "展开 GenUI 面板", "Expand GenUI panel")
			if !state.collapsed {
				label = rightbarCopy(c, "折叠 GenUI 面板", "Collapse GenUI panel")
			}
			toggle := ui.ButtonBase(c).Grow(1).MinWidth(0).MinHeight(44).Padding(8).Radius(8).Row().Gap(8).AlignItems(ui.Center).Label(label).Expanded(!state.collapsed).Cursor(ui.CursorPointer)
			if toggle.Hovered() {
				toggle.Background(c.Theme().SurfaceHover)
			}
			toggle.Children(func() {
				chevron := "chevron-down-outline-regular"
				if !state.collapsed {
					chevron = "chevron-up-outline-regular"
				}
				glyph(c, chevron, 14)
				title := spec.Title
				if strings.TrimSpace(title) == "" {
					title = "GenUI"
				}
				appText(c, title).FontSize(13).FontWeight(500).Wrap().Grow(1)
			})
			if toggle.Clicked() {
				state.collapsed = !state.collapsed
				c.Invalidate()
			}
			close := iconButton(c, "close-outline-regular", rightbarCopy(c, "关闭 GenUI 面板", "Close GenUI panel")).Size(44, 44)
			if close.Clicked() {
				if tab := a.rightbarCurrentTab(); tab != nil {
					a.rightbarCloseTab(c, tab.id)
				}
			}
		})
		if state.collapsed {
			return
		}
		ui.Scroll(c.Key("genui-panel-scroll")).TrackScroll(&state.scroll).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c.Key(stateKey)).FillWidth().Padding(12, 16, 24).Children(func() {
				options := genui.Options{State: interaction, HTML: a.genuiHTML, Mermaid: a.genuiMermaid, MediaURL: func(source string) string { return resolveGenuiMedia(owner.project, source) }}
				options.OnAction = func(action genui.Action) {
					if action.Kind == "open-file" || state.canSend && !a.readOnlySession && state.client != nil {
						a.sendGenuiAction(state.owner, state.client, action)
					}
				}
				body := *spec
				body.Title = "" // the resident dock header owns this title
				genui.Render(c, body, options)
			})
		})
	})
}

func init() {
	_, _ = registerRightbarTab(rightbarTabDefinition{Kind: genuiPanelTabKind, ID: "dsh-mygo/genui-session-panel", Title: "GenUI", Order: 40, Priority: "builtin", Body: genuiPanelBody})
}

func (a *desktop) genuiPanelPath(project, session string) string {
	root := a.rightbarWindowRoot()
	if root.stateDir == "" || !filepath.IsAbs(root.stateDir) || project == "" || session == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(filepath.Clean(project) + "\x00" + session))
	return filepath.Join(root.stateDir, "genui-panel", "v1", hex.EncodeToString(digest[:])+".json")
}

type genuiPanelSaved struct {
	Version   int                                   `json:"version"`
	Project   string                                `json:"project"`
	Session   string                                `json:"session"`
	Panel     json.RawMessage                       `json:"panel"`
	Collapsed bool                                  `json:"collapsed"`
	States    map[string]genuiPanelInteractionSaved `json:"states,omitempty"`
}

type genuiPanelInteractionSaved struct {
	Spec  genui.Spec                  `json:"spec"`
	State genui.PanelInteractionState `json:"state"`
}

func (a *desktop) restoreGenuiPanel(project, session string, state *genuiPanelSession) {
	path := a.genuiPanelPath(project, session)
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return
	}
	var saved genuiPanelSaved
	if err == nil && len(data) > 4<<20 {
		err = fmt.Errorf("saved GenUI panel exceeds 4 MiB")
	}
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err == nil && (saved.Version != 1 || saved.Project != project || saved.Session != session) {
		err = fmt.Errorf("saved GenUI panel project/session does not match")
	}
	if err == nil {
		err = a.genuiPanelStore().Restore(genuiPanelSessionKey(project, session), saved.Panel)
	}
	if err != nil {
		a.rightbarWindowRoot().storageError = "恢复 GenUI 面板失败：" + err.Error()
		return
	}
	state.collapsed = saved.Collapsed
	for key, entry := range saved.States {
		if strings.HasPrefix(key, "p:"+genuiPanelSessionKey(project, session)+":") {
			state.states[key] = genui.RestorePanelInteractionState(entry.State)
			state.stateSpecs[key] = entry.Spec
		}
	}
	state.lastSaved = append([]byte(nil), data...)
}

func (a *desktop) persistGenuiPanel(project, session string, state *genuiPanelSession) {
	path := a.genuiPanelPath(project, session)
	if path == "" {
		return
	}
	panel, err := a.genuiPanelStore().Checkpoint(genuiPanelSessionKey(project, session))
	saved := genuiPanelSaved{Version: 1, Project: project, Session: session, Panel: panel, Collapsed: state.collapsed, States: map[string]genuiPanelInteractionSaved{}}
	for key, interaction := range state.states {
		if spec, exists := state.stateSpecs[key]; exists {
			saved.States[key] = genuiPanelInteractionSaved{Spec: spec, State: genui.CapturePanelInteractionState(spec, interaction)}
		}
	}
	var data []byte
	if err == nil {
		data, err = json.Marshal(saved)
	}
	if err == nil && string(data) == string(state.lastSaved) {
		return
	}
	if err == nil {
		err = writeStateFile(path, data, 0o600)
	}
	if err != nil {
		a.rightbarWindowRoot().storageError = "保存 GenUI 面板失败：" + err.Error()
		return
	}
	state.lastSaved = append(state.lastSaved[:0], data...)
}
