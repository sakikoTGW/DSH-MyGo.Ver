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
	"testing"
	"time"
)

// Exercise the ordinary composer's staged-image receipt through the real send
// dispatcher, attachment store and model adapter. Only the model is local.
func TestInstalledSDKMainImageReceiptRoundTrip(t *testing.T) {
	ctx, cfg := sdkTestConfig(t)
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(picture.Bytes())
	seen := make(chan struct{}, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		var request struct {
			Model    string
			Stream   bool
			Messages []struct{ Content json.RawMessage }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !request.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"msg_main_image_title","type":"message","role":"assistant","model":%q,"content":[{"type":"text","text":"Main image fixture"}],"stop_reason":"end_turn","usage":{"input_tokens":4,"output_tokens":2}}`, request.Model)
			return
		}
		for _, message := range request.Messages {
			if strings.Contains(string(message.Content), encoded) {
				select {
				case seen <- struct{}{}:
				default:
				}
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		emit := func(kind string, data map[string]any) {
			data["type"] = kind
			raw, _ := json.Marshal(data)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, raw)
			w.(http.Flusher).Flush()
		}
		emit("message_start", map[string]any{"message": map[string]any{"id": "msg_main_image", "type": "message", "role": "assistant", "model": request.Model, "content": []any{}, "stop_reason": nil, "usage": map[string]int{"input_tokens": 4, "output_tokens": 0}}})
		emit("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		emit("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": "Main image received"}})
		emit("content_block_stop", map[string]any{"index": 0})
		emit("message_delta", map[string]any{"delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 3}})
		emit("message_stop", map[string]any{})
	}))
	defer model.Close()
	t.Setenv("DEEPSEEK_BASE_URL", model.URL)
	t.Setenv("DEEPSEEK_API_KEY", "local-main-image-fixture-not-a-secret")
	cfg.Administration, cfg.InheritProviderCredentials = false, true
	client := sdkTestClient(t, ctx, cfg)
	session, err := client.Create(ctx, cfg.WorkingDirectory)
	if err != nil {
		t.Fatal(err)
	}
	sdkCall[json.RawMessage](t, ctx, client, "session", "selectModel", map[string]string{"sessionId": session.ID, "provider": "deepseek-official", "model": "deepseek-flash"})
	upload := sdkCall[map[string]any](t, ctx, client, "fileUploads", "uploadImage", session.ID, encoded, "image/png", "main.png")
	receipt, _ := upload["receiptId"].(string)
	if receipt == "" || upload["image"] == nil {
		t.Fatalf("image upload did not return a staged image: %v", upload)
	}
	const marker = "main-staged-image-fixture"
	if err := client.SendWithAttachments(ctx, session.ID, marker, "queue", []string{receipt}); err != nil {
		t.Fatalf("send ordinary staged image: %v", err)
	}
	select {
	case <-seen:
	case <-time.After(10 * time.Second):
		t.Fatal("ordinary staged image bytes never reached the model")
	}
	sdkWait(t, func() bool {
		var history Session
		if err := client.call(ctx, command{Op: "history", SessionID: session.ID}, &history); err != nil {
			t.Fatal(err)
		}
		for _, message := range history.Messages {
			if message.Role == "assistant" && strings.Contains(message.Text, "Main image received") {
				return true
			}
		}
		return false
	}, "the ordinary image reply to persist")
	stored, err := client.SessionCall(ctx, session.ID, "readAttachment", []any{upload["image"]})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := stored.(map[string]any); !ok || got["data"] != encoded {
		t.Fatalf("stored image bytes changed: %v", stored)
	}
	assertSDKUserMessageTimeZone(t, client, session.ID, marker)
}
