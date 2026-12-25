package app

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"dsh-mygo/internal/features/conversation/trajectory"
)

// The feature owns durable state; the private records below adapt its snapshots
// to the existing trajectory view without widening the desktop/UI boundary.
type trajectoryLogState = trajectory.Ledger

type trajectoryDurableEvent struct {
	Seq        int64           `json:"seq"`
	Time       int64           `json:"time"`
	Type       string          `json:"type"`
	Data       json.RawMessage `json:"data"`
	SurfaceOp  json.RawMessage `json:"surfaceOp"`
	raw        json.RawMessage
	turn, step int
}

type trajectoryRequestRecord struct {
	number                             int
	key, purpose, status               string
	seq, resultSeq, started, completed int64
	turn, step                         int
	retryCount, retryLimit             int
	retryDelayMS                       int64
	lastError                          string
	usage                              json.RawMessage
	prompt, previous                   json.RawMessage
	raw                                []json.RawMessage
}

func (a *desktop) resetTrajectoryLog() {
	a.trajectoryLog.Reset(a.sessionID)
	a.trajectorySession = ""
}

func (a *desktop) applyTrajectoryEvent(raw json.RawMessage) {
	if a.trajectoryLog.Apply(a.sessionID, raw) {
		a.trajectorySession = ""
	}
}

func trajectoryFeatureEvent(event trajectoryDurableEvent) trajectory.Event {
	return trajectory.Event{
		Seq: event.Seq, Time: event.Time, Type: event.Type,
		Data: event.Data, SurfaceOp: event.SurfaceOp,
		Raw: event.raw, Turn: event.turn, Step: event.step,
	}
}

func (a *desktop) trajectoryDurableEvents() []trajectoryDurableEvent {
	events := a.trajectoryLog.Events()
	result := make([]trajectoryDurableEvent, len(events))
	for i, event := range events {
		result[i] = trajectoryDurableEvent{
			Seq: event.Seq, Time: event.Time, Type: event.Type,
			Data: event.Data, SurfaceOp: event.SurfaceOp,
			raw: event.Raw, turn: event.Turn, step: event.Step,
		}
	}
	return result
}

func trajectoryRequests(events []trajectoryDurableEvent) []trajectoryRequestRecord {
	facts := make([]trajectory.Event, len(events))
	for i, event := range events {
		facts[i] = trajectoryFeatureEvent(event)
	}
	requests := trajectory.Requests(facts)
	result := make([]trajectoryRequestRecord, len(requests))
	for i, request := range requests {
		result[i] = trajectoryRequestRecord{
			number: request.Number, key: request.Key, purpose: request.Purpose, status: request.Status,
			seq: request.Seq, resultSeq: request.ResultSeq, started: request.Started, completed: request.Completed,
			turn: request.Turn, step: request.Step, retryCount: request.RetryCount, retryLimit: request.RetryLimit,
			retryDelayMS: request.RetryDelayMS, lastError: request.LastError, usage: request.Usage,
			prompt: request.Prompt, previous: request.Previous, raw: request.Raw,
		}
	}
	return result
}

func trajectoryFeatureRequests(requests []trajectoryRequestRecord) []trajectory.Request {
	result := make([]trajectory.Request, len(requests))
	for i, request := range requests {
		result[i] = trajectory.Request{Key: request.key, Purpose: request.purpose, Seq: request.seq, Turn: request.turn, Step: request.step}
	}
	return result
}

// Resolve the feature's index into the original view slice, preserving request
// pointer identity across the existing row/inspector pipeline.
func trajectoryRequestAt(requests []trajectoryRequestRecord, index int) *trajectoryRequestRecord {
	if index < 0 || index >= len(requests) {
		return nil
	}
	return &requests[index]
}

func trajectoryEventMessageText(raw json.RawMessage) string { return trajectory.MessageText(raw) }
func trajectoryDurableAuxiliary(event trajectoryDurableEvent) bool {
	return trajectory.Auxiliary(event.Type)
}

func (a *desktop) trajectorySourceEvents() []trajectoryEvent {
	messages := append(append([]transcriptMessage{}, a.trajectoryOlder...), a.transcript.rows...)
	durable := a.trajectoryDurableEvents()
	requests := trajectoryRequests(durable)
	requestFacts := trajectoryFeatureRequests(requests)
	if len(durable) > 0 {
		projected := transcript{}
		for _, event := range durable {
			projected.applyDurable(trajectoryProjectionRaw(event))
		}
		seenIDs := map[string]bool{}
		merged := append([]transcriptMessage{}, projected.rows...)
		for _, message := range merged {
			seenIDs[message.ID] = true
		}
		for _, message := range messages {
			if !seenIDs[message.ID] {
				merged = append(merged, message)
				seenIDs[message.ID] = true
			}
		}
		messages = merged
	}
	bySeq := make(map[int64]trajectoryDurableEvent, len(durable))
	calls := map[string][]trajectoryDurableEvent{}
	for _, event := range durable {
		bySeq[event.Seq] = event
		var data struct {
			CallID    string `json:"callId"`
			SubCallID string `json:"subCallId"`
			ID        string `json:"id"`
			Message   struct {
				CallID     string `json:"callId"`
				ToolCallID string `json:"toolCallId"`
				Content    []struct {
					Type string `json:"type"`
					ID   string `json:"id"`
				} `json:"content"`
			} `json:"message"`
		}
		_ = json.Unmarshal(event.Data, &data)
		callID := firstNonempty(data.SubCallID, data.CallID, data.ID, data.Message.CallID, data.Message.ToolCallID)
		if event.Type == "assistant/message" {
			for _, block := range data.Message.Content {
				if block.Type == "tool-call" && block.ID != "" {
					calls[block.ID] = append(calls[block.ID], event)
				}
			}
		}
		if strings.HasPrefix(event.Type, "tool/") && callID != "" {
			calls[callID] = append(calls[callID], event)
		}
	}
	result := make([]trajectoryEvent, 0, len(messages)+len(durable))
	seen := map[int64]bool{}
	for i, message := range messages {
		// The system-prompt row is a chat presentation of the request header,
		// not a durable ledger event: the ledger must not carry a row without a
		// raw event.
		if message.System != nil {
			continue
		}
		turn, known := a.sessionMeta.turnOfMessage(message)
		if !known {
			turn = -1
		}
		event := trajectoryEvent{message: message, turn: turn, step: a.sessionMeta.stepOfMessage(message), index: i}
		seq, err := strconv.ParseInt(trajectorySeq(message), 10, 64)
		if err == nil {
			if raw, ok := bySeq[seq]; ok {
				event.seq, event.at, event.raw, event.turn, event.step = raw.Seq, raw.Time, []json.RawMessage{raw.raw}, raw.turn, raw.step
				seen[seq] = true
			}
		}
		if message.Tool != nil {
			for _, raw := range calls[message.Tool.CallID] {
				if len(event.raw) == 0 {
					event.seq, event.at, event.turn, event.step = raw.Seq, raw.Time, raw.turn, raw.step
				}
				event.raw = append(event.raw, raw.raw)
				seen[raw.Seq] = true
			}
		}
		event.request = trajectoryRequestAt(requests, trajectory.RequestIndex(requestFacts, event.seq, event.turn, event.step))
		if source, ok := bySeq[event.seq]; ok && len(event.raw) > 0 {
			event.request = trajectoryRequestAt(requests, trajectory.RequestIndexForEvent(requestFacts, trajectoryFeatureEvent(source)))
		}
		result = append(result, event)
	}
	for _, raw := range durable {
		if seen[raw.Seq] || !trajectoryDurableAuxiliary(raw) {
			continue
		}
		text := trajectoryEventMessageText(raw.Data)
		attachments := trajectoryDurableAttachments(raw)
		if text == "" && len(attachments) == 0 {
			text = string(raw.Data)
		}
		label := raw.Type
		message := transcriptMessage{ID: fmt.Sprintf("durable:%d", raw.Seq), Role: "system", Kind: raw.Type, Label: label, Text: text,
			Attachments: attachments}
		// A superseded message is absent from chat but still belongs to the ledger.
		if raw.Type == "user/message" || raw.Type == "assistant/message" {
			message.Role = strings.TrimSuffix(raw.Type, "/message")
			message.Kind = "text"
		}
		result = append(result, trajectoryEvent{message: message, turn: raw.turn, step: raw.step, index: len(result), seq: raw.Seq, at: raw.Time, raw: []json.RawMessage{raw.raw}, request: trajectoryRequestAt(requests, trajectory.RequestIndexForEvent(requestFacts, trajectoryFeatureEvent(raw)))})
	}
	// Durable ordering is independent of grouping in the display transcript.
	sort.SliceStable(result, func(i, j int) bool {
		if len(result[i].raw) > 0 && len(result[j].raw) > 0 {
			return result[i].seq < result[j].seq
		}
		if len(result[i].raw) > 0 {
			return true
		}
		return false
	})
	return result
}

const officialHistoryProgressError = trajectory.HistoryProgressError

func trajectoryPagePrecedes(events []json.RawMessage, before int64) bool {
	return trajectory.PagePrecedes(events, before)
}

func trajectoryEventRaw(event trajectoryEvent) string {
	if len(event.raw) == 1 {
		return trajectoryPrettyJSON(event.raw[0])
	}
	if len(event.raw) > 1 {
		raw, _ := json.Marshal(event.raw)
		return trajectoryPrettyJSON(raw)
	}
	return trajectoryRawEvent(event.message)
}

func trajectoryEventTimestamp(a *desktop, event trajectoryEvent) (int64, bool) {
	if len(event.raw) > 0 {
		return event.at, true
	}
	return a.messageTimestamp(event.message)
}
