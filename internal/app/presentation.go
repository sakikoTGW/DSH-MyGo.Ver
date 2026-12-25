package app

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"dsh-mygo/internal/host/dsh"
)

type transcriptMessage struct {
	ID, Role, Text, Label, Kind string
	// MessageID is the assistant message identity the row was projected from:
	// the durable `AssistantMessage.id` (packages/llm/llm/src/message.ts:246-252),
	// which is a fresh UUID and survives every representation boundary. Per-message
	// feedback addresses a message by this id, never by the event seq the row is
	// keyed by (packages/feedback/message-feedback/src/types.ts:20-22,
	// packages/feedback/message-feedback/src/index.ts:172-175). A live stream row
	// or a flat fallback has none until its durable assistant/message event arrives.
	MessageID string
	Live      bool
	// replyCopy is the original Markdown of a multi-block assistant message.
	// Only its last displayed reply row owns the footer. The other rows keep
	// their individual text for rendering, selection and the trajectory.
	replyCopy string
	// Interrupted preserves the durable assistant/message flag: its partial
	// answer stays visible but cannot offer an action card (projection.ts:113).
	Interrupted bool
	// ActionCardInherited excludes proposals copied into a fork's exact runtime
	// prefix, while keeping their answer text visible (projection.ts:104).
	ActionCardInherited bool
	Tool                *toolRecord
	WorkflowRun         *workflowRunData
	Attachments         []attachmentRecord
	// Compaction is set on the compacted-history marker a compression commits.
	Compaction *compactionRecord
	// Retry is set on a model-request retry chain's row.
	Retry *retryRecord
	// System is set on a system prompt card.
	System *systemPromptRecord
	// Context is set on a logged non-user context message.
	Context *contextMessageRecord
	// ErrorCode is the runtime error code of a failed turn, shown beside its
	// message (MessageItem.tsx:132-146).
	ErrorCode string
	// StoppedTurn ties a manual stop notice to its own process header.
	StoppedTurn int
	// Command is set on a /command row.
	Command *commandRecord
	// TurnTrigger is a non-user input row: the compact retry continuation.
	TurnTrigger *turnTriggerRecord
	// Inherited marks a forked session's inherited-history divider.
	Inherited *inheritedRecord
	// CardPhase is the latest recorded decision phase of the action card whose
	// id is this assistant message's id (action-cards/decision). Empty means the
	// card has no decision yet.
	CardPhase string
	// CardDecision is the whole recorded decision record, kept as the official
	// client replaces it (projection.ts:85-90).
	CardDecision json.RawMessage
}

type toolRecord struct {
	CallID, Name, Status, Summary, Detail, Path string
	ParentCallID                                string
	Args, Result, Meta                          json.RawMessage
	Added, Removed                              int
	Diffs                                       []fileDiff
}

type fileDiff struct {
	Path    string
	OldText *string
	NewText string
}

type attachmentRecord struct {
	ID, Name, MediaType, Path string
	Type                      string
	Width, Height             int
	Bytes                     int64
	BytesKnown                bool
	Offloaded                 bool
}

type taskRecord struct{ Content, Status string }

type goalBlockReason struct{ Code, Message string }

type goalRecord struct {
	ID            string           `json:"id"`
	Revision      int64            `json:"revision"`
	Objective     string           `json:"objective"`
	Phase         string           `json:"phase"`
	MaxGoalRounds int              `json:"maxGoalRounds"`
	BlockedReason *goalBlockReason `json:"blockedReason,omitempty"`
	// Activation is process-local and never inferred from the durable phase.
	Activation        string `json:"-"`
	activationVersion uint64
	activationOwner   *dsh.Client
}

func (t *transcript) replaceGoal(goal *goalRecord, seq int64) {
	if old := t.goal; old != nil && goal != nil && old.ID == goal.ID && old.Revision == goal.Revision {
		goal.Activation, goal.activationVersion, goal.activationOwner = old.Activation, old.activationVersion, old.activationOwner
	}
	t.goal, t.goalThrough = goal, seq
}

// sessionEvent is the SessionWireEvent envelope. Only the bridge-owned path
// sidecar is local to MyGo; the persisted event data is unchanged.
type sessionEvent struct {
	Type            string            `json:"type"`
	Seq             *int64            `json:"seq"`
	Data            json.RawMessage   `json:"data"`
	SurfaceOp       json.RawMessage   `json:"surfaceOp"`
	AttachmentPaths map[string]string `json:"nativeAttachmentPaths"`
}

func (e sessionEvent) appendsSurface() bool {
	return len(e.SurfaceOp) == 0 || string(e.SurfaceOp) == `"append"`
}

type wireMessageSource struct {
	Kind            string            `json:"kind"`
	RPCID           string            `json:"rpcId"`
	CallID          string            `json:"callId"`
	CompactionID    string            `json:"compactionId"`
	SourceCommandID string            `json:"sourceCommandId"`
	Name            json.RawMessage   `json:"name"`
	Form            json.RawMessage   `json:"form"`
	Summary         json.RawMessage   `json:"summary"`
	Changes         []json.RawMessage `json:"changes"`
	References      []json.RawMessage `json:"references"`
}

type wireMessage struct {
	// ID is the producer-owned message identity (AssistantMessage.id); a
	// user or tool message carries one too, but only assistant messages are
	// feedback targets.
	ID         string            `json:"id"`
	Content    []json.RawMessage `json:"content"`
	IsError    bool              `json:"isError"`
	ToolCallID string            `json:"toolCallId"`
	Source     wireMessageSource `json:"source"`
}

type contentBlock struct {
	Type       string `json:"type"`
	Text       string `json:"text"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Arguments  string `json:"arguments"`
	Offloaded  bool   `json:"offloaded"`
	Attachment struct {
		ID        string `json:"attachmentId"`
		Name      string `json:"name"`
		MediaType string `json:"mediaType"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		Bytes     *int64 `json:"bytes"`
	} `json:"attachment"`
}

func (b contentBlock) attachment(paths map[string]string) (attachmentRecord, bool) {
	ref := b.Attachment
	if ref.ID == "" {
		return attachmentRecord{}, false
	}
	att := attachmentRecord{
		ID: ref.ID, Type: b.Type, Name: ref.Name, MediaType: ref.MediaType, Path: paths[ref.ID+"/"+ref.Name],
		Width: ref.Width, Height: ref.Height, Offloaded: b.Offloaded,
	}
	if ref.Bytes != nil {
		att.Bytes, att.BytesKnown = *ref.Bytes, true
	}
	return att, true
}

func (t *transcript) applyHistory(m dsh.Message) {
	if t.applyDurable(m.Raw) {
		return
	}
	// Earlier adapters also exposed a flat text row. Preserve it when no
	// recognized durable envelope is available.
	t.applyFlat(m.ID, m.Role, m.Text, "", m.Status)
}

func (t *transcript) applyEvent(e dsh.Event) {
	switch e.Type {
	case "assistant-stream":
		t.applyAssistantFrame(e.Raw, e.Text)
	case "snapshot":
		t.applySnapshot(e.Raw)
	case "approval", "question":
		t.setToolWait(e.CallID, e.Reason, e.Status != "continued")
	case "approval-resolved", "question-resolved":
		t.setToolWait(e.CallID, "", false)
	case "error":
		t.projectBridgeError(e)
	default:
		if t.applyDurable(e.Raw) {
			return
		}
		if e.Seq != nil && (e.Type == "user/message" || e.Type == "assistant/message" || e.Type == "tool/result") {
			t.applyFlat(strconv.FormatInt(*e.Seq, 10), e.Role, e.Text, e.ToolName, e.Status)
		}
	}
}

func (t *transcript) applyFlat(id, role, text, tool, status string) {
	if role == "tool" {
		if status == "" {
			status = "done"
		}
		t.upsert(transcriptMessage{ID: id, Role: role, Kind: "tool", Text: text, Label: tool,
			Tool: &toolRecord{Name: tool, Status: status, Detail: text}})
	} else if (role == "user" || role == "assistant") && strings.TrimSpace(text) != "" {
		t.upsert(transcriptMessage{ID: id, Role: role, Kind: "text", Text: text})
	}
}

// applyDurable consumes the same event variants in history and follow. The
// opening follow window can overlap inspect history by hundreds of records.
func (t *transcript) applyDurable(raw json.RawMessage) bool {
	return t.applyDurableAfter(raw, nil)
}

func (t *transcript) applyDurableAfter(raw json.RawMessage, through *int64) bool {
	var event sessionEvent
	if json.Unmarshal(raw, &event) != nil || event.Seq == nil || event.Type == "" || len(event.Data) == 0 {
		return false
	}
	seq := *event.Seq
	if through != nil && seq <= *through {
		return true
	}
	t.ensureInitialized()
	if _, seen := t.seen[seq]; seen {
		return true
	}
	t.seen[seq] = struct{}{}
	id := strconv.FormatInt(seq, 10)
	switch event.Type {
	case "user/message":
		var msg wireMessage
		parsed := json.Unmarshal(event.Data, &msg) == nil
		// A compaction's checkpoint is a user/message the compaction wrote with
		// a replace surface op, not a person's message: it commits the
		// compacted marker (checkpoint.ts:18-40).
		if parsed && msg.Source.Kind == "compact-checkpoint" {
			t.applyCompactionCheckpoint(event, msg)
			break
		}
		if parsed && msg.Source.Kind == "action-cards" {
			// The status notice is model-facing bookkeeping: the Host folds its
			// through to acknowledge decisions (projection.ts:106-109); it is
			// not a visible conversation row.
			break
		}
		if event.appendsSurface() && parsed && msg.Source.Kind == "user" {
			row := transcriptMessage{ID: id, Role: "user", Kind: "text"}
			row.Text, row.Attachments = combineContent(msg.Content, event.AttachmentPaths)
			t.forgetSteer(msg.ID, msg.Source.RPCID)
			if strings.TrimSpace(row.Text) != "" || len(row.Attachments) != 0 {
				// The durable record replaces the local echo the send put up.
				if msg.Source.RPCID != "" {
					// Another client can submit identical text to this Session.
					t.dropQueuedEcho(msg.Source.RPCID)
				} else {
					t.settleEcho(row.Text)
				}
				t.upsert(row)
			}
		}
		// Every other source kind is logged context, not a person's message.
		if parsed && msg.Source.Kind != "" && msg.Source.Kind != "user" {
			// An empty retry continuation is the compact trigger row
			// (message.ts:140-156), not a context line.
			if msg.Source.Kind == "retry" && turnTriggerCompactText(msg) {
				t.applyTurnTrigger(event, msg)
				break
			}
			// A message the next-turn Inbox claim took wakes a new turn, and it
			// renders as the trigger row instead of logged context
			// (message.ts:96-111, :144-157).
			if t.inboxClaimed("next-turn", msg.ID) {
				t.applyTurnTrigger(event, msg)
				break
			}
			var contextSource struct {
				Source json.RawMessage `json:"source"`
			}
			_ = json.Unmarshal(event.Data, &contextSource)
			t.applyContextMessage(event, msg, contextSource.Source)
		}
	case "assistant/message", "assistant/attempt":
		var data struct {
			Turn        *int
			Step        *int
			Message     wireMessage
			Interrupted bool
		}
		if json.Unmarshal(event.Data, &data) == nil {
			t.commitAttempt(seq, data.Turn, data.Step)
			if event.Type == "assistant/message" && event.appendsSurface() {
				var text []string
				lastReply := -1
				for i, block := range data.Message.Content {
					rowID := blockID(id, i)
					part := t.projectBlock(rowID, block, event.AttachmentPaths, false, data.Message.ID)
					if len(data.Message.Content) > 1 && part != "" {
						text = append(text, part)
					}
					if rowIndex, exists := t.index[rowID]; exists {
						if t.rows[rowIndex].Kind == "text" {
							lastReply = rowIndex
						}
						t.rows[rowIndex].Interrupted = data.Interrupted
						t.rows[rowIndex].ActionCardInherited = seq < t.actionCardInheritedEventCount
					}
				}
				if lastReply >= 0 && len(text) > 0 {
					t.rows[lastReply].replyCopy = strings.Join(text, "")
				}
			}
		}
	case "tool/call":
		var call struct{ CallID, ParentCallID, Name, Arguments string }
		if json.Unmarshal(event.Data, &call) == nil {
			t.projectCall(call.CallID, call.Name, call.Arguments, "running", call.ParentCallID)
		}
	case "tool/ptc-dispatch-start", "tool/ptc-dispatch":
		t.projectPTCDispatch(event)
	case "tool/result":
		if event.appendsSurface() {
			t.projectResult(event)
		}
	case "tool-workflow/run-start", "tool-workflow/agent-start", "tool-workflow/agent-end", "tool-workflow/run-end":
		t.applyWorkflowEvent(event)
	case "compaction/start":
		t.applyCompactionStart(event)
	case "compaction/summary":
		t.applyCompactionSummary(event)
	case "compaction/end":
		t.applyCompactionEnd(event)
	case "llm/retry":
		t.applyModelRetry(event)
	case "llm/retry-started":
		t.applyRetryStarted(event)
	case "system/message":
		t.applySystemMessage(event)
	case "developer/message":
		t.applyDeveloperMessage(event)
	case "action-cards/decision", "plugin:action-cards/decision":
		t.applyCardDecision(event)
	case "command/run":
		t.applyCommandRun(event)
	case "command/done":
		t.applyCommandDone(event)
	case "session/end-seed":
		t.applyInheritedHistory(event)
	case "agent/inbox/spliced":
		t.applyInboxSplice(event)
	case "turn/start":
		t.applyWorkflowTurnStart(event)
		t.applyDockEvent(event)
	case "step/start":
		t.applyWorkflowStepStart(event)
	case "step/end":
		var step struct{ Turn, Step int }
		if json.Unmarshal(event.Data, &step) == nil {
			t.cancelRetries(step.Turn, step.Step)
		}
		t.applyWorkflowStepEnd(event)
	case "todo/write", "goal/change":
		t.applyDockEvent(event)
	case "turn/end":
		var turn struct{ Turn int }
		if json.Unmarshal(event.Data, &turn) == nil {
			t.cancelRetries(turn.Turn, -1)
		}
		t.applyWorkflowTurnEnd(event)
		t.closeTools()
		t.projectTurnEnd(id, event.Data)
	}
	return true
}

func blockID(id string, index int) string {
	if index == 0 {
		return id
	}
	return id + ":" + strconv.Itoa(index)
}

// projectBlock emits one assistant content block as a transcript row. id is the
// event seq (with a block suffix when the message has several blocks); messageID
// is the durable AssistantMessage.id the feedback Remote addresses, empty for
// live stream blocks that have no durable message yet.
// Return only literal text, including whitespace-only separators which have
// no row of their own (ui-chat/chat/turn-assistant.ts).
func (t *transcript) projectBlock(id string, raw json.RawMessage, paths map[string]string, live bool, messageID string) string {
	row := transcriptMessage{ID: id, Role: "assistant", Kind: "text", Live: live, MessageID: messageID}
	var block contentBlock
	if json.Unmarshal(raw, &block) != nil {
		row.Text, row.Label = prettyJSON(raw), "内容"
		t.upsert(row)
		return ""
	}
	var text string
	switch block.Type {
	case "text", "reasoning":
		if block.Type == "text" {
			text = block.Text
		}
		if strings.TrimSpace(block.Text) == "" && !live {
			return text
		}
		row.Kind, row.Text = block.Type, block.Text
		if block.Type == "reasoning" {
			row.Label = "思考"
		}
	case "tool-call":
		t.projectCall(block.ID, block.Name, block.Arguments, "preparing")
		return ""
	case "image", "file":
		if ref, ok := block.attachment(paths); ok {
			row.Attachments = []attachmentRecord{ref}
			break
		}
		fallthrough
	default:
		row.Text, row.Label = prettyJSON(raw), "内容 · "+block.Type
	}
	t.upsert(row)
	return text
}

func combineContent(content []json.RawMessage, paths map[string]string) (string, []attachmentRecord) {
	var text strings.Builder
	var attachments []attachmentRecord
	for _, raw := range content {
		var block contentBlock
		if err := json.Unmarshal(raw, &block); err == nil {
			switch block.Type {
			case "text", "reasoning":
				text.WriteString(block.Text)
				continue
			case "image", "file":
				if ref, ok := block.attachment(paths); ok {
					attachments = append(attachments, ref)
					continue
				}
			}
		}
		if text.Len() > 0 {
			text.WriteString("\n\n")
		}
		text.WriteString(prettyJSON(raw))
	}
	return text.String(), attachments
}

func prettyJSON(raw json.RawMessage) string {
	var out bytes.Buffer
	if json.Indent(&out, raw, "", "  ") == nil {
		return out.String()
	}
	return string(raw)
}

func argumentJSON(raw string) json.RawMessage {
	if raw == "" {
		return nil
	}
	if json.Valid([]byte(raw)) {
		return json.RawMessage(raw)
	}
	encoded, _ := json.Marshal(raw)
	return encoded
}

func toolRowID(callID string) string { return "tool:" + callID }

func (t *transcript) projectCall(callID, name, arguments, status string, parentCallID ...string) {
	if callID == "" || name == "" {
		return
	}
	id := toolRowID(callID)
	row := transcriptMessage{ID: id, Role: "tool", Kind: "tool", Label: name}
	tool := toolRecord{CallID: callID, Name: name, Status: status, Args: argumentJSON(arguments)}
	if len(parentCallID) > 0 {
		tool.ParentCallID = parentCallID[0]
	}
	previousParent := ""
	if i, ok := t.index[id]; ok && t.rows[i].Tool != nil {
		previousParent = t.rows[i].Tool.ParentCallID
	}
	// A todo_write call's row diffs against the plan it started from; the call
	// event arrives before the todo/write it produces.
	if shortToolName(name) == "todo_write" {
		if _, exists := t.index[id]; !exists {
			t.recordTodoBaseline(callID)
		}
	}
	if i, ok := t.index[id]; ok && t.rows[i].Tool != nil {
		row = t.rows[i]
		previous := row.Tool
		if tool.ParentCallID == "" {
			tool.ParentCallID = previous.ParentCallID
		}
		switch previous.Status {
		case "done", "error":
			// An opening window can contain the result without the call.
			// Supplement its parameters without undoing settlement.
			if status == "preparing" {
				return
			}
			tool = *previous
			tool.Name, tool.Args = name, argumentJSON(arguments)
		case "running", "pending":
			if status == "preparing" {
				return
			}
		}
	}
	if reason, waiting := t.toolWaits[callID]; waiting && tool.Status == "running" {
		tool.Status, tool.Detail = "pending", reason
	}
	populateToolContext(&tool)
	// Keep the direct-subcall count that decides whether a call renders as a
	// tree root (ToolCallTree.tsx:62-103).
	if tool.ParentCallID != "" && tool.ParentCallID != previousParent {
		t.ensureToolParents()
		t.toolParents[tool.ParentCallID]++
		if previousParent != "" && t.toolParents[previousParent] > 0 {
			t.toolParents[previousParent]--
		}
	}
	row.Label, row.Tool = name, &tool
	row.Live = tool.Status == "running" || tool.Status == "preparing" || tool.Status == "pending"
	t.upsert(row)
	if row.Live {
		t.openTools[id] = struct{}{}
	}
}

func (t *transcript) setToolWait(callID, reason string, waiting bool) {
	if callID == "" {
		return
	}
	t.ensureInitialized()
	id := toolRowID(callID)
	i, ok := t.index[id]
	if waiting {
		if ok && !t.rows[i].Live {
			return
		}
		t.toolWaits[callID] = reason
	} else {
		delete(t.toolWaits, callID)
	}
	if !ok || t.rows[i].Tool == nil {
		return
	}
	tool := *t.rows[i].Tool
	if waiting && tool.Status == "running" {
		tool.Status, tool.Detail = "pending", reason
	} else if !waiting && tool.Status == "pending" {
		tool.Status, tool.Detail = "running", ""
	}
	t.chat = nil
	t.rows[i].Tool = &tool
}

func (t *transcript) closeTools() {
	var preparing map[string]struct{}
	for id := range t.openTools {
		i, ok := t.index[id]
		if !ok || t.rows[i].Tool == nil {
			continue
		}
		tool := *t.rows[i].Tool
		if tool.Status == "preparing" {
			if preparing == nil {
				preparing = make(map[string]struct{})
			}
			preparing[id] = struct{}{}
			continue
		}
		tool.Status, tool.Detail = "error", "工具调用已中断"
		t.chat = nil
		t.rows[i].Tool, t.rows[i].Live = &tool, false
	}
	t.dropRows(preparing)
	clear(t.openTools)
	clear(t.toolWaits)
}

func (t *transcript) projectResult(event sessionEvent) {
	var data struct {
		Message      json.RawMessage
		Meta         json.RawMessage
		ParentCallID string
		Error        struct{ Name, Code, Reason string }
	}
	var msg wireMessage
	if json.Unmarshal(event.Data, &data) != nil || json.Unmarshal(data.Message, &msg) != nil {
		return
	}
	callID := msg.Source.CallID
	if callID == "" {
		callID = msg.ToolCallID
	}
	id := toolRowID(callID)
	if callID == "" {
		id = "tool-result:" + strconv.FormatInt(*event.Seq, 10)
	}
	tool := toolRecord{CallID: callID, ParentCallID: data.ParentCallID, Status: "done", Meta: data.Meta}
	delete(t.openTools, id)
	delete(t.toolWaits, callID)
	if i, ok := t.index[id]; ok && t.rows[i].Tool != nil {
		tool.Name, tool.Args = t.rows[i].Tool.Name, t.rows[i].Tool.Args
		if tool.ParentCallID == "" {
			tool.ParentCallID = t.rows[i].Tool.ParentCallID
		}
	}
	var result struct{ Content json.RawMessage }
	_ = json.Unmarshal(data.Message, &result)
	tool.Result = result.Content
	text, attachments := combineContent(msg.Content, event.AttachmentPaths)
	tool.Detail = text
	if msg.IsError {
		tool.Status = "error"
		if data.Error.Reason != "" {
			if text == "" || text == data.Error.Reason {
				tool.Detail = data.Error.Reason
			} else {
				tool.Detail = data.Error.Reason + "\n\n" + text
			}
		} else if text == "" {
			tool.Detail = data.Error.Code
		}
	}
	populateToolContext(&tool)
	label := tool.Name
	if label == "" {
		label = "工具结果"
	}
	t.upsert(transcriptMessage{ID: id, Role: "tool", Kind: "tool", Label: label, Text: text,
		Tool: &tool, Attachments: attachments})
}

func populateToolContext(tool *toolRecord) {
	var args struct {
		Path    string `json:"file_path"`
		Command string `json:"command"`
		Pattern string `json:"pattern"`
		Content string `json:"content"`
	}
	_ = json.Unmarshal(tool.Args, &args)
	var meta struct {
		Path      string
		Operation string
		Diffs     []fileDiff
	}
	_ = json.Unmarshal(tool.Meta, &meta)
	tool.Path = meta.Path
	if tool.Path == "" {
		tool.Path = args.Path
	}
	tool.Summary = firstNonempty(tool.Path, args.Command, args.Pattern)
	if tool.Status != "done" {
		return
	}
	// file-mutation-row.tsx:14-28 registers apply_patch, edit and write; the
	// applied diff comes from the result's meta.diffs for all of them, and a
	// str_replace_editor call records the same metadata.
	switch tool.Name {
	case "write", "edit", "apply_patch", "str_replace_editor":
	default:
		return
	}
	tool.Added, tool.Removed = 0, 0
	tool.Diffs = meta.Diffs
	if len(tool.Diffs) == 0 && tool.Name == "write" && meta.Operation == "create" && args.Content != "" {
		tool.Diffs = []fileDiff{{Path: tool.Path, NewText: args.Content}}
	}
	for _, diff := range tool.Diffs {
		if tool.Path == "" {
			tool.Path, tool.Summary = diff.Path, diff.Path
		}
		oldText := ""
		if diff.OldText != nil {
			oldText = *diff.OldText
		}
		added, removed := lineChanges(oldText, diff.NewText)
		tool.Added += added
		tool.Removed += removed
	}
}

func firstNonempty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// Each FS meta hunk carries before/after with context. Count changed lines,
// excluding shared context. Cap quadratic work for unusually large edits.
func lineChanges(oldText, newText string) (added, removed int) {
	lines := func(text string) []string {
		if text == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n")
	}
	before, after := lines(oldText), lines(newText)
	for len(before) > 0 && len(after) > 0 && before[0] == after[0] {
		before, after = before[1:], after[1:]
	}
	for len(before) > 0 && len(after) > 0 && before[len(before)-1] == after[len(after)-1] {
		before, after = before[:len(before)-1], after[:len(after)-1]
	}
	if len(before) == 0 || len(after) == 0 {
		return len(after), len(before)
	}
	if len(before) > 1_000_000/len(after) {
		return 0, 0
	}
	common := make([]int, len(after)+1)
	for _, old := range before {
		prev := 0
		for x, newLine := range after {
			next := common[x+1]
			if old == newLine {
				common[x+1] = prev + 1
			} else {
				common[x+1] = max(common[x], next)
			}
			prev = next
		}
	}
	return len(after) - common[len(after)], len(before) - common[len(after)]
}

func (t *transcript) applyDockEvent(event sessionEvent) {
	seq := *event.Seq
	switch event.Type {
	case "turn/start", "todo/write":
		if seq < t.tasksThrough {
			return
		}
		t.tasksThrough = seq
		if event.Type == "turn/start" {
			t.tasks = nil
		} else {
			var data struct{ Todos []taskRecord }
			if json.Unmarshal(event.Data, &data) == nil {
				t.tasks = data.Todos
			}
		}
	case "goal/change":
		if seq < t.goalThrough {
			return
		}
		var data struct {
			Operation string
			Goal      *goalRecord
		}
		if json.Unmarshal(event.Data, &data) == nil && (data.Operation == "clear" || data.Goal != nil) {
			t.replaceGoal(data.Goal, seq)
		}
	}
}

// setCardPhase applies the latest recorded decision to the assistant row whose
// durable message id is the card id (action-cards/decision carries the card id,
// not a row sequence). A later decision for the same card replaces the earlier
// one, which is the official fold's whole-record replacement.
func (t *transcript) setCardPhase(cardID, phase string) {
	if cardID == "" || phase == "" {
		return
	}
	for i := range t.rows {
		if t.rows[i].MessageID == cardID && t.rows[i].WorkflowRun == nil {
			t.chat = nil
			t.rows[i].CardPhase = phase
		}
	}
}

// DSH may send the same provider failure as a live error and as the
// durable turn ending, in either order. Keep the durable ID and code.
func quotaFailure(code string) bool {
	return code == "ACCOUNT_QUOTA" || code == "QUOTA"
}

func (t *transcript) lastQuotaFailure(text, code string) (transcriptMessage, bool) {
	if len(t.rows) > 0 {
		last := t.rows[len(t.rows)-1]
		return last, last.Kind == "error" && last.Text == text && (quotaFailure(code) || quotaFailure(last.ErrorCode))
	}
	return transcriptMessage{}, false
}

func (t *transcript) projectTurnEnd(id string, raw json.RawMessage) {
	var end struct {
		Turn   int
		Reason struct {
			Kind  string
			Error struct{ Code, Message string }
		}
	}
	if json.Unmarshal(raw, &end) != nil {
		return
	}
	switch end.Reason.Kind {
	case "error":
		text := firstNonempty(end.Reason.Error.Message, end.Reason.Error.Code)
		if text != "" {
			if prev, ok := t.lastQuotaFailure(text, end.Reason.Error.Code); ok && strings.HasPrefix(prev.ID, "bridge-error:") {
				t.dropRows(map[string]struct{}{prev.ID: {}})
			}
			t.upsert(transcriptMessage{ID: id, Role: "assistant", Kind: "error", Text: text, Label: "运行失败", ErrorCode: end.Reason.Error.Code})
		}
	case "interrupted":
		t.upsert(transcriptMessage{ID: id, Role: "assistant", Kind: "error", Text: "DSH 在本轮完成前退出。", Label: "运行中断"})
	case "aborted":
		t.upsert(transcriptMessage{ID: id, Role: "assistant", Kind: "error", Text: "已停止", Label: "已停止", StoppedTurn: end.Turn})
	}
}

func (t *transcript) applySnapshot(raw json.RawMessage) {
	var snap struct {
		Records     []struct{ Event json.RawMessage }
		Projections struct {
			AsOfSeq int64
			Values  map[string]json.RawMessage
		}
		AssistantStream *struct {
			Revision      int64
			ActiveAttempt *struct {
				AttemptID             string
				Turn, Step, NextIndex int
				Stream                []streamRecord
			}
		}
	}
	if json.Unmarshal(raw, &snap) != nil {
		return
	}
	t.ensureInitialized()
	for _, record := range snap.Records {
		// Older records stay in the history pager, even when the follow
		// opening covers a larger window than the desktop's first render.
		t.applyDurableAfter(record.Event, t.historyThrough)
	}
	seq, values := snap.Projections.AsOfSeq, snap.Projections.Values
	if raw, ok := values["todos"]; ok && seq >= t.tasksThrough && json.Unmarshal(raw, &t.tasks) == nil {
		t.tasksThrough = seq
	}
	if raw, ok := values["goal"]; ok && seq >= t.goalThrough {
		var view struct{ Goal *goalRecord }
		if json.Unmarshal(raw, &view) == nil {
			t.replaceGoal(view.Goal, seq)
		}
	}
	if stream := snap.AssistantStream; stream != nil && stream.Revision >= t.streamRevision {
		t.clearAttempt()
		t.streamRevision = stream.Revision
		if active := stream.ActiveAttempt; active != nil {
			t.attempt = &assistantAttempt{id: active.AttemptID, turn: &active.Turn, step: &active.Step, next: active.NextIndex}
			for _, record := range active.Stream {
				t.applyChunk(record.chunk(), record.AttachmentPaths)
			}
		}
	}
}
