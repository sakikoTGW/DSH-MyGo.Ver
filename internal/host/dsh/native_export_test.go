package dsh

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func localConversationModel(t *testing.T) {
	t.Helper()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Model  string
			Stream bool
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if !body.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"export_title","type":"message","role":"assistant","model":%q,"content":[{"type":"text","text":"Export test"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`, body.Model)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		emit := func(kind string, body map[string]any) {
			body["type"] = kind
			raw, _ := json.Marshal(body)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, raw)
			w.(http.Flusher).Flush()
		}
		emit("message_start", map[string]any{"message": map[string]any{"id": "native_export", "type": "message", "role": "assistant", "model": body.Model, "content": []any{}, "stop_reason": nil, "usage": map[string]int{"input_tokens": 1, "output_tokens": 0}}})
		emit("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		emit("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": "native-export-answer"}})
		emit("content_block_stop", map[string]any{"index": 0})
		emit("message_delta", map[string]any{"delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 1}})
		emit("message_stop", map[string]any{})
	}))
	t.Cleanup(model.Close)
	t.Setenv("DEEPSEEK_BASE_URL", model.URL)
	t.Setenv("DEEPSEEK_API_KEY", "local-native-export-fixture")
}

func TestInstalledSDKNativeExportUsesOwningProject(t *testing.T) {
	ctx, cfg := sdkTestConfig(t)
	cfg.Administration = false
	cfg.InheritProviderCredentials = true
	localConversationModel(t)
	client := sdkTestClient(t, ctx, cfg)
	session, err := client.Create(ctx, cfg.WorkingDirectory)
	if err != nil {
		t.Fatal(err)
	}
	sdkCall[json.RawMessage](t, ctx, client, "session", "selectModel", map[string]string{"sessionId": session.ID, "provider": "deepseek-official", "model": "deepseek-flash"})
	conn, err := client.RetainSession(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err = client.SessionCall(ctx, session.ID, "prompt", []any{[]any{map[string]any{"type": "text", "text": "native-export-question"}}, "queue", "native-export-request"}); err != nil {
		t.Fatal(err)
	}
	done := false
	for !done {
		select {
		case event, ok := <-conn.Events():
			if !ok {
				t.Fatal("session stream closed")
			}
			if event.Error != nil {
				t.Fatal(event.Error)
			}
			done = event.Type == "turn/end"
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	markdown, err := client.CopySessionMarkdown(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"native-export-question", "native-export-answer"} {
		if !strings.Contains(markdown, want) {
			t.Fatalf("Markdown omitted %q: %s", want, markdown)
		}
	}
	filename, err := client.HeadSessionLog(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	downloadName, err := client.DownloadSessionLogTo(ctx, session.ID, &archive)
	if err != nil {
		t.Fatal(err)
	}
	if filename != downloadName || !strings.HasSuffix(filename, ".zip") {
		t.Fatalf("filename preflight=%q download=%q", filename, downloadName)
	}
	reader, err := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var durable bool
	for _, file := range reader.File {
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("native-export-question")) && bytes.Contains(raw, []byte("native-export-answer")) {
			durable = true
		}
	}
	if !durable {
		t.Fatalf("ZIP lacks durable conversation; entries=%v", reader.File)
	}
	inspection, err := client.InspectQuit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if inspection.ActiveTasks {
		t.Fatalf("completed Host reports active tasks: %+v", inspection)
	}
	t.Logf("owning Host export: markdown=%d bytes, ZIP=%d bytes, entries=%d, filename=%s", len(markdown), archive.Len(), len(reader.File), filename)
}
