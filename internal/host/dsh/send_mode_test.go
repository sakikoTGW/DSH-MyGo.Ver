package dsh

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type sdkFixtureMessage struct {
	Role    string
	Content json.RawMessage
}

// The provider may coalesce adjacent user messages into one content array.
// Drop the synthetic time block, keeping real text, images and tool results.
func sdkFixtureLastUserContent(messages []sdkFixtureMessage) string {
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if message.Role != "user" {
			continue
		}
		var blocks []json.RawMessage
		if json.Unmarshal(message.Content, &blocks) != nil {
			if !strings.Contains(string(message.Content), "Time sampled while preparing turn ") {
				return string(message.Content)
			}
			continue
		}
		kept := make([]json.RawMessage, 0, len(blocks))
		for _, block := range blocks {
			var text struct{ Type, Text string }
			if json.Unmarshal(block, &text) == nil && text.Type == "text" && strings.Contains(text.Text, "Time sampled while preparing turn ") {
				continue
			}
			kept = append(kept, block)
		}
		if len(kept) > 0 {
			raw, _ := json.Marshal(kept)
			return string(raw)
		}
	}
	return ""
}

func TestSendWithModeRejectsUnknownDelivery(t *testing.T) {
	var client *Client
	for _, mode := range []string{"", "interrupt", "QUEUE", " steer"} {
		sdkRequestError(t, client.SendWithMode(context.Background(), "session", "prompt", mode), "native/bad-request")
	}
}

// Only the model transport is a local double. The installed SDK owns the live
// inbox: steering must run at the next step of the current turn, while queue
// input waits for a new turn.
func TestInstalledSDKSendWithModeWhileRunning(t *testing.T) {
	testInstalledSDKBusyTurn(t, false)
}

// The queue arrow moves a pending message into the current turn without
// resubmitting it. Observe that handoff while the first model step is blocked.
func TestInstalledSDKQueueSteerWhileRunning(t *testing.T) {
	testInstalledSDKBusyTurn(t, true)
}

func testInstalledSDKBusyTurn(t *testing.T, steerFromQueue bool) {
	t.Helper()
	ctx, cfg := sdkTestConfig(t)
	const first, queued, steered = "native-mode-start", "native-mode-queued", "native-mode-steered"
	started := make(chan string, 8)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		var payload struct {
			Model    string
			Stream   bool
			Messages []sdkFixtureMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Messages) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !payload.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"msg_fixture_title","type":"message","role":"assistant","model":%q,"content":[{"type":"text","text":"Local fixture"}],"stop_reason":"end_turn","usage":{"input_tokens":4,"output_tokens":2}}`, payload.Model)
			return
		}
		last := sdkFixtureLastUserContent(payload.Messages)
		label := "title"
		if !strings.Contains(last, "Generate the session title") {
			switch {
			case strings.Contains(last, queued):
				label = queued
			case strings.Contains(last, steered):
				label = steered
			case strings.Contains(last, first):
				label = first
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		emit := func(kind string, fields map[string]any) {
			fields["type"] = kind
			raw, _ := json.Marshal(fields)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, raw)
			w.(http.Flusher).Flush()
		}
		emit("message_start", map[string]any{"message": map[string]any{"id": "msg_native_send_mode", "type": "message", "role": "assistant", "model": payload.Model, "content": []any{}, "stop_reason": nil, "usage": map[string]int{"input_tokens": 20, "output_tokens": 0}}})
		emit("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		if label != "title" {
			started <- label
		}
		if label == first {
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		emit("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": "reply: " + label}})
		emit("content_block_stop", map[string]any{"index": 0})
		emit("message_delta", map[string]any{"delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 8}})
		emit("message_stop", map[string]any{})
	}))
	defer model.Close()
	defer unblock()
	t.Setenv("DEEPSEEK_BASE_URL", model.URL)
	t.Setenv("DEEPSEEK_API_KEY", "local-send-mode-fixture-not-a-real-key")
	cfg.ManagementStateDir, cfg.Administration, cfg.InheritProviderCredentials = "", false, true
	client := sdkTestClient(t, ctx, cfg)
	defer client.Close()
	session, err := client.Create(ctx, cfg.WorkingDirectory)
	if err != nil {
		t.Fatal(err)
	}
	sdkCall[json.RawMessage](t, ctx, client, "session", "selectModel", map[string]string{"sessionId": session.ID, "provider": "deepseek-official", "model": "deepseek-flash"})
	if err := client.Send(ctx, session.ID, first); err != nil {
		t.Fatal(err)
	}
	next := func(want string) {
		t.Helper()
		select {
		case got := <-started:
			if got != want {
				t.Fatalf("next model step = %q; want %q", got, want)
			}
		case <-time.After(8 * time.Second):
			drain := true
			for drain {
				select {
				case event, open := <-client.Events():
					if !open {
						drain = false
						break
					}
					if event.SessionID == session.ID && (event.Type == "error" || strings.HasPrefix(event.Type, "turn/") || event.Type == "agent/inbox/spliced") {
						t.Logf("SDK boundary %s: error=%v raw=%s", event.Type, event.Error, event.Raw)
					}
				default:
					drain = false
				}
			}
			t.Fatalf("no model step for %s", want)
		}
	}
	next(first)
	rpcID := randomID()
	for _, delivery := range []struct{ prompt, mode string }{{queued, "queue"}, {steered, "steer"}} {
		admission, cancel := context.WithTimeout(ctx, 3*time.Second)
		var err error
		if steerFromQueue && delivery.mode == "steer" {
			err = client.SendPromptWithID(admission, session.ID, delivery.prompt, "queue", nil, rpcID)
		} else {
			err = client.SendWithMode(admission, session.ID, delivery.prompt, delivery.mode)
		}
		cancel()
		if err != nil {
			t.Fatalf("busy %s admission: %v", delivery.mode, err)
		}
	}
	type input struct {
		ID     string
		Source struct{ RPCID string }
	}
	var moved input
	waitingForMove := steerFromQueue
	if !waitingForMove {
		unblock()
	}
	turn, step := 0, 0
	observed := map[string]int{}
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event, open := <-client.Events():
			if !open {
				t.Fatal("SDK event stream closed before both turns ended")
			}
			if event.SessionID != session.ID {
				continue
			}
			switch event.Type {
			case "projection":
				if !waitingForMove {
					continue
				}
				var frame struct {
					Key   string
					Value map[string][]input
				}
				if json.Unmarshal(event.Raw, &frame) != nil || frame.Key != "inbox" {
					continue
				}
				waiting := frame.Value["next-turn"]
				if moved.ID == "" {
					for _, row := range waiting {
						if row.Source.RPCID == rpcID {
							moved = row
							if err := client.UpdateQueue(ctx, session.ID, row.ID, map[string]any{"kind": "steer"}); err != nil {
								t.Fatal(err)
							}
						}
					}
				} else if slices.Contains(frame.Value["next-step"], moved) {
					if len(waiting) != 1 || slices.Contains(waiting, moved) {
						t.Fatalf("steering changed the wrong queue row: %s", event.Raw)
					}
					waitingForMove = false
					unblock()
				}
			case "turn/start":
				turn++
				step = 0
			case "step/start":
				step++
			case "user/message":
				for _, prompt := range []string{first, queued, steered} {
					if strings.Contains(event.Text, prompt) {
						if observed[prompt] != 0 {
							t.Fatalf("duplicate durable user message: %s", prompt)
						}
						if prompt == steered && steerFromQueue {
							var msg struct{ Data input }
							if waitingForMove || json.Unmarshal(event.Raw, &msg) != nil || msg.Data != moved || step != 2 {
								t.Fatalf("wrong steered identity or step %d: %s", step, event.Raw)
							}
						}
						observed[prompt] = turn
					}
				}
			case "turn/end":
				if turn == 2 {
					next(steered)
					next(queued)
					if observed[first] != 1 || observed[steered] != 1 || observed[queued] != 2 {
						t.Fatalf("official queue/steer turn boundaries = %v", observed)
					}
					return
				}
			}
		case <-timer.C:
			t.Fatalf("missing queue/step handoff: moved=%+v turn=%d step=%d observed=%v", moved, turn, step, observed)
		}
	}
}
