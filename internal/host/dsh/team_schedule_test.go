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

// The model boundary is the only double. The installed SDK owns continuable
// children, inline image admission, user sources, and continuation journals.
func TestInstalledSDKSubagentContinuationWithImageAndZone(t *testing.T) {
	ctx, cfg := sdkTestConfig(t)
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	encodedPicture := base64.StdEncoding.EncodeToString(picture.Bytes())
	imageSeen := make(chan struct{}, 1)
	const parentPrompt, childPrompt = "native-team-fixture-spawn", "native-team-fixture-child"
	const followup, followupReply = "native-team-fixture-continue", "continuation reached the official child"
	const halt = "native-team-fixture-cancel"
	holding := make(chan struct{}, 1)
	interrupted := make(chan struct{}, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		var request struct {
			Model    string
			Stream   bool
			Messages []sdkFixtureMessage
			Tools    []struct{ Name string }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !request.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"msg_fixture_title","type":"message","role":"assistant","model":%q,"content":[{"type":"text","text":"Local fixture"}],"stop_reason":"end_turn","usage":{"input_tokens":4,"output_tokens":2}}`, request.Model)
			return
		}
		last := sdkFixtureLastUserContent(request.Messages)
		w.Header().Set("Content-Type", "text/event-stream")
		emit := func(kind string, data map[string]any) {
			if data == nil {
				data = map[string]any{}
			}
			data["type"] = kind
			payload, _ := json.Marshal(data)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, payload)
			w.(http.Flusher).Flush()
		}
		emit("message_start", map[string]any{"message": map[string]any{
			"id": "msg_mygo_fixture", "type": "message", "role": "assistant", "model": request.Model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil,
			"usage": map[string]int{"input_tokens": 25, "output_tokens": 0},
		}})
		stop := "end_turn"
		tool := false
		for _, candidate := range request.Tools {
			tool = tool || candidate.Name == "subagent"
		}
		if strings.Contains(last, parentPrompt) && !strings.Contains(last, "Generate the session title") && !strings.Contains(last, "tool_result") {
			if !tool {
				t.Error("preset composition did not advertise the official subagent tool")
			} else {
				stop = "tool_use"
				emit("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "tool_use", "id": "toolu_native_teammate", "name": "subagent", "input": map[string]any{}}})
				args, _ := json.Marshal(map[string]string{"name": "native-proof", "description": "Local integration proof", "prompt": childPrompt})
				emit("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": string(args)}})
			}
		}
		if stop != "tool_use" {
			text := "Local SDK fixture reply"
			if strings.Contains(last, followup) {
				text = followupReply
				if !strings.Contains(last, encodedPicture) {
					t.Errorf("child continuation reached the model without its inline image: %s", last)
				}
				select {
				case imageSeen <- struct{}{}:
				default:
				}
			}
			emit("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
			emit("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": text}})
			if strings.Contains(last, halt) {
				select {
				case holding <- struct{}{}:
				default:
				}
				select {
				case <-r.Context().Done():
					select {
					case interrupted <- struct{}{}:
					default:
					}
				case <-time.After(15 * time.Second):
					t.Error("child model connection was not interrupted")
				}
				return
			}
		}
		emit("content_block_stop", map[string]any{"index": 0})
		emit("message_delta", map[string]any{"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 12}})
		emit("message_stop", nil)
	}))
	defer model.Close()
	// Use only a non-secret test key and pin the deepseek-official adapter to
	// localhost. Account credentials and other APIs are not involved.
	t.Setenv("DEEPSEEK_API_KEY", "local-team-fixture-not-a-secret")
	t.Setenv("DEEPSEEK_BASE_URL", model.URL)
	cfg.StateDir, cfg.Administration, cfg.PermissionMode = t.TempDir(), false, "read-only"
	cfg.InheritProviderCredentials = true
	project := sdkTestClient(t, ctx, cfg)
	create := func() Session {
		t.Helper()
		session, err := project.Create(ctx, cfg.WorkingDirectory)
		if err != nil {
			t.Fatal(err)
		}
		return session
	}
	lead := create()
	other := create()
	if got := sdkCall[string](t, ctx, project, "agentPresets", "select", other.ID, "minimal"); got != "minimal" {
		t.Fatalf("preset selection did not return selected preset: %v", got)
	}
	if got := sdkCall[map[string]any](t, ctx, project, "permissionPresets", "select", lead.ID, "workspace-write"); got["currentValue"] != "workspace-write" {
		t.Fatalf("permission selection = %v", got)
	}
	selection := sdkCall[map[string]any](t, ctx, project, "session", "selectModel", map[string]any{"sessionId": lead.ID, "provider": "deepseek-official", "model": "deepseek-flash"})
	if selection["selected"] == nil {
		t.Fatal("SDK did not select the requested session model")
	}
	if err := project.Send(ctx, lead.ID, parentPrompt); err != nil {
		t.Fatal(err)
	}
	childID := ""
	deadline := time.NewTimer(25 * time.Second)
	defer deadline.Stop()
	for childID == "" {
		select {
		case event, open := <-project.Events():
			if !open || event.Type == "error" && event.SessionID == lead.ID {
				t.Fatalf("SDK Team event stream: %v", event.Error)
			}
			if event.SessionID != lead.ID || event.Type != "projection" {
				continue
			}
			var delta struct {
				Key   string
				Value []struct{ ID, Name, Mode string }
			}
			if json.Unmarshal(event.Raw, &delta) == nil && delta.Key == "subagentCatalog" {
				for _, member := range delta.Value {
					if member.Mode == "continuable" && member.Name == "native-proof" {
						childID = member.ID
					}
				}
			}
		case <-deadline.C:
			t.Fatal("official Team projection never published the spawned child")
		}
	}
	if _, err := project.OpenSubagent(ctx, other.ID, childID, cfg.WorkingDirectory); err == nil {
		t.Fatal("unrelated parent was allowed to open a Team child")
	}
	if _, err := project.Open(ctx, cfg.WorkingDirectory, childID); err == nil {
		t.Fatal("generic session open bypassed parent ownership")
	}
	child, err := project.OpenSubagent(ctx, lead.ID, childID, cfg.WorkingDirectory)
	if err != nil || child.ID != childID {
		t.Fatalf("open continuable child: %v", err)
	}
	if err := project.SendWithPromptAttachments(ctx, childID, followup, "queue", []AttachmentRef{{
		Type: "image", MediaType: "image/png", Data: encodedPicture, Name: "child.png",
	}}); err != nil {
		t.Fatalf("continue official child with inline image: %v", err)
	}
	select {
	case <-imageSeen:
	case <-time.After(10 * time.Second):
		t.Fatal("inline child image never reached the model transport")
	}
	sdkWait(t, func() bool {
		var transcript Session
		if err := project.call(ctx, command{Op: "history", SessionID: childID}, &transcript); err != nil {
			t.Fatal(err)
		}
		for _, message := range transcript.Messages {
			if message.Role == "assistant" && strings.Contains(message.Text, followupReply) {
				return true
			}
		}
		return false
	}, "assistant reply in the child's journal")
	if err := project.Send(ctx, childID, halt); err != nil {
		t.Fatal(err)
	}
	select {
	case <-holding:
	case <-time.After(10 * time.Second):
		t.Fatal("child continuation did not start")
	}
	if err := project.Cancel(ctx, childID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-interrupted:
	case <-time.After(10 * time.Second):
		t.Fatal("official child interrupt did not close the model stream")
	}

	assertSDKUserMessageTimeZone(t, project, lead.ID, parentPrompt)
	assertSDKUserMessageTimeZone(t, project, childID, followup)
}

func assertSDKUserMessageTimeZone(t *testing.T, client *Client, sessionID, marker string) {
	t.Helper()
	var history Session
	if err := client.call(t.Context(), command{Op: "history", SessionID: sessionID}, &history); err != nil {
		t.Fatal(err)
	}
	for _, message := range history.Messages {
		if message.Role != "user" || !strings.Contains(message.Text, marker) {
			continue
		}
		var event struct {
			Data struct {
				Source struct {
					Kind           string `json:"kind"`
					RPCID          string `json:"rpcId"`
					ClientTimeZone string `json:"clientTimeZone"`
				} `json:"source"`
			} `json:"data"`
		}
		if err := json.Unmarshal(message.Raw, &event); err != nil {
			t.Fatal(err)
		}
		source := event.Data.Source
		if source.Kind != "user" || source.RPCID == "" || (source.ClientTimeZone != "UTC" && !strings.Contains(source.ClientTimeZone, "/")) {
			t.Fatalf("main send omitted a canonical client zone from the durable user source: %s", message.Raw)
		}
		return
	}
	t.Fatalf("user message %q was not persisted in %s", marker, sessionID)
}
