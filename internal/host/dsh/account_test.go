package dsh

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Verify real SDK PKCE, callback routing, wallet reads and sign-out with a
// strictly local Platform double. No request goes to a production endpoint.
func TestInstalledSDKDesktopAccountCallback(t *testing.T) {
	testDesktopAccountCallback(t, false)
}

func TestUnifiedDesktopAccountCallback(t *testing.T) {
	testDesktopAccountCallback(t, true)
}

func testDesktopAccountCallback(t *testing.T, unified bool) {
	ctx, cfg := sdkTestConfig(t)
	initRequests := make(chan map[string]string, 1)
	exchanges := make(chan map[string]string, 1)
	const fakeToken = "local-sdk-fixture-not-a-real-grant"
	const apiKey = "local-sdk-fixture-not-a-real-api-key"
	const accountPrompt, otherPrompt = "account-inference-should-stop", "api-key-inference-should-survive"
	const otherReply = "API key request completed after account sign-out."
	accountHolding := make(chan struct{}, 1)
	accountInterrupted := make(chan struct{}, 1)
	otherHolding := make(chan struct{}, 1)
	otherReleased := make(chan struct{})
	var accountRequests, otherRequests, otherInterrupted, logouts atomic.Int32
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		read := func() map[string]string {
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode fixture %s request: %v", r.URL.Path, err)
			}
			return body
		}
		origin := "http://" + r.Host
		var data any
		switch r.URL.Path {
		case "/auth-api/v0/dsh/auth_init":
			select {
			case initRequests <- read():
			default:
				t.Error("unexpected second authorization attempt")
			}
			data = map[string]any{"authorize_url": origin + "/dsh/authorize", "authorize_id": "fixture-authorization", "expires_in": 60}
		case "/auth-api/v0/dsh/auth_exchange":
			select {
			case exchanges <- read():
			default:
				t.Error("unexpected second code exchange")
			}
			data = map[string]any{"token": fakeToken, "authorized_url": origin + "/dsh/authorized"}
		case "/auth-api/v0/users/current":
			data = map[string]any{"id": "fixture", "email": "local@example.invalid", "id_profile": map[string]string{"name": "Local Fixture"}}
		case "/api/v0/users/get_user_summary":
			data = map[string]any{"normal_wallets": []map[string]string{{"currency": "CNY", "balance": "4.20"}}, "bonus_wallets": []any{}}
		case "/auth-api/v0/users/logout":
			logouts.Add(1)
			data = nil
		case "/models":
			if r.Header.Get("x-dsh-auth-token") != fakeToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":[{"id":"deepseek-flash","api_capabilities":{"anthropic_messages":{}},"input_modalities":["text"]}]}`)
			return
		case "/v1/messages":
			var payload struct {
				Model    string
				Messages []struct{ Content json.RawMessage }
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Messages) == 0 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			account := r.Header.Get("x-dsh-auth-token") == fakeToken
			if !account && r.Header.Get("x-api-key") != apiKey {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			part := string(payload.Messages[len(payload.Messages)-1].Content)
			w.Header().Set("Content-Type", "text/event-stream")
			emit := func(kind string, fields map[string]any) {
				fields["type"] = kind
				raw, _ := json.Marshal(fields)
				_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, raw)
				w.(http.Flusher).Flush()
			}
			emit("message_start", map[string]any{"message": map[string]any{"id": "msg_account_scope_test", "role": "assistant", "type": "message", "model": payload.Model, "content": []any{}, "stop_reason": nil, "usage": map[string]int{"input_tokens": 20, "output_tokens": 0}}})
			emit("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
			reply := "Local fixture"
			if !strings.Contains(part, "Generate the session title") {
				switch {
				case account && strings.Contains(part, accountPrompt):
					accountRequests.Add(1)
					accountHolding <- struct{}{}
					select {
					case <-r.Context().Done():
						accountInterrupted <- struct{}{}
					case <-time.After(30 * time.Second):
					}
					return
				case !account && strings.Contains(part, otherPrompt):
					otherRequests.Add(1)
					otherHolding <- struct{}{}
					select {
					case <-otherReleased:
						reply = otherReply
					case <-r.Context().Done():
						otherInterrupted.Add(1)
						return
					case <-time.After(30 * time.Second):
						return
					}
				}
			}
			emit("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": reply}})
			emit("content_block_stop", map[string]any{"index": 0})
			emit("message_delta", map[string]any{"delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 8}})
			emit("message_stop", map[string]any{})
			return
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"biz_code": 0, "biz_data": data}})
	}))
	defer platform.Close()

	// Let the SDK adapter create the profile, then point that test-only profile
	// at the in-process platform before initiating a sign-in.
	bootstrap := sdkTestClient(t, ctx, cfg)
	if err := bootstrap.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfg.StateDir, "profiles", "native-desktop", "cordis.patch.yml")
	patch, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, appendErr := fmt.Fprintf(patch, "\n- id: deepseek-account\n  config:\n    platformOrigin: %q\n    inferenceOrigin: %q\n    allowLoopbackHttp: true\n    rewriteBrowserOrigin: true\n- id: llm-deepseek-account\n  config:\n    baseURL: %q\n", platform.URL, platform.URL, platform.URL)
	if closeErr := patch.Close(); appendErr != nil || closeErr != nil {
		t.Fatalf("configure loopback-only SDK fixture: %v %v", appendErr, closeErr)
	}
	t.Setenv("DEEPSEEK_BASE_URL", platform.URL)
	t.Setenv("DEEPSEEK_API_KEY", apiKey)
	projectCfg := cfg
	projectCfg.Administration = false
	projectCfg.Unified = unified
	projectCfg.StateDir = t.TempDir()
	projectCfg.InheritProviderCredentials = true
	if unified {
		cfg = projectCfg
	}
	client := sdkTestClient(t, ctx, cfg)
	accountCall := func(method string, args ...any) json.RawMessage {
		t.Helper()
		raw, err := client.AdminCall(ctx, "account", method, args...)
		if err != nil {
			t.Fatalf("account/%s: %v", method, err)
		}
		return raw
	}
	accountView := func(method string, args ...any) map[string]any {
		t.Helper()
		var view map[string]any
		if err := json.Unmarshal(accountCall(method, args...), &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	state := accountView("getState")
	if links, ok := state["links"].(map[string]any); !ok || links["usageUrl"] != platform.URL+"/usage" {
		t.Fatal("refusing to start sign-in: SDK is not using the local Platform fixture")
	}
	meta := map[string]any{"version": "0.2.1", "locale": "en-US", "timezoneOffsetSeconds": 0}
	accountCall("startSignIn", meta)

	waitState := func(predicate func(map[string]any) bool) {
		t.Helper()
		for {
			select {
			case event, open := <-client.Events():
				if !open {
					t.Fatal("account event stream closed")
				}
				if strings.Contains(string(event.Raw)+event.Text, fakeToken) {
					t.Fatal("bridge emitted a grant in an event or log")
				}
				if event.Type == "account" {
					var view map[string]any
					if err := json.Unmarshal(event.Raw, &view); err != nil {
						t.Fatal(err)
					}
					if predicate(view) {
						return
					}
				}
			case <-time.After(15 * time.Second):
				t.Fatal("timed out awaiting official account state")
			}
		}
	}
	waitState(func(view map[string]any) bool {
		attempt, _ := view["attempt"].(map[string]any)
		return attempt["phase"] == "waiting-browser" && attempt["authorizeUrl"] == platform.URL+"/dsh/authorize"
	})
	var init map[string]string
	select {
	case init = <-initRequests:
	default:
		t.Fatal("provider never initialized authorization")
	}
	redirect, err := url.Parse(init["redirect_uri"])
	if err != nil || redirect.Scheme != "http" || redirect.Hostname() != "127.0.0.1" || redirect.Path != "/oauth/callback" || init["login_source"] != "desktop" || init["code_challenge_method"] != "S256" || init["state"] == "" || init["code_verifier"] != "" {
		t.Fatal("native authorization did not use an ephemeral loopback PKCE callback")
	}
	browser := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	callback := func(state string, status int) {
		t.Helper()
		redirect.RawQuery = url.Values{"state": []string{state}, "code": []string{"fixture-code"}}.Encode()
		response, err := browser.Get(redirect.String())
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != status {
			t.Fatalf("OAuth callback returned %d, want %d", response.StatusCode, status)
		}
	}
	callback("invalid-state", http.StatusBadRequest)
	select {
	case <-exchanges:
		t.Fatal("state mismatch reached the token exchange")
	default:
	}
	callback(init["state"], http.StatusFound)
	select {
	case exchange := <-exchanges:
		digest := sha256.Sum256([]byte(exchange["code_verifier"]))
		if exchange["code"] != "fixture-code" || base64.RawURLEncoding.EncodeToString(digest[:]) != init["code_challenge"] {
			t.Fatal("SDK failed to exchange the callback with its original PKCE verifier")
		}
	default:
		t.Fatal("successful callback did not exchange the code")
	}
	waitState(func(view map[string]any) bool { return view["status"] == "credential-stored" })
	for method, field := range map[string]string{"getProfile": "Local Fixture", "getBalance": "4.20"} {
		raw := accountCall(method, meta)
		if !strings.Contains(string(raw), field) || strings.Contains(string(raw), fakeToken) {
			t.Fatalf("account/%s did not return a sanitized platform view", method)
		}
	}
	// Exercise provider isolation in the shared tree and across legacy Hosts.
	project := client
	if !unified {
		project = sdkTestClient(t, ctx, projectCfg)
	}
	defer project.Close()
	start := func(provider, prompt string) Session {
		t.Helper()
		session, err := project.Create(ctx, cfg.WorkingDirectory)
		if err != nil {
			t.Fatal(err)
		}
		sdkCall[json.RawMessage](t, ctx, project, "session", "selectModel", map[string]string{"sessionId": session.ID, "provider": provider, "model": "deepseek-flash"})
		if err := project.Send(ctx, session.ID, prompt); err != nil {
			t.Fatal(err)
		}
		return session
	}
	wait := func(ch <-chan struct{}, description string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(12 * time.Second):
			t.Fatalf("timed out waiting for %s", description)
		}
	}
	start("deepseek-account", accountPrompt)
	wait(accountHolding, "in-flight account request")
	other := start("deepseek-official", otherPrompt)
	wait(otherHolding, "in-flight API-key request")
	if !sdkCall[bool](t, ctx, project, "account", "hasRunningAccountTasks") {
		t.Fatal("running account task warning would not be shown")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := project.QuiesceAccountTasks(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("already-cancelled quiesce should not dispatch: %v", err)
	}
	if !sdkCall[bool](t, ctx, project, "account", "hasRunningAccountTasks") {
		t.Fatal("query or already-cancelled quiesce changed the account task")
	}
	assertOtherSurvives := func(stage string) {
		t.Helper()
		if otherInterrupted.Load() != 0 || otherRequests.Load() != 1 {
			t.Fatalf("%s stopped/restarted the API-key stream: interrupted=%d requests=%d", stage, otherInterrupted.Load(), otherRequests.Load())
		}
	}
	quiesce := func(c *Client) {
		t.Helper()
		request, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if err := c.QuiesceAccountTasks(request); err != nil {
			t.Fatalf("quiesce captured account tasks: %v", err)
		}
	}
	quiesce(project)
	wait(accountInterrupted, "quiesce closing the captured account HTTP stream")
	if sdkCall[bool](t, ctx, project, "account", "hasRunningAccountTasks") {
		t.Fatal("quiesce acknowledged before the account agent reached idle")
	}
	quiesce(project) // Idempotent while the unrelated provider is still running.
	if unified {
		_, err := client.AdminCall(ctx, "schedule", "catalog")
		sdkRequestError(t, err, "native/wrong-runtime")
	} else {
		quiesce(client)
		_, err := client.Create(ctx, cfg.WorkingDirectory)
		sdkRequestError(t, err, "native/wrong-runtime")
	}
	if got := accountView("getState"); got["status"] != "credential-stored" {
		t.Fatalf("quiesce removed the grant before frontend sign-out: %v", got["status"])
	}
	if logouts.Load() != 0 {
		t.Fatalf("quiesce issued Platform logout before sign-out: %d", logouts.Load())
	}
	assertOtherSurvives("pre-grant quiesce")
	t.Log("quiesce settled account task with grant credential-stored, zero logouts, and the original API-key stream still live")
	// Exercise work arriving after pre-grant quiesce. The ordinary SDK sign-out
	// operation/relay must still cancel it and wait, without a generic stop.
	start("deepseek-account", accountPrompt)
	wait(accountHolding, "new account request after quiesce")
	if got := accountView("signOut", meta); got["status"] != "signed-out" {
		t.Fatalf("account did not sign out: %v", got["status"])
	}
	if !unified {
		if got := sdkCall[map[string]any](t, ctx, project, "account", "signOut", meta); got["status"] != "signed-out" {
			t.Fatalf("managed project account did not read back signed-out: %v", got["status"])
		}
	}
	wait(accountInterrupted, "official cancellation reaching the project account stream")
	if sdkCall[bool](t, ctx, project, "account", "hasRunningAccountTasks") {
		t.Fatal("sign-out acknowledged while captured account work was still running")
	}
	if accountRequests.Load() != 2 {
		t.Fatalf("expected the original and post-quiesce account streams, got %d", accountRequests.Load())
	}
	assertOtherSurvives("official sign-out")
	close(otherReleased)
	sdkWait(t, func() bool {
		var transcript Session
		if err := project.call(ctx, command{Op: "history", SessionID: other.ID}, &transcript); err != nil {
			t.Fatal(err)
		}
		for _, message := range transcript.Messages {
			if message.Role == "assistant" && strings.Contains(message.Text, otherReply) {
				return true
			}
		}
		return false
	}, "concurrent API-key reply after account sign-out")
	assertOtherSurvives("API-key completion after sign-out")
	t.Logf("sign-out settled fresh account work; account requests=%d, original API-key requests=%d, premature API-key closes=%d", accountRequests.Load(), otherRequests.Load(), otherInterrupted.Load())
}
