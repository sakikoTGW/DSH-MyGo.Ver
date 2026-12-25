package dsh

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestInstalledSDKQueueUpdate proves the queue dock's data path against the
// real installed Host. Editing and removing a second, identical prompt must
// preserve the first prompt's image through to the model transport.
func TestInstalledSDKQueueUpdate(t *testing.T) {
	ctx, cfg := sdkTestConfig(t)
	const first, queued = "native-queue-first", "native-queue-visible"
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(picture.Bytes())
	delivered := make(chan bool, 1)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		var payload struct {
			Model    string
			Messages []struct {
				Content json.RawMessage
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Messages) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		last := string(payload.Messages[len(payload.Messages)-1].Content)
		isFirst := strings.Contains(last, first)
		if strings.Contains(last, queued) {
			select {
			case delivered <- strings.Contains(last, encoded):
			default:
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		emit := func(kind string, fields map[string]any) {
			fields["type"] = kind
			raw, _ := json.Marshal(fields)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, raw)
			w.(http.Flusher).Flush()
		}
		emit("message_start", map[string]any{"message": map[string]any{
			"id": "msg_queue_fixture", "type": "message", "role": "assistant", "model": payload.Model,
			"content": []any{}, "stop_reason": nil, "usage": map[string]int{"input_tokens": 20, "output_tokens": 0},
		}})
		emit("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		if isFirst {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		emit("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": "reply"}})
		emit("content_block_stop", map[string]any{"index": 0})
		emit("message_delta", map[string]any{"delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 4}})
		emit("message_stop", map[string]any{})
	}))
	defer model.Close()
	defer unblock()
	t.Setenv("DEEPSEEK_BASE_URL", model.URL)
	t.Setenv("DEEPSEEK_API_KEY", "local-queue-fixture-not-a-real-key")
	cfg.ManagementStateDir, cfg.Administration, cfg.InheritProviderCredentials = "", false, true
	client := sdkTestClient(t, ctx, cfg)
	session, err := client.Create(ctx, cfg.WorkingDirectory)
	if err != nil {
		t.Fatal(err)
	}
	sdkCall[json.RawMessage](t, ctx, client, "session", "selectModel", map[string]string{
		"sessionId": session.ID, "provider": "deepseek-official", "model": "deepseek-flash",
	})
	firstID := randomID()
	if err := client.SendPromptWithID(ctx, session.ID, first, "queue", nil, firstID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the first turn never started")
	}
	upload := sdkCall[map[string]any](t, ctx, client, "fileUploads", "uploadImage", session.ID, encoded, "image/png", "queue.png")
	receipt, _ := upload["receiptId"].(string)
	mixedID, plainID := randomID(), randomID()
	if err := client.SendPromptWithID(ctx, session.ID, queued, "queue", []AttachmentRef{{Type: "file", ReceiptID: receipt}}, mixedID); err != nil {
		t.Fatal(err)
	}
	if err := client.SendPromptWithID(ctx, session.ID, queued, "queue", nil, plainID); err != nil {
		t.Fatal(err)
	}
	waitInbox := func(plainText string) string {
		t.Helper()
		deadline := time.NewTimer(15 * time.Second)
		defer deadline.Stop()
		for {
			select {
			case event := <-client.Events():
				if event.SessionID != session.ID || event.Type != "projection" {
					continue
				}
				var frame struct {
					Key   string `json:"key"`
					Value struct {
						NextTurn []struct {
							ID     string `json:"id"`
							Source struct {
								RPCID string `json:"rpcId"`
							} `json:"source"`
							Content []struct {
								Type string `json:"type"`
								Text string `json:"text"`
							} `json:"content"`
						} `json:"next-turn"`
					} `json:"value"`
				}
				if json.Unmarshal(event.Raw, &frame) != nil || frame.Key != "inbox" {
					continue
				}
				var sawImage bool
				var plainRow string
				for _, row := range frame.Value.NextTurn {
					text := ""
					for _, block := range row.Content {
						text += block.Text
						if row.Source.RPCID == mixedID && block.Type == "image" {
							sawImage = true
						}
					}
					switch row.Source.RPCID {
					case firstID:
						// Projections from before the first model request are still buffered.
						continue
					case mixedID:
						if text != queued {
							t.Fatalf("mixed message changed to %q", text)
						}
					case plainID:
						if text == plainText {
							plainRow = row.ID
						}
					default:
						t.Fatalf("unexpected inbox source RPC ID %q for %q", row.Source.RPCID, text)
					}
				}
				if sawImage && ((plainText != "" && plainRow != "") || (plainText == "" && len(frame.Value.NextTurn) == 1)) {
					return plainRow
				}
			case <-deadline.C:
				t.Fatalf("inbox did not show original image and expected plain row %q", plainText)
			}
		}
	}
	id := waitInbox(queued)
	if err := client.UpdateQueue(ctx, session.ID, id, map[string]any{"kind": "edit", "content": []any{map[string]any{"type": "text", "text": "edited"}}}); err != nil {
		t.Fatalf("session/updateQueue edit: %v", err)
	}
	if waitInbox("edited") != id {
		t.Fatal("editing changed the queued row identity")
	}
	if err := client.UpdateQueue(ctx, session.ID, id, map[string]any{"kind": "remove"}); err != nil {
		t.Fatalf("session/updateQueue remove: %v", err)
	}
	waitInbox("")

	// The trajectory's backwards pager reads the same durable log through the
	// follow cursor the bridge recorded when the session opened.
	page, err := client.PageHistory(ctx, session.ID, 0, 50)
	if err != nil {
		t.Fatalf("session/page: %v", err)
	}
	if len(page.Events) == 0 {
		t.Fatal("session/page returned no durable events")
	}
	unblock()
	select {
	case ok := <-delivered:
		if !ok {
			t.Fatal("the model received the text without its original image")
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the model did not receive the queued message")
	}
}
