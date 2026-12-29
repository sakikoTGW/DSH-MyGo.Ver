package app

import (
	"maps"
	"strconv"
	"strings"
)

// A disclosure belongs to a recorded turn, not to each run of adjacent tools.
// The transcript is also the source of the trajectory, files and reply actions.
// Fold only the chat projection and keep the original row keys on expansion.
type chatTurnFold struct {
	answer          string
	lastInput       int
	interleaved     bool
	alwaysOpen      bool
	keepProgress    bool
	hasProcess      bool
	hasIntermediate bool
	open            bool
	header          bool
}

// One assistant event may contain several text and image blocks. Their IDs have
// the same sequence prefix regardless of the number of blocks in the event.
func chatReplyEvent(m transcriptMessage) string {
	seq, _, _ := strings.Cut(m.ID, ":")
	return seq
}

func isProcessMessage(m transcriptMessage) bool {
	return m.Kind == "reasoning" || m.Kind == "tool" || m.Role == "tool"
}

// chatMessageVisible mirrors contract/chat-visibility.ts for the projected
// rows: system prompts and permission/team bookkeeping stay out of Chat while
// failed team toggles and every other command remain visible. The transcript
// and trajectory keep their records.
func chatMessageVisible(m transcriptMessage) bool {
	if m.System != nil || m.Kind == "queued" {
		return false
	}
	if m.Command != nil {
		switch m.Command.Name {
		case "permission":
			return false
		case "team":
			if m.Command.Status != "error" {
				selection := strings.TrimSpace(m.Command.Args)
				if selection == "on" || selection == "off" {
					return false
				}
			}
		}
	}
	return true
}

func visibleChatMessages(rows []transcriptMessage) []transcriptMessage {
	for i, row := range rows {
		if !chatMessageVisible(row) {
			visible := make([]transcriptMessage, i, len(rows)-1)
			copy(visible, rows[:i])
			for _, next := range rows[i+1:] {
				if chatMessageVisible(next) {
					visible = append(visible, next)
				}
			}
			return visible
		}
	}
	return rows
}

// chatStepGrouped mirrors presentation-policy.ts stepGrouping: compact and
// standard present every process group, detailed presents historical Turns,
// and verbose never groups. A Turn at the bottom is still current for the
// next-input collapse timing.
func chatStepGrouped(mode string, closed, deferFold, atBottom bool) bool {
	switch mode {
	case "compact", "standard":
		return true
	case "detailed":
		return closed && !(deferFold && atBottom)
	default:
		return false
	}
}

// One projection per active transcript. A scroll, hover or window repaint
// changes no rows. Transcript edits drop the projection, while durable turn
// metadata and presentation choices can change independently of an edit.
type chatProjection struct {
	rows                 []flowRow
	marks                []int
	mode                 string
	finalOnly, deferFold bool
	turnRevision         uint64
	expanded             map[string]bool
}

// A delta can extend a standalone reply or the last reasoning block of
// an active process. Neither changes grouping, keys, or turn marks. Fall
// back for a hidden, folded, replaced or non-tail block.
func (t *transcript) refreshLiveReply(i int) bool {
	if t.chat == nil || len(t.chat.rows) == 0 || i != len(t.rows)-1 {
		return false
	}
	msg := &t.rows[i]
	if !msg.Live || msg.Role != "assistant" || len(msg.Attachments) != 0 || !chatMessageVisible(*msg) {
		return false
	}
	row := &t.chat.rows[len(t.chat.rows)-1]
	if row.contextGroup || row.turnHeader || len(row.messages) == 0 {
		return false
	}
	switch msg.Kind {
	case "text":
		if !row.response || row.process || len(row.messages) != 1 {
			return false
		}
	case "reasoning":
		if !row.process || row.stepClosed || row.turnBody {
			return false
		}
	default:
		return false
	}
	reply := &row.messages[len(row.messages)-1]
	if !reply.Live || reply.ID != msg.ID || reply.Kind != msg.Kind {
		return false
	}
	reply.Text = msg.Text
	return true
}

func (a *desktop) chatRows() []flowRow {
	mode := a.chatTranscriptMode()
	finalOnly := a.chatPreference("foldedReplies") == "final"
	deferFold := a.chatPreference("collapseTiming") == "next-input"
	cached := a.transcript.chat
	if cached != nil && cached.mode == mode && cached.finalOnly == finalOnly && cached.deferFold == deferFold &&
		cached.turnRevision == a.sessionMeta.turnRevision && maps.Equal(cached.expanded, a.expanded) {
		return cached.rows
	}
	rows := a.buildChatRows(mode, finalOnly, deferFold)
	a.transcript.chat = &chatProjection{
		rows: rows, marks: chatTurnMarks(rows), mode: mode, finalOnly: finalOnly, deferFold: deferFold,
		turnRevision: a.sessionMeta.turnRevision, expanded: maps.Clone(a.expanded),
	}
	return rows
}

func (a *desktop) buildChatRows(mode string, finalOnly, deferFold bool) []flowRow {
	visible := visibleChatMessages(a.transcript.rows)
	if mode == "verbose" {
		return chatFlow(visible, false)
	}
	meta := &a.sessionMeta
	// A later question from the user is a hard boundary, even if a running
	// agent accepts an interjection in the same turn. Keep its context visible.
	lastInput, lastTurn := -1, 0
	turns := make(map[int]*chatTurnFold)
	stack := assistantStackContent(visible)
	lastIndexByTurn := make(map[int]int)
	for i, entry := range stack {
		m := entry.message
		if m.Role == "user" || m.TurnTrigger != nil {
			lastInput = i
		}
		if turn, known := meta.turnOfMessage(m); known {
			lastIndexByTurn[turn] = i
		}
		if !isProcessMessage(m) && (m.Role != "assistant" || m.Kind != "text") {
			continue
		}
		turn, known := meta.turnOfMessage(m)
		if !known {
			continue
		}
		lastTurn = turn
		if _, ended := meta.turnEnds[turn]; !ended {
			continue
		}
		fold := turns[turn]
		if fold == nil {
			fold = &chatTurnFold{
				lastInput: lastInput, alwaysOpen: meta.turnStopped[turn] || meta.turnFailed[turn],
				keepProgress: !finalOnly || meta.turnStopped[turn] || meta.turnFailed[turn] || meta.turnMaxTokens[turn],
			}
			turns[turn] = fold
		}
		if fold.lastInput != lastInput || m.Live {
			fold.interleaved = true
		}
		if m.Interrupted {
			fold.keepProgress = true
		}
		if isProcessMessage(m) {
			fold.hasProcess = true
		} else if m.Role == "assistant" && m.Kind == "text" {
			if fold.answer != "" && chatReplyEvent(m) != fold.answer {
				fold.hasIntermediate = true
			}
			if m.Text != "" || len(m.Attachments) != 0 {
				fold.answer = chatReplyEvent(m)
			}
		}
	}
	historical := make(map[int]bool)
	for turn, last := range lastIndexByTurn {
		historical[turn] = last < len(stack)-1
	}

	rows := make([]flowRow, 0, len(stack))
	for _, entry := range stack {
		m := entry.message
		if m.Context == nil {
			if n := len(rows); n > 0 && rows[n-1].contextGroup {
				rows[n-1].stepClosed = true
			}
		}
		if m.Context != nil {
			turn, known := meta.turnOfMessage(m)
			closed := false
			if known {
				_, closed = meta.turnEnds[turn]
				rows, _ = a.ensureChatTurnHeader(rows, turns[turn], turn, lastTurn, lastInput, deferFold, m)
			}
			if fold := turns[turn]; known && fold != nil && fold.header && !fold.open {
				// The whole-Turn disclosure owns every process member while it
				// is folded, including context injections beside tools.
				if n := len(rows); n > 0 && rows[n-1].contextGroup {
					rows[n-1].stepClosed = true
				}
				continue
			}
			grouped := known && chatStepGrouped(mode, closed, deferFold, !historical[turn])
			if grouped {
				if n := len(rows); n > 0 && rows[n-1].contextGroup {
					if previous, ok := a.processTurn(rows[n-1].messages); ok && previous == turn {
						rows[n-1].messages = append(rows[n-1].messages, m)
						continue
					}
					rows[n-1].stepClosed = true
				}
				rows = append(rows, flowRow{key: entry.key, messages: []transcriptMessage{m}, contextGroup: true})
			} else {
				rows = appendChatRow(rows, entry, false, false)
			}
			continue
		}
		if m.StoppedTurn != 0 {
			if fold := turns[m.StoppedTurn]; fold != nil && fold.header {
				continue
			}
		}
		process := isProcessMessage(m)
		isReply := m.Role == "assistant" && m.Kind == "text"
		turn, known := meta.turnOfMessage(m)
		fold := turns[turn]
		if known && fold != nil && !fold.interleaved {
			var needsHeader bool
			rows, needsHeader = a.ensureChatTurnHeader(rows, fold, turn, lastTurn, lastInput, deferFold, m)
			if process {
				if !needsHeader {
					rows = appendChatRow(rows, entry, true, false)
				} else if fold.open {
					// Detailed keeps the latest completed Turn flat for
					// next-input timing; the outer disclosure still owns the
					// fold. Other grouped Turns show ChatGroupSeat headers.
					if chatStepGrouped(mode, true, deferFold, !historical[turn]) {
						rows = appendChatRow(rows, entry, true, true)
					} else {
						rows = appendChatRow(rows, entry, true, false)
						rows[len(rows)-1].stepFlat = true
					}
				}
				continue
			}
			if isReply {
				hideIntermediate := !fold.keepProgress && fold.hasIntermediate && chatReplyEvent(m) != fold.answer
				if hideIntermediate && !fold.open {
					continue
				}
				rows = appendChatRow(rows, entry, false, false)
				continue
			}
		}
		rows = appendChatRow(rows, entry, process, false)
	}
	if n := len(rows); n > 0 {
		last := &rows[n-1]
		if last.contextGroup {
			if turn, ok := a.processTurn(last.messages); ok {
				if _, closed := meta.turnEnds[turn]; closed {
					last.stepClosed = true
				}
			}
		}
	}
	return a.prepareChatStepRows(mode, deferFold, rows)
}

// ensureChatTurnHeader inserts the whole-Turn control at the first process
// evidence (reasoning, a tool, or a context member that follows evidence).
func (a *desktop) ensureChatTurnHeader(rows []flowRow, fold *chatTurnFold, turn, lastTurn, lastInput int, deferFold bool, representative transcriptMessage) ([]flowRow, bool) {
	if fold == nil {
		return rows, false
	}
	needsHeader := fold.hasProcess || (!fold.keepProgress && fold.hasIntermediate)
	if fold.interleaved || !needsHeader {
		return rows, false
	}
	if !fold.header {
		key := "turn:" + strconv.Itoa(turn)
		open, chosen := a.expanded["process:"+key]
		if !chosen {
			open = deferFold && lastTurn == turn && fold.lastInput == lastInput
		}
		if fold.alwaysOpen {
			open = true
		}
		fold.open, fold.header = open, true
		rows = append(rows, flowRow{key: key, process: true, turnHeader: true, open: open, messages: []transcriptMessage{representative}})
	}
	return rows, true
}

// prepareChatStepRows projects visible process runs into ChatGroupSeat rows.
// Groups start collapsed, as ChatGroupSeat's own disclosure does. Consecutive
// members of the same Turn share one group, so a context injection beside a
// tool reads as the tool's step title instead of pretending to be a
// context-only group. Detailed keeps its flat rows in their own current Turn.
func (a *desktop) prepareChatStepRows(mode string, deferFold bool, rows []flowRow) []flowRow {
	for i := range rows {
		row := &rows[i]
		if row.stepFlat {
			continue
		}
		if row.turnBody {
			row.stepClosed = true
			row.stepGroup = true
			continue
		}
		if row.turnHeader || row.stepGroup {
			continue
		}
		if row.contextGroup {
			row.stepGroup = true
			continue
		}
		if !row.process {
			continue
		}
		turn, known := a.processTurn(row.messages)
		if !known {
			continue
		}
		grouped := mode == "compact" || mode == "standard"
		if mode == "detailed" {
			_, ended := a.sessionMeta.turnEnds[turn]
			grouped = ended && !(deferFold && i == len(rows)-1)
		}
		if grouped {
			row.stepGroup = true
			if _, ended := a.sessionMeta.turnEnds[turn]; ended {
				row.stepClosed = true
			}
		}
	}
	// A run emits at most as many rows as it consumed.
	merged := rows[:0]
	for i := 0; i < len(rows); {
		turn, known := a.processTurn(rows[i].messages)
		if !known || !(rows[i].stepGroup || rows[i].turnBody || rows[i].contextGroup) {
			merged = append(merged, rows[i])
			i++
			continue
		}
		j := i
		hasContext, hasProcess := false, false
		for j < len(rows) {
			next := rows[j]
			nextTurn, nextKnown := a.processTurn(next.messages)
			if !nextKnown || nextTurn != turn || !(next.stepGroup || next.turnBody || next.contextGroup) {
				break
			}
			for _, message := range next.messages {
				if message.Context != nil {
					hasContext = true
				}
				if isProcessMessage(message) {
					hasProcess = true
				}
			}
			j++
		}
		if hasContext && hasProcess && j-i > 1 {
			var messages []transcriptMessage
			for _, member := range rows[i:j] {
				messages = append(messages, member.messages...)
			}
			_, ended := a.sessionMeta.turnEnds[turn]
			closed := ended || j < len(rows)
			merged = append(merged, flowRow{
				key: rows[i].key, messages: messages, stepGroup: true, process: true,
				stepClosed: closed,
			})
		} else {
			merged = append(merged, rows[i:j]...)
		}
		i = j
	}
	clear(rows[len(merged):])
	// A live group followed by another row has been closed by that boundary,
	// even though its Turn is still open. Keep only the trailing group live.
	for i := range merged {
		row := &merged[i]
		if !row.stepGroup || row.stepClosed {
			continue
		}
		if turn, ok := a.processTurn(row.messages); ok {
			if _, ended := a.sessionMeta.turnEnds[turn]; ended || i < len(merged)-1 {
				row.stepClosed = true
			}
		}
	}
	return merged
}

func appendChatRow(rows []flowRow, entry assistantStackRow, process, turnBody bool) []flowRow {
	m := entry.message
	if n := len(rows); process && n > 0 && rows[n-1].process && !rows[n-1].turnHeader && rows[n-1].turnBody == turnBody {
		rows[n-1].messages = append(rows[n-1].messages, m)
		return rows
	}
	return append(rows, flowRow{key: entry.key, messages: []transcriptMessage{m}, process: process, turnBody: turnBody, response: m.Role == "assistant" && m.Kind == "text"})
}
