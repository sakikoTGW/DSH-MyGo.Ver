package trajectory

import (
	"encoding/json"
	"sort"
	"strings"
)

// Ledger owns the durable envelopes independently of the chat projection.
// It is used on its owner's UI loop; callers receive detached event snapshots.
// The zero value is ready for use.
type Ledger struct {
	session    string
	events     map[int64]Event
	hasMore    *bool
	generation uint64
}

// Event is a durable envelope with its inferred turn and step. Raw retains the
// original envelope even after a later surface replacement hides it from chat.
type Event struct {
	Seq       int64           `json:"seq"`
	Time      int64           `json:"time"`
	Type      string          `json:"type"`
	Data      json.RawMessage `json:"data"`
	SurfaceOp json.RawMessage `json:"surfaceOp"`
	Raw       json.RawMessage `json:"-"`
	Turn      int             `json:"-"`
	Step      int             `json:"-"`
}

// Reset starts a new ledger generation, including when session is unchanged.
func (l *Ledger) Reset(session string) {
	*l = Ledger{session: session, events: make(map[int64]Event), generation: l.generation + 1}
}

// Apply accepts a raw envelope or a nested snapshot/event wrapper. Its return
// value reports a session reset so the caller can invalidate its page loader.
// An empty payload has no effect, including on an uninitialized ledger.
func (l *Ledger) Apply(session string, raw json.RawMessage) (reset bool) {
	if len(raw) == 0 {
		return false
	}
	if l.session != session || l.events == nil {
		l.Reset(session)
		reset = true
	}
	l.apply(raw)
	return reset
}

func (l *Ledger) apply(raw json.RawMessage) {
	var wrapper struct {
		Event   json.RawMessage   `json:"event"`
		Records []json.RawMessage `json:"records"`
		Seq     *int64            `json:"seq"`
		Type    string            `json:"type"`
		HasMore *bool             `json:"hasMore"`
	}
	if json.Unmarshal(raw, &wrapper) != nil || wrapper.Type == "transient" {
		return
	}
	if wrapper.HasMore != nil {
		l.SetHasMore(*wrapper.HasMore)
	}
	if len(wrapper.Records) > 0 {
		for _, record := range wrapper.Records {
			l.apply(record)
		}
		return
	}
	if len(wrapper.Event) > 0 {
		l.apply(wrapper.Event)
		return
	}
	var event Event
	if wrapper.Seq == nil || json.Unmarshal(raw, &event) != nil || event.Type == "" {
		return
	}
	// Control snapshots and transient stream records do not own a log sequence.
	if !strings.Contains(event.Type, "/") || strings.HasPrefix(event.Type, "chunkrow/") || event.Type == "assistant/live-chunk" {
		return
	}
	event.Raw = append(json.RawMessage(nil), raw...)
	l.events[event.Seq] = event
}

// Generation identifies the session/reset lifetime for asynchronous page guards.
func (l *Ledger) Generation() uint64 { return l.generation }

// HasMore returns the accepted history hint and whether one has been received.
func (l *Ledger) HasMore() (value, known bool) {
	if l.hasMore == nil {
		return false, false
	}
	return *l.hasMore, true
}

// SetHasMore accepts a history-page completion hint without replacing the log.
func (l *Ledger) SetHasMore(value bool) { l.hasMore = &value }

// EventsOfType returns detached envelopes of one type in sequence order. It
// does not infer turn/step facts or copy payloads belonging to other types.
func (l *Ledger) EventsOfType(eventType string) []Event {
	var result []Event
	for _, event := range l.events {
		if event.Type != eventType {
			continue
		}
		event.Raw = append(json.RawMessage(nil), event.Raw...)
		event.Data = append(json.RawMessage(nil), event.Data...)
		event.SurfaceOp = append(json.RawMessage(nil), event.SurfaceOp...)
		result = append(result, event)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Seq < result[j].Seq })
	return result
}

// Events returns a sequence-ordered snapshot, inferring turn/step facts from
// only the currently loaded durable prefix. It never removes replaced records.
func (l *Ledger) Events() []Event {
	result := make([]Event, 0, len(l.events))
	for _, event := range l.events {
		event.Raw = append(json.RawMessage(nil), event.Raw...)
		event.Data = append(json.RawMessage(nil), event.Data...)
		event.SurfaceOp = append(json.RawMessage(nil), event.SurfaceOp...)
		result = append(result, event)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Seq < result[j].Seq })
	turn, step := -1, 0
	for i := range result {
		var data struct {
			Turn *int `json:"turn"`
			Step int  `json:"step"`
		}
		_ = json.Unmarshal(result[i].Data, &data)
		if result[i].Type == "turn/start" {
			turn, step = -1, 0
		}
		if data.Turn != nil {
			turn = *data.Turn
		}
		if data.Step > 0 {
			step = data.Step
		}
		if result[i].Type == "step/start" && data.Step == 0 {
			step++
		}
		result[i].Turn, result[i].Step = turn, step
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(result[i].Data, &fields)
		if string(fields["turn"]) == "null" {
			result[i].Turn = -1
		}
		if strings.HasPrefix(result[i].Type, "compaction/") {
			result[i].Step = 0
		}
		if result[i].Type == "turn/end" {
			turn, step = -1, 0
		}
	}
	return result
}

// Auxiliary reports whether an envelope has a separate durable-ledger row.
func Auxiliary(eventType string) bool {
	switch eventType {
	case "turn/start", "turn/end", "step/end", "assistant/chunk", "assistant/live-chunk", "assistant/usage", "assistant/attempt":
		return false
	}
	return true
}

const HistoryProgressError = "History page made no backwards progress"

// PagePrecedes reports whether a raw history page contains a numeric cursor
// strictly before the current boundary. Overlapping/invalid rows alone do not.
func PagePrecedes(events []json.RawMessage, before int64) bool {
	for _, raw := range events {
		var event struct {
			Seq *int64 `json:"seq"`
		}
		if json.Unmarshal(raw, &event) == nil && event.Seq != nil && *event.Seq < before {
			return true
		}
	}
	return false
}
