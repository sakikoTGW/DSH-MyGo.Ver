package app

import (
	"crypto/rand"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"dsh-mygo/internal/features/conversation/workflowui"
)

// transcript keeps stable rows during live updates and suppresses replay of a
// durable event already shown by history. DSH remains the history owner.
type transcript struct {
	chat             *chatProjection
	rows             []transcriptMessage
	index            map[string]int
	seen             map[int64]struct{}
	historyThrough   *int64 // Last event deferred when the Session opened.
	openTools        map[string]struct{}
	toolWaits        map[string]string
	attempt          *assistantAttempt
	closedAttempt    string
	streamRevision   int64
	tasks            []taskRecord
	goal             *goalRecord
	tasksThrough     int64
	goalThrough      int64
	workflowRuns     map[string]workflowRunRecord
	workflowTurn     int
	workflowStep     int
	workflowTurnEnds map[int]workflowui.TurnEnd
	bridgeErrors     int
	// echoes are the sent messages shown before their durable user/message
	// arrives, oldest first; echoSeq makes each row id unique.
	echoes  []transcriptEcho
	echoSeq int
	// Queue arrows in flight. They are a view overlay, never durable rows.
	steering []sessionQueuedItem
	// compactions keeps the open compaction transactions by id until their
	// checkpoint commits a row.
	compactions map[string]*compactionRecord
	// retries keeps the model-request retry chains by retryId.
	retries map[string]*retryRecord
	// commands keeps the /command lifecycle by commandId until its done event.
	commands map[string]*commandRecord
	// cardDecisions keeps the latest decision record per action-card id, for a
	// decision that arrives before its card row is projected.
	cardDecisions map[string]json.RawMessage
	// actionCardInheritedEventCount is the runtime Session's exact copied prefix
	// length; copied proposals and decisions are excluded (projection.ts:104).
	actionCardInheritedEventCount int64
	// inboxes keeps the Inbox claim state per target ('next-turn', 'next-step'),
	// which decides whether a non-user message wakes a turn (inbox.ts:120-139).
	inboxes map[string]*inboxState
	// toolParents counts each call's direct subcalls, so the flow only builds a
	// call tree for a call that has children.
	toolParents map[string]int
	// todoBaselines keeps the plan a todo_write call started from, by call id,
	// so its row can show what the call changed (todo-row.tsx:53-74).
	todoBaselines map[string][]todoItem
}

// transcriptEcho is one locally shown sent message.
type transcriptEcho struct {
	id, rpcID, text string
}

type assistantAttempt struct {
	id         string
	turn, step *int
	next       int
	commitSeq  *int64
	rows       map[string]struct{}
	arguments  map[string]string
	// Keep only the current block's append buffer. Builder.String returns
	// an immutable prefix, including for retained rows from earlier frames.
	deltaText strings.Builder
}

func (t *transcript) ensureInitialized() {
	if t.index == nil {
		t.set(nil)
	}
}

func (t *transcript) set(rows []transcriptMessage) {
	// Pending completion IDs must not be reused after a Session switch.
	*t = transcript{
		echoSeq: t.echoSeq,
		index:   make(map[string]int, len(rows)), seen: make(map[int64]struct{}),
		openTools: make(map[string]struct{}), toolWaits: make(map[string]string),
		tasksThrough: -1, goalThrough: -1,
	}
	for _, row := range rows {
		t.upsert(row)
	}
}

func (t *transcript) upsert(row transcriptMessage) {
	t.ensureInitialized()
	t.chat = nil
	if index, ok := t.index[row.ID]; ok {
		t.rows[index] = row
		return
	}
	t.index[row.ID] = len(t.rows)
	t.rows = append(t.rows, row)
}

func (t *transcript) prependHistory(older transcript) bool {
	t.ensureInitialized()
	for seq := range older.seen {
		t.seen[seq] = struct{}{}
	}
	prefix := older.rows[:0]
	for _, row := range older.rows {
		if i, exists := t.index[row.ID]; exists {
			// A result can land in a newer window than its call.
			current := t.rows[i].Tool
			if current != nil && current.Name == "" && row.Tool != nil && row.Tool.Name != "" {
				t.projectCall(row.Tool.CallID, row.Tool.Name, string(row.Tool.Args), row.Tool.Status, row.Tool.ParentCallID)
			}
			continue
		}
		prefix = append(prefix, row)
	}
	if len(prefix) == 0 {
		return false
	}
	t.chat = nil
	// Keep the accumulated rows' spare capacity across history pages.
	t.rows = slices.Insert(t.rows, 0, prefix...)
	for i, row := range t.rows {
		t.index[row.ID] = i
	}
	return true
}

func (t *transcript) chunk(attempt string, index int, text string) {
	t.acceptChunk(attempt, index, streamChunk{Type: "text-delta", Text: text}, nil)
}

func (t *transcript) acceptChunk(attempt string, index int, chunk streamChunk, paths map[string]string) {
	t.ensureInitialized()
	if attempt == "" || (t.attempt == nil && attempt == t.closedAttempt) {
		return
	}
	if t.attempt == nil {
		// The legacy bridge also accepted a text delta without a start frame.
		t.attempt = &assistantAttempt{id: attempt}
	}
	a := t.attempt
	if a.id != attempt || a.commitSeq != nil || index < a.next {
		return
	}
	a.next = index + 1
	t.applyChunk(chunk, paths)
}

func (t *transcript) applyChunk(chunk streamChunk, paths map[string]string) {
	a := t.attempt
	id := blockID("live:"+a.id, chunk.Index)
	switch chunk.Type {
	case "text-delta", "reasoning-delta":
		if chunk.Text == "" {
			return
		}
		kind := strings.TrimSuffix(chunk.Type, "-delta")
		if i, ok := t.index[id]; ok && t.rows[i].Kind == kind {
			// An event or a resumed stream can replace the current block, or
			// interleave deltas for several blocks. Seed from the actual row.
			if a.deltaText.String() != t.rows[i].Text {
				a.deltaText.Reset()
				a.deltaText.Grow(len(t.rows[i].Text) + len(chunk.Text))
				a.deltaText.WriteString(t.rows[i].Text)
			}
			a.deltaText.WriteString(chunk.Text)
			t.rows[i].Text = a.deltaText.String()
			if !t.refreshLiveReply(i) {
				t.chat = nil
			}
			return
		}
		label := ""
		if kind == "reasoning" {
			label = "思考"
		}
		t.upsert(transcriptMessage{ID: id, Role: "assistant", Kind: kind, Text: chunk.Text, Live: true, Label: label})
		a.track(id)
	case "tool-call-delta":
		if chunk.ID == "" {
			return
		}
		key := toolRowID(chunk.ID)
		name := chunk.Name
		if name == "" {
			if i, ok := t.index[key]; ok && t.rows[i].Tool != nil {
				name = t.rows[i].Tool.Name
			}
		}
		if a.arguments == nil {
			a.arguments = make(map[string]string)
		}
		a.arguments[chunk.ID] += chunk.ArgumentsDelta
		t.projectCall(chunk.ID, name, a.arguments[chunk.ID], "preparing")
		a.track(key)
	case "block-end":
		var block contentBlock
		if json.Unmarshal(chunk.Block, &block) == nil {
			if block.Type == "tool-call" {
				id = toolRowID(block.ID)
			}
			t.projectBlock(blockID("live:"+a.id, chunk.Index), chunk.Block, paths, true, "")
			a.track(id)
		}
	}
}

func (a *assistantAttempt) track(id string) {
	if a.rows == nil {
		a.rows = make(map[string]struct{})
	}
	a.rows[id] = struct{}{}
}

func (t *transcript) settle(attempt string, sequence int64) {
	if t.attempt == nil || t.attempt.id != attempt {
		return
	}
	if sequence < 0 || sequence == 0 {
		t.clearAttempt()
		return
	}
	_, seen := t.seen[sequence]
	_, projected := t.index[strconv.FormatInt(sequence, 10)]
	if seen || projected {
		t.clearAttempt()
		return
	}
	// Keep the live prefix until the exact durable message arrives. The
	// final message can have a different number/order of content blocks.
	t.attempt.commitSeq = &sequence
}

func (t *transcript) commitAttempt(sequence int64, turn, step *int) {
	a := t.attempt
	if a == nil {
		return
	}
	if a.commitSeq != nil {
		if *a.commitSeq == sequence {
			t.clearAttempt()
		}
		return
	}
	if turn != nil && step != nil && a.turn != nil && a.step != nil && *turn == *a.turn && *step == *a.step {
		t.clearAttempt()
	}
}

func (t *transcript) clearAttempt() {
	a := t.attempt
	if a == nil {
		return
	}
	t.closedAttempt, t.attempt = a.id, nil
	for id := range a.rows {
		if i, exists := t.index[id]; exists && t.rows[i].Tool != nil && t.rows[i].Tool.Status != "preparing" {
			delete(a.rows, id)
		}
	}
	t.dropRows(a.rows)
}

func (t *transcript) dropRows(ids map[string]struct{}) {
	if len(ids) == 0 {
		return
	}
	t.chat = nil
	kept := t.rows[:0]
	for _, row := range t.rows {
		if _, remove := ids[row.ID]; remove {
			delete(t.index, row.ID)
			delete(t.openTools, row.ID)
			continue
		}
		t.index[row.ID] = len(kept)
		kept = append(kept, row)
	}
	clear(t.rows[len(kept):])
	t.rows = kept
}

// echo shows a sent message before the Host records it: the official client
// paints the submission at once and lets the durable user/message replace it
// (ChatView.tsx:184-205, MessageItem.tsx:277-323).
func (t *transcript) echo(text string, attachments []attachmentRecord) string {
	return t.submissionEcho(text, attachments, false)
}

// Queued submissions render after the streaming reply, outside its turn.
// Keep their identities until the Host publishes each inbox occurrence.
func (t *transcript) submissionEcho(text string, attachments []attachmentRecord, queued bool) string {
	t.ensureInitialized()
	if strings.TrimSpace(text) == "" && len(attachments) == 0 {
		return ""
	}
	t.echoSeq++
	id := "echo:" + strconv.Itoa(t.echoSeq)
	kind := "text"
	if queued {
		kind = "queued"
	}
	t.upsert(transcriptMessage{ID: id, Role: "user", Kind: kind, Text: text, Attachments: attachments, Live: true})
	t.echoes = append(t.echoes, transcriptEcho{id: id, rpcID: rand.Text(), text: strings.TrimSpace(text)})
	return id
}

// Capture this on the UI thread before starting the send. The Host can
// publish the inbox before the send call returns.
func (t *transcript) echoRPCID(id string) string {
	for _, echo := range t.echoes {
		if echo.id == id {
			return echo.rpcID
		}
	}
	return ""
}

// Legacy events without source.rpcId have only text and arrival order.
func (t *transcript) settleEcho(text string) {
	if len(t.echoes) == 0 {
		return
	}
	text = strings.TrimSpace(text)
	index := 0
	for i, echo := range t.echoes {
		if echo.text == text {
			index = i
			break
		}
	}
	t.removeRow(t.echoes[index].id)
	t.echoes = append(t.echoes[:index], t.echoes[index+1:]...)
}

// editEcho updates the optimistic row of a message edited while it is queued.
// The Host's inbox edit keeps the same queued occurrence, so the row stays in
// its original position and keeps its attachments and live state.
func (t *transcript) editEcho(rpcID, replacement string) bool {
	if rpcID == "" {
		return false
	}
	replacement = strings.TrimSpace(replacement)
	for i := range t.echoes {
		if t.echoes[i].rpcID != rpcID {
			continue
		}
		t.echoes[i].text = replacement
		if index, ok := t.index[t.echoes[i].id]; ok {
			t.chat = nil
			t.rows[index].Text = replacement
		}
		return true
	}
	return false
}

// dropQueuedEcho removes the optimistic row of a message removed while it was
// queued. No durable user/message will arrive for it, so the pending row has
// to be dropped when the Host accepts the queue removal.
func (t *transcript) dropQueuedEcho(rpcID string) bool {
	if rpcID == "" {
		return false
	}
	for _, echo := range t.echoes {
		if echo.rpcID != rpcID {
			continue
		}
		t.dropEcho(echo.id)
		return true
	}
	return false
}

// dropEcho removes a pending row the Host refused.
func (t *transcript) dropEcho(id string) {
	if id == "" {
		return
	}
	for i, echo := range t.echoes {
		if echo.id == id {
			t.removeRow(id)
			t.echoes = append(t.echoes[:i], t.echoes[i+1:]...)
			return
		}
	}
}

// removeRow drops one row and reindexes the rest.
func (t *transcript) removeRow(id string) {
	t.dropRows(map[string]struct{}{id: {}})
}

func (t *transcript) ensureToolParents() {
	if t.toolParents == nil {
		t.toolParents = map[string]int{}
	}
}

// applyCardDecision folds a decision record. The official client replaces the
// whole record for a card id instead of merging fields, and accepts both the
// current event and the older ignorable plugin record (projection.ts:85-90,
// :120-125).
func (t *transcript) applyCardDecision(event sessionEvent) {
	if event.Seq != nil && *event.Seq < t.actionCardInheritedEventCount {
		return
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(event.Data, &fields) != nil || fields == nil {
		return
	}
	for key := range fields {
		if key != "cardId" && key != "action" && key != "phase" && key != "data" {
			return
		}
	}
	var record struct {
		CardID string `json:"cardId"`
		Action string `json:"action"`
		Phase  string `json:"phase"`
	}
	if json.Unmarshal(event.Data, &record) != nil || record.CardID == "" || record.Action == "" || record.Phase == "" {
		return
	}
	if raw, present := fields["data"]; present {
		var data map[string]json.RawMessage
		if json.Unmarshal(raw, &data) != nil || data == nil {
			return
		}
	}
	if t.cardDecisions == nil {
		t.cardDecisions = map[string]json.RawMessage{}
	}
	t.cardDecisions[record.CardID] = append(json.RawMessage(nil), event.Data...)
	for i := range t.rows {
		if t.rows[i].MessageID == record.CardID && t.rows[i].WorkflowRun == nil {
			t.chat = nil
			t.rows[i].CardPhase = record.Phase
			t.rows[i].CardDecision = append(json.RawMessage(nil), event.Data...)
		}
	}
}

// cardDecision returns a card's latest phase and whole decision record, whether
// the decision arrived before or after its row.
func (t *transcript) cardDecision(cardID string) (string, json.RawMessage) {
	if raw, ok := t.cardDecisions[cardID]; ok {
		var record struct {
			Phase string `json:"phase"`
		}
		_ = json.Unmarshal(raw, &record)
		return record.Phase, raw
	}
	for _, row := range t.rows {
		if row.MessageID == cardID {
			return row.CardPhase, row.CardDecision
		}
	}
	return "", nil
}

// recordTodoBaseline keeps the plan the call started from. The tool/call event
// precedes the todo/write it produces, so the current list is still the state
// before the call.
func (t *transcript) recordTodoBaseline(callID string) {
	if callID == "" {
		return
	}
	if t.todoBaselines == nil {
		t.todoBaselines = map[string][]todoItem{}
	}
	items := make([]todoItem, 0, len(t.tasks))
	for _, task := range t.tasks {
		items = append(items, todoItem{Content: task.Content, Status: task.Status})
	}
	t.todoBaselines[callID] = items
}

// todoBaseline returns the plan a call started from.
func (t *transcript) todoBaseline(callID string) []todoItem {
	if t.todoBaselines == nil {
		return nil
	}
	return t.todoBaselines[callID]
}

type streamChunk struct {
	Type           string          `json:"type"`
	Index          int             `json:"index"`
	Text           string          `json:"text"`
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	ArgumentsDelta string          `json:"argumentsDelta"`
	Block          json.RawMessage `json:"block"`
}

// streamRecord is the native replay shape used in a reconnect snapshot.
// Adjacent compact fragments share a block index and can be rendered together.
type streamRecord struct {
	Type            string
	Index           int
	ID, Name        string
	Texts, Args     []string
	Chunk           streamChunk
	AttachmentPaths map[string]string `json:"nativeAttachmentPaths"`
}

func (r streamRecord) chunk() streamChunk {
	switch r.Type {
	case "text-chunks":
		return streamChunk{Type: "text-delta", Index: r.Index, Text: strings.Join(r.Texts, "")}
	case "reasoning-chunks":
		return streamChunk{Type: "reasoning-delta", Index: r.Index, Text: strings.Join(r.Texts, "")}
	case "tool-call-chunks":
		return streamChunk{Type: "tool-call-delta", Index: r.Index, ID: r.ID, Name: r.Name, ArgumentsDelta: strings.Join(r.Args, "")}
	default:
		return r.Chunk
	}
}

type assistantFrame struct {
	Type            string            `json:"type"`
	AttemptID       string            `json:"attemptId"`
	Revision        int64             `json:"revision"`
	Index           int               `json:"index"`
	Turn            *int              `json:"turn"`
	Step            *int              `json:"step"`
	Chunk           streamChunk       `json:"chunk"`
	AttachmentPaths map[string]string `json:"nativeAttachmentPaths"`
	Outcome         struct {
		Kind      string `json:"kind"`
		EventType string `json:"eventType"`
		Seq       int64  `json:"seq"`
	} `json:"outcome"`
	Frame *assistantFrame `json:"frame"`
}

func (t *transcript) applyAssistantFrame(raw json.RawMessage, text string) {
	var frame assistantFrame
	if json.Unmarshal(raw, &frame) != nil {
		return
	}
	if frame.Frame != nil {
		frame = *frame.Frame
	}
	t.ensureInitialized()
	if frame.Revision > 0 {
		reset := frame.Type == "start" && frame.Revision == 1 && frame.AttemptID != t.closedAttempt && (t.attempt == nil || frame.AttemptID != t.attempt.id)
		if !reset && frame.Revision <= t.streamRevision {
			return
		}
		t.streamRevision = frame.Revision
	}
	switch frame.Type {
	case "start":
		t.clearAttempt()
		t.attempt = &assistantAttempt{id: frame.AttemptID, turn: frame.Turn, step: frame.Step}
	case "chunk":
		if frame.Chunk.Type == "text-delta" && frame.Chunk.Text == "" {
			frame.Chunk.Text = text
		}
		t.acceptChunk(frame.AttemptID, frame.Index, frame.Chunk, frame.AttachmentPaths)
	case "end":
		if frame.Outcome.Kind == "committed" {
			t.settle(frame.AttemptID, frame.Outcome.Seq)
		} else {
			t.settle(frame.AttemptID, 0)
		}
	}
}
