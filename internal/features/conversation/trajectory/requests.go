package trajectory

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Request is one historical assistant or compaction request. Its prompt contains
// only facts reconstructed at that request's place in the loaded durable log.
type Request struct {
	Number                             int
	Key, Purpose, Status               string
	Seq, ResultSeq, Started, Completed int64
	Turn, Step                         int
	RetryCount, RetryLimit             int
	RetryDelayMS                       int64
	LastError                          string
	Usage                              json.RawMessage
	Prompt, Previous                   json.RawMessage
	Raw                                []json.RawMessage
}

func promptJSON(system string, config, tools json.RawMessage) json.RawMessage {
	value := map[string]any{"system": system}
	if json.Valid(config) {
		value["config"] = config
	}
	if json.Valid(tools) {
		value["tools"] = tools
	}
	raw, _ := json.Marshal(value)
	return raw
}

func MessageText(raw json.RawMessage) string {
	var value struct {
		Message json.RawMessage `json:"message"`
		Text    string          `json:"text"`
		Summary string          `json:"summary"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &value) != nil {
		return string(raw)
	}
	if len(value.Message) > 0 {
		return MessageText(value.Message)
	}
	parts := []string{}
	for _, block := range value.Content {
		if block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return firstNonempty(strings.Join(parts, "\n"), value.Text, value.Summary)
}

func assistantUsage(raw json.RawMessage) json.RawMessage {
	var data map[string]json.RawMessage
	if json.Unmarshal(raw, &data) != nil {
		return nil
	}
	for _, key := range []string{"usage", "tokenUsage"} {
		if usage := data[key]; isJSONObject(usage) {
			return append(json.RawMessage(nil), usage...)
		}
	}
	var message map[string]json.RawMessage
	if json.Unmarshal(data["message"], &message) == nil {
		for _, key := range []string{"usage", "tokenUsage"} {
			if usage := message[key]; isJSONObject(usage) {
				return append(json.RawMessage(nil), usage...)
			}
		}
	}
	return nil
}

func projectRetry(request *Request, raw json.RawMessage, eventType string) {
	var data map[string]json.RawMessage
	if json.Unmarshal(raw, &data) != nil {
		return
	}
	if nested, ok := data["retry"]; ok && isJSONObject(nested) {
		_ = json.Unmarshal(nested, &data)
	}
	request.RetryCount = firstInt(data, request.RetryCount+1, "retryCount", "retry", "count", "attempt", "attemptNumber", "retries")
	request.RetryLimit = firstInt(data, request.RetryLimit, "retryLimit", "maxRetries", "maxAttempts", "limit")
	request.RetryDelayMS = int64(firstInt(data, int(request.RetryDelayMS), "delayMs", "retryDelayMs", "retryAfterMs", "backoffMs"))
	if request.RetryDelayMS == 0 {
		request.RetryDelayMS = int64(firstInt(data, int(request.RetryDelayMS), "delay", "retryAfter"))
	}
	request.LastError = firstString(data, request.LastError, "lastError", "error", "failure", "message", "reason")
	if eventType == "llm/retry-started" && request.RetryCount == 0 {
		request.RetryCount = 1
	}
}

func firstInt(data map[string]json.RawMessage, fallback int, keys ...string) int {
	for _, key := range keys {
		var value int
		if len(data[key]) > 0 && json.Unmarshal(data[key], &value) == nil {
			return value
		}
	}
	return fallback
}

func firstString(data map[string]json.RawMessage, fallback string, keys ...string) string {
	for _, key := range keys {
		raw := data[key]
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var text string
		if json.Unmarshal(raw, &text) == nil && text != "" {
			return text
		}
		var nested map[string]json.RawMessage
		if json.Unmarshal(raw, &nested) == nil {
			for _, nestedKey := range []string{"message", "reason", "code"} {
				if json.Unmarshal(nested[nestedKey], &text) == nil && text != "" {
					return text
				}
			}
		}
	}
	return fallback
}

func isJSONObject(raw json.RawMessage) bool {
	var value map[string]json.RawMessage
	return len(raw) > 0 && json.Unmarshal(raw, &value) == nil && value != nil
}

// Requests rebuilds historical request prompts in sequence order, so
// prepending history can supply a header without borrowing the current schema.
func Requests(events []Event) []Request {
	requests := []Request{}
	byKey := map[string]int{}
	current := -1
	var config, tools json.RawMessage
	previous := map[string]json.RawMessage{}
	systemSections := map[int64]string{}
	replacements := map[int64]int64{}
	uncertain := false
	systemKnown := len(events) > 0 && events[0].Seq == 0
	snapshotPrompt := func() json.RawMessage {
		positions := []int64{}
		for at := range systemSections {
			positions = append(positions, at)
		}
		sort.Slice(positions, func(i, j int) bool { return positions[i] < positions[j] })
		parts := []string{}
		for _, at := range positions {
			if systemSections[at] != "" {
				parts = append(parts, systemSections[at])
			}
		}
		raw := promptJSON(strings.Join(parts, "\n\n"), config, tools)
		if uncertain || !systemKnown {
			var value map[string]any
			_ = json.Unmarshal(raw, &value)
			value["system"] = nil
			raw = jsonBytes(value)
		}
		return raw
	}
	add := func(event Event, purpose, key string) int {
		request := Request{Number: len(requests) + 1, Key: key, Purpose: purpose, Status: "running", Seq: event.Seq, Started: event.Time, Turn: event.Turn, Step: event.Step, Prompt: snapshotPrompt(), Previous: previous[purpose], Raw: []json.RawMessage{event.Raw}}
		if purpose == "compaction" {
			request.Step = 0
			request.Prompt = jsonBytes(map[string]any{"config": map[string]any{"purpose": "compaction"}, "system": nil})
		}
		requests = append(requests, request)
		index := len(requests) - 1
		byKey[key] = index
		return index
	}
	finish := func(index int, event Event) {
		request := &requests[index]
		if request.Completed == 0 {
			request.Completed = event.Time
		}
		if request.Status == "running" {
			request.Status = "complete"
		}
		request.Raw = append(request.Raw, event.Raw)
		var data struct {
			Error  json.RawMessage `json:"error"`
			Reason json.RawMessage `json:"reason"`
		}
		_ = json.Unmarshal(event.Data, &data)
		if (len(data.Error) > 0 && string(data.Error) != "null") || strings.Contains(string(data.Reason), "error") || strings.Contains(string(data.Reason), "aborted") {
			request.Status = "error"
		}
		previous[request.Purpose] = append(json.RawMessage(nil), request.Prompt...)
	}
	for _, event := range events {
		position := event.Seq
		if len(event.SurfaceOp) > 0 && string(event.SurfaceOp) != "\"append\"" && string(event.SurfaceOp) != "null" {
			var op struct {
				Start int64 `json:"startSeq"`
				End   int64 `json:"endSeq"`
			}
			if json.Unmarshal(event.SurfaceOp, &op) == nil {
				lo, hi := op.Start, op.End
				if at, ok := replacements[lo]; ok {
					lo = at
				}
				if at, ok := replacements[hi]; ok {
					hi = at
				}
				if len(events) > 0 && (lo < events[0].Seq || hi < events[0].Seq) {
					uncertain = true
				}
				position = lo
				for at := range systemSections {
					if at >= lo && at <= hi {
						delete(systemSections, at)
					}
				}
				for seq, at := range replacements {
					if at >= lo && at <= hi {
						delete(replacements, seq)
					}
				}
				replacements[event.Seq] = position
			}
		}
		assistantKey := fmt.Sprintf("assistant:%d:%d", event.Turn, event.Step)
		compactKey := compactionKey(event)
		switch event.Type {
		case "system/message":
			systemSections[position] = MessageText(event.Data)
			systemKnown = true
			if current >= 0 && requests[current].Status == "running" {
				requests[current].Raw = append(requests[current].Raw, event.Raw)
			}
		case "request/header":
			var data struct {
				Header struct {
					Config json.RawMessage `json:"config"`
					Tools  json.RawMessage `json:"tools"`
				} `json:"header"`
			}
			if json.Unmarshal(event.Data, &data) == nil {
				if len(data.Header.Config) > 0 {
					config = append(json.RawMessage(nil), data.Header.Config...)
				}
				if len(data.Header.Tools) > 0 {
					tools = append(json.RawMessage(nil), data.Header.Tools...)
				}
			}
			if current >= 0 && requests[current].Status == "running" {
				requests[current].Raw = append(requests[current].Raw, event.Raw)
			}
		case "step/start":
			current = add(event, "assistant", assistantKey)
		case "assistant/message":
			index, ok := byKey[assistantKey]
			if !ok {
				index = add(event, "assistant", assistantKey)
			}
			current = index
			requests[index].ResultSeq = event.Seq
			requests[index].Completed = event.Time
			requests[index].Status = "complete"
			requests[index].Usage = assistantUsage(event.Data)
			if len(requests[index].Raw) == 0 || requests[index].Seq != event.Seq {
				requests[index].Raw = append(requests[index].Raw, event.Raw)
			}
		case "step/end":
			if index, ok := byKey[assistantKey]; ok {
				requests[index].Prompt = snapshotPrompt()
				finish(index, event)
			}
		case "assistant/retry", "llm/retry", "llm/retry-started", "assistant/usage", "assistant/attempt":
			index := current
			if keyed, ok := byKey[assistantKey]; ok {
				index = keyed
			}
			if index >= 0 {
				request := &requests[index]
				request.Raw = append(request.Raw, event.Raw)
				if event.Type == "assistant/retry" || event.Type == "llm/retry" || event.Type == "llm/retry-started" {
					projectRetry(request, event.Data, event.Type)
				}
			}
		case "compaction/start":
			add(event, "compaction", compactKey)
		case "compaction/summary":
			if index, ok := byKey[compactKey]; ok {
				request := &requests[index]
				request.ResultSeq = event.Seq
				request.Raw = append(request.Raw, event.Raw)
				var data map[string]any
				_ = json.Unmarshal(event.Data, &data)
				config := map[string]any{"purpose": "compaction"}
				for _, key := range []string{"provider", "model", "maxTokens"} {
					if value, ok := data[key]; ok {
						config[key] = value
					}
				}
				request.Prompt = jsonBytes(map[string]any{"config": config, "system": nil, "summary": data["summary"], "usage": data["usage"], "rawOutput": data["rawOutput"]})
			}
		case "compaction/end":
			if index, ok := byKey[compactKey]; ok {
				finish(index, event)
			}
		case "turn/end", "session/end-seed":
			for i := range requests {
				if requests[i].Status == "running" && (event.Type == "session/end-seed" || requests[i].Turn == event.Turn) {
					requests[i].Status = "interrupted"
					requests[i].Completed = event.Time
				}
			}
		}
		if current >= 0 && requests[current].Status == "running" {
			requests[current].Prompt = snapshotPrompt()
		}
	}
	return requests
}

func compactionKey(event Event) string {
	var data struct {
		ID     string `json:"compactionId"`
		Source struct {
			ID string `json:"compactionId"`
		} `json:"source"`
	}
	_ = json.Unmarshal(event.Data, &data)
	return "compaction:" + firstNonempty(data.ID, data.Source.ID, strconv.FormatInt(event.Seq, 10))
}

// RequestIndexForEvent prefers a recorded compaction key before assistant lookup.
// Its result is an index into the supplied request slice, or -1 when unmatched.
func RequestIndexForEvent(requests []Request, event Event) int {
	if strings.HasPrefix(event.Type, "compaction/") || strings.Contains(string(event.Data), "compact-checkpoint") {
		key := compactionKey(event)
		for i := range requests {
			if requests[i].Key == key {
				return i
			}
		}
	}
	return RequestIndex(requests, event.Seq, event.Turn, event.Step)
}

func RequestIndex(requests []Request, seq int64, turn, step int) int {
	for i := len(requests) - 1; i >= 0; i-- {
		request := &requests[i]
		if request.Seq <= seq && request.Turn == turn && request.Purpose == "assistant" && request.Step == step {
			return i
		}
	}
	return -1
}

func jsonBytes(value any) json.RawMessage {
	raw, _ := json.Marshal(value)
	return raw
}

func firstNonempty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
