package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
)

type projectRuntime struct {
	client       *dsh.Client
	active       map[string]struct{}
	ready        chan struct{}
	startupErr   error
	startupPhase string
	capabilities json.RawMessage
	connectors   json.RawMessage
}

func (a *desktop) reconnect() {
	path := a.project.Path
	if a.hostsAreClosing() || a.connecting || a.client != nil || path == "" {
		return
	}
	a.notice = ""
	runtime, err := a.startProjectRuntime(path)
	if err != nil {
		a.notice = "宿主运行配置无效。" + err.Error()
		a.failAdministration(err)
		return
	}
	a.connecting = runtime.client == nil
	if runtime.client != nil {
		a.client = runtime.client
		a.bindAdministration(runtime.client)
		if a.isolateWorkspaces {
			a.publishNativeRemoteGeneration()
		}
		a.refreshNativeSessionCatalog()
		a.loadProject()
	}
}

func runtimeEventApplies(selected bool, event dsh.Event) bool {
	if event.Type == "goal/activation-changed" && !selected {
		return false
	}
	return selected || event.SessionID != ""
}

func (a *desktop) follow(path string, r *projectRuntime) {
	client := r.client
	events := client.Events()
	for first := range events {
		batch := []dsh.Event{first}
	gather:
		for len(batch) < 128 {
			select {
			case event, ok := <-events:
				if !ok {
					break gather
				}
				batch = append(batch, event)
			default:
				break gather
			}
		}
		a.updateRuntimeUI(func() {
			if a.runtimes[path] == r {
				selected := a.client == client
				for _, event := range batch {
					if event.Type == "native/cua-preview" || event.Type == "native/session-result" || event.Type == "native/session-start" {
						// Native UI signals are not transcript events.
						a.dispatchHostEvent(r, event)
						continue
					}
					if event.SessionID != "" {
						r.active[event.SessionID] = struct{}{}
					}
					openingTarget := selected
					if n := a.sessionNavigation; n != nil && n.source != nil {
						openingTarget = a.runtimes[n.path] == r
					}
					if a.opening && openingTarget {
						a.queueOpeningEvent(event)
					}
					if a.isolateWorkspaces && !selected && event.SessionID != "" && event.SessionID == a.sessionID {
						continue
					}
					a.dispatchHostEvent(r, event)
				}
			}
		})
	}
	if a.appContext().Err() == nil {
		a.updateRuntimeUI(func() {
			if a.runtimes[path] != r {
				return
			}
			aliases := a.detachProjectRuntime(r)
			for session := range r.active {
				a.sessionAlerts.dismiss(session)
				delete(a.running, session)
				delete(a.pending, session)
				delete(a.sending, session)
			}
			if a.client == client {
				a.clearComputerPreviews("")
				if current := a.project.Path; current != "" && a.runtimes[current] == nil {
					aliases = append(aliases, current)
				}
				a.client = nil
				a.draftSession = nil
				a.detachAdministration(client)
				a.refreshNativeSessionCatalog()
				a.selectRevision++
				a.opening, a.stopping = false, false
				a.notice = "与 DSH 的连接已断开。已显示的内容仍可查看。"
			}
			a.publishNativeRemoteGeneration()
			if !a.hostsAreClosing() && a.appContext().Err() == nil && !shellWindow.quitting() {
				replacement, err := a.startProjectRuntime(path, aliases...)
				if err != nil {
					a.handleHostFailure(path, err)
					return
				}
				if a.runtimes[a.project.Path] == replacement {
					a.client = replacement.client
					a.connecting = a.client == nil
					if a.client != nil {
						a.bindAdministration(a.client)
						a.publishNativeRemoteGeneration()
						a.refreshNativeSessionCatalog()
						a.loadProject()
					}
				}
			}
		})
	}
}

func (a *desktop) projectStatus(path string) string {
	r := a.runtimes[path]
	if r == nil {
		return ""
	}
	status := ""
	for id := range r.active {
		if a.pending[id] != nil {
			return "待处理"
		}
		if a.running[id] {
			status = "运行中"
		}
	}
	return status
}

// resetConversationView releases only the outgoing view. Saved drafts and
// per-session projections must remain available on a later reopen.
func (a *desktop) resetConversationView() {
	a.rememberChatPlace()
	a.draftSession = nil
	a.closeComputerPreview()
	a.modelRequest++
	a.presetRequest++
	a.modelPicker = modelPickerState{}
	a.settings.permissionOpen = false
	a.expanded = make(map[string]bool)
	// The current accessibility tree still references timeline.frame until the
	// next render. Leave its storage alive and reset the scroll on open.
	a.transcript.set(nil)
	a.resetHistoryWindow()
	a.resetTrajectoryLog()
	a.sessionMeta.reset()
	a.markdownOptions = nil
	a.previewOpen = false
	a.modelLabel = ""
}

func (a *desktop) showSession(session dsh.Session) {
	title := session.Title
	if titleNeedsSessionRowFallback(title) {
		if known := a.knownSessionTitle(session.ID); known != "" {
			title = known
		}
	}
	a.sessionID, a.sessionTitle = session.ID, title
	// The Host scopes commands per Session; a catalog cached before this one
	// attached would leave `/plan` and friends reported as unknown.
	invalidateHostCommands()
	a.refreshNativeSessionCatalog()
	a.running[session.ID] = session.State == "running" || a.running[session.ID]
	a.resetConversationView()
	a.transcript.actionCardInheritedEventCount = session.InheritedEventCount
	// A Host page can include more events than the first render budget.
	// Keep only its surplus locally, with older pages still at the Host.
	messages, backlog := splitHistoryWindow(session.Messages)
	a.historyBefore = session.HistoryBefore
	a.historyBacklog = backlog
	if a.historyBefore > 0 {
		through := a.historyBefore - 1
		a.transcript.historyThrough = &through
	}
	if len(backlog) != 0 {
		if through, err := strconv.ParseInt(backlog[len(backlog)-1].ID, 10, 64); err == nil {
			a.transcript.historyThrough = &through
		}
	}
	for _, m := range messages {
		a.transcript.applyHistory(m)
		a.readDisplayMetadata(m.Raw)
	}
	if session.ID != "" {
		meta := a.sessionState()
		// A selection can arrive before its projection. Keep it on the
		// session so the first stream event cannot erase the header label.
		if _, projected := meta.seqs["agentPreset"]; !projected && session.AgentPreset != "" {
			meta.AgentPreset = session.AgentPreset
		}
		a.syncSessionState(meta)
	}
	queued := a.openingEvents
	a.openingEvents = nil
	for _, event := range queued {
		if event.SessionID == session.ID {
			a.applyEvent(event)
		}
	}
	a.timeline.ScrollToEnd()
	a.restoreChatPlace()
	a.focusInput = true
}

func (a *desktop) addMessage(id, role, text, tool, status string) {
	a.transcript.applyFlat(id, role, text, tool, status)
}

func (a *desktop) cacheSessionMetadata(id string, raw json.RawMessage) *sessionMeta {
	if a.sessionMetas == nil {
		a.sessionMetas = map[string]*sessionMeta{}
	}
	m := a.sessionMetas[id]
	if m == nil {
		m = &sessionMeta{}
		a.sessionMetas[id] = m
	}
	m.apply(raw)
	return m
}

func (a *desktop) readDisplayMetadata(raw json.RawMessage) {
	a.applyTrajectoryEvent(raw)
	previousInbox := a.sessionMeta.Inbox
	a.sessionMeta = *a.cacheSessionMetadata(a.sessionID, raw)
	// Admission can beat the send callback. The Host row takes over by
	// request ID, never by matching the text or the order of responses.
	if inbox := a.sessionMeta.Inbox; inbox != nil && inbox != previousInbox {
		a.transcript.admitQueuedEchoes(previousInbox, inbox)
	}
	var event struct {
		Data struct {
			Message struct {
				Source struct {
					Model string `json:"model"`
				} `json:"source"`
			} `json:"message"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &event) == nil && event.Data.Message.Source.Model != "" {
		a.modelLabel = event.Data.Message.Source.Model
	}
	if selected := a.sessionMeta.ModelSelection; selected != nil && selected.Next != nil {
		a.modelLabel = selected.Next.Model
	}
}

func (a *desktop) applyEvent(event dsh.Event) {
	// Opening a session replays buffered events into its transcript. Only
	// dispatchHostEvent supplies a live source for system notifications.
	a.applySessionEvent(nil, event)
}

func (a *desktop) applySessionEvent(source *projectRuntime, event dsh.Event) {
	id := event.SessionID
	if id != "" && event.Type == "turn/end" && !a.observeSessionEnd(source, event) && source != nil {
		// An earlier snapshot or a status-only event can overlap the stream.
		// The transcript deduplicates its own records independently.
		if id == a.sessionID {
			a.transcript.applyEvent(event)
			a.readDisplayMetadata(event.Raw)
		} else {
			a.cacheSessionMetadata(id, event.Raw)
		}
		return
	}
	if event.SessionID == a.sessionID && a.computerPreview != nil {
		switch event.Type {
		case "turn/end":
			a.computerPreview.finish(time.Now())
		case "turn/start", "error":
			a.closeComputerPreview()
		}
	}
	defer a.refreshNativeUiSession()
	switch event.Type {
	case "goal/activation-changed":
		a.applyGoalActivation(event)
		return
	case "account", "llm/adapters-updated", "credentials/record-updated", "credentials/reference-updated", "settings/document-updated":
		a.invalidateModelCatalog()
		return
	}
	if event.Type == "schedule/changed" {
		a.scheduleChanged(event.Raw)
		return
	}
	if event.Type == "permission-presets/catalog-changed" {
		a.settings.permissionsLoaded = false
		return
	}
	// The administration runtime forwards each connectorAccounts.watch frame; the
	// Plugins page applies the same validator the Web client uses.
	if event.Type == "connector-accounts" {
		a.applyConnectorAccounts(event.Raw)
		return
	}
	if id != "" && id != a.sessionID {
		a.cacheSessionMetadata(id, event.Raw)
	}
	switch event.Type {
	case "status", "turn/start", "turn/end", "error":
		if id != "" {
			if a.running == nil {
				a.running = map[string]bool{}
			}
			// Keep false distinct from an unknown status so a delayed catalog
			// response cannot resurrect a turn that just finished.
			a.running[id] = event.Type == "turn/start" || event.Type == "status" && event.Status == "running"
		}
	}
	switch event.Type {
	case "status", "turn/start", "turn/end", "error", "approval", "question", "approval-resolved", "question-resolved":
		if s := a.shelf; id != "" && s != nil && s.window != nil && !s.closed {
			s.window.Invalidate()
		}
	}
	switch event.Type {
	case "status":
		if event.Status != "running" {
			a.finishTurnInteractions(id)
		}
	case "turn/start":
		if id != "" {
			a.sessionAlerts.dismiss(id)
		}
	case "turn/end", "error":
		a.finishTurnInteractions(id)
		if event.Type == "turn/end" && id != "" {
			a.observeQuotaEnd(event)
		}
		if event.Type == "error" && id != "" && (event.Error == nil || event.Error.Code != "agent/error") {
			// A follower transport error can have no turn/end. Keep its local
			// marker, but never report it as the result of a model turn.
			a.rememberSessionEnd(id, true)
		}
		// api-session/error mirrors the turn failure without its specific code.
		// Its transcript row already shows the failure until turn/end arrives.
		if event.Type == "error" && event.Error != nil && (id == a.sessionID || id == "") &&
			(id == "" || event.Error.Code != "agent/error" && !quotaFailure(event.Error.Code)) {
			a.notice = event.Error.Message
		}
	case "approval":
		newRequest := a.findInteraction(id, event.CallID) == nil
		a.enqueueInteraction(id, &interaction{
			ID: event.CallID, Label: "DSH 请求授权 · " + event.ToolName, ToolName: event.ToolName,
			Text:    event.Reason,
			Choices: []interactionChoice{{"rejected", "拒绝"}, {"allowed-once", "允许一次"}},
		})
		if newRequest {
			a.notifyInteraction(source, event)
		}
	case "question":
		if p := a.findInteraction(id, event.CallID); p != nil {
			if event.Status == "continued" {
				a.continueQuestionInteraction(p)
				a.sessionAlerts.dismissRequest(id, event.CallID)
			}
			break
		}
		if p := questionInteraction(event.CallID, event.Questions); p != nil {
			p.Timed = event.Timed
			if event.Status == "continued" {
				a.continueQuestionInteraction(p)
			}
			a.enqueueInteraction(id, p)
			a.notifyInteraction(source, event)
			// Restored requests already have an open/continued state. Only a
			// newly submitted plan opens a document; replay never reopens it.
			if id == a.sessionID && event.Status == "" {
				a.openQuestionPlanDocument(p)
			}
		}
	case "question-wait":
		if event.Status == "held" {
			if p := a.findInteraction(id, event.CallID); p != nil {
				holdQuestionWait(p)
				a.scheduleQuestionCountdown(p)
			}
			break
		}
		if p := a.findInteraction(id, event.CallID); p != nil && !p.Continued && event.RemainingMs > 0 {
			p.AutoReject = event.Status == "auto-reject"
			p.Timed = true
			p.Continued = false
			p.Remaining = time.Duration(event.RemainingMs) * time.Millisecond
			p.Deadline = time.Now().Add(p.Remaining)
			a.scheduleQuestionCountdown(p)
		}
	case "approval-resolved", "question-resolved":
		a.resolveInteraction(id, event.CallID)
	}
	if id != a.sessionID || id == "" {
		return
	}
	a.transcript.applyEvent(event)
	a.readDisplayMetadata(event.Raw)
	switch event.Type {
	case "session/title", "session/title-set", "turn/end":
		a.refreshSessionList()
	}
}

// enqueueInteraction shows p as the session's interaction, or queues it behind
// the shown one; a repeat of a known request updates it in place.
func (a *desktop) enqueueInteraction(sessionID string, p *interaction) {
	if sessionID == "" || p == nil {
		return
	}
	defer a.promoteVisibleInteraction(sessionID)
	if a.pending == nil {
		a.pending = map[string]*interaction{}
	}
	if a.pendingQueue == nil {
		a.pendingQueue = map[string][]*interaction{}
	}
	if current := a.pending[sessionID]; current != nil {
		if current.ID == p.ID {
			*current = *p
			return
		}
		for i, queued := range a.pendingQueue[sessionID] {
			if queued.ID == p.ID {
				a.pendingQueue[sessionID][i] = p
				return
			}
		}
		a.pendingQueue[sessionID] = append(a.pendingQueue[sessionID], p)
		return
	}
	a.pending[sessionID] = p
}

// findInteraction returns the shown or queued request with this id.
func (a *desktop) findInteraction(sessionID, requestID string) *interaction {
	if current := a.pending[sessionID]; current != nil && current.ID == requestID {
		return current
	}
	for _, queued := range a.pendingQueue[sessionID] {
		if queued.ID == requestID {
			return queued
		}
	}
	return nil
}

// resolveInteraction drops one request by id; when it was the shown one the
// next queued request takes its place, so a late receipt cannot clear a newer
// request the user has not answered yet.
func (a *desktop) resolveInteraction(sessionID, requestID string) {
	a.sessionAlerts.dismissRequest(sessionID, requestID)
	defer a.promoteVisibleInteraction(sessionID)
	if current := a.pending[sessionID]; current != nil && current.ID == requestID {
		delete(a.pending, sessionID)
		if queue := a.pendingQueue[sessionID]; len(queue) > 0 {
			a.pending[sessionID] = queue[0]
			a.pendingQueue[sessionID] = queue[1:]
		}
		return
	}
	queue := a.pendingQueue[sessionID]
	for i, queued := range queue {
		if queued.ID == requestID {
			a.pendingQueue[sessionID] = append(queue[:i], queue[i+1:]...)
			return
		}
	}
}

// clearInteractions drops every pending request of a session.
func (a *desktop) clearInteractions(sessionID string) {
	a.sessionAlerts.dismissRequest(sessionID, "")
	delete(a.pending, sessionID)
	delete(a.pendingQueue, sessionID)
}

func questionInteraction(id string, raw json.RawMessage) *interaction {
	var questions []questionForm
	if id == "" || json.Unmarshal(raw, &questions) != nil || len(questions) == 0 {
		return nil
	}
	// QuestionComposer.tsx:56-59 defaults every marked multi choice, but a
	// single choice only defaults when its first option carries the marker.
	for i := range questions {
		question := &questions[i]
		for j := range question.Options {
			if !question.MultiSelect && j > 0 {
				break
			}
			if _, recommended := questionOptionCopy(question.Options[j].Label); recommended {
				question.Options[j].Selected = true
			}
		}
	}
	return &interaction{ID: id, Label: "DSH 等待你的回答", Questions: questions}
}

func questionAnswers(p *interaction) ([]answerItem, bool) {
	answers := make([]answerItem, 0, len(p.Questions))
	for i := range p.Questions {
		q := &p.Questions[i]
		// 跳过 is a recorded empty answer, not a missing one (QuestionComposer
		// skipQuestion sends { id, selected: [] }).
		if q.Skipped {
			answers = append(answers, answerItem{ID: q.ID, Selected: []string{}})
			continue
		}
		selected := make([]string, 0, len(q.Options))
		for _, option := range q.Options {
			if option.Selected {
				selected = append(selected, option.Label)
			}
		}
		custom := strings.TrimSpace(q.Custom)
		if len(selected) == 0 && custom == "" {
			p.Notice = "请先完成这道问题。"
			p.Page = i
			return nil, false
		}
		answers = append(answers, answerItem{ID: q.ID, Selected: selected, Custom: custom})
	}
	return answers, true
}

func (a *desktop) respond(p *interaction, choice string) {
	client, session := a.client, a.sessionID
	if client == nil || p.Submitting || p.ID == "" {
		return
	}
	answers, ready := questionAnswers(p)
	if !ready {
		return
	}
	p.Notice = ""
	p.Submitting = true
	continued := p.Continued
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		var err error
		if len(answers) > 0 {
			err = client.AnswerQuestion(ctx, session, p.ID, map[string]any{"answers": answers})
		} else {
			err = client.AnswerApproval(ctx, session, p.ID, choice)
		}
		a.onRuntimeUI(func() {
			if a.client != client || a.findInteraction(session, p.ID) != p {
				return
			}
			// A foreground receipt cannot settle a draft re-armed for late reply.
			if len(answers) > 0 && !continued && p.Continued {
				return
			}
			if err != nil {
				p.Submitting = false
				p.Notice = fmt.Sprintf("操作未确认。%v", err)
				a.notice = p.Notice
			} else if len(answers) == 0 {
				delete(a.pending, session)
			}
		})
	}()
}

type answerItem struct {
	ID       string   `json:"id"`
	Selected []string `json:"selected"`
	Custom   string   `json:"custom,omitempty"`
}

// questionIntent uses the official AskUserQuestionIntent discriminant. Unknown
// kinds stay in the generic question composer.
type questionIntent struct {
	Kind     string                                                 `json:"kind"`
	Approve  string                                                 `json:"approve"`
	CallID   string                                                 `json:"callId,omitempty"`
	Reject   string                                                 `json:"reject,omitempty"`
	Always   string                                                 `json:"always,omitempty"`
	Remember *struct{ Approve, Reject string }                      `json:"remember,omitempty"`
	Subject  *struct{ Name string }                                 `json:"subject,omitempty"`
	Display  *struct{ Question, Detail, Approve map[string]string } `json:"display,omitempty"`
}

type questionForm struct {
	ID          string          `json:"id"`
	Header      string          `json:"header"`
	Question    string          `json:"question"`
	Detail      string          `json:"detail"`
	Intent      *questionIntent `json:"intent,omitempty"`
	MultiSelect bool            `json:"multiSelect"`
	Skipped     bool            `json:"-"`
	Options     []struct {
		Label       string `json:"label"`
		Description string `json:"description"`
		Selected    bool   `json:"-"`
	} `json:"options"`
	Custom string `json:"-"`
	// Focus history survives paging and collapse; native editors do not share
	// their input lifetime across questions (QuestionComposer.tsx:247-250).
	answerFocused bool
}
