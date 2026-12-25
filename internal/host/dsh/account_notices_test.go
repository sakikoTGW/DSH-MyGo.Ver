package dsh

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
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

// This is the installed profile/Node/OAuth callback path, not an account mock.
func TestInstalledSDKAccountNoticesExpiry(t *testing.T) {
	ctx, cfg := sdkTestConfig(t)
	var reject atomic.Bool
	initRequests := make(chan map[string]string, 1)
	var profiles, balances, notificationRequests atomic.Int32
	const token = "account-notice-local-test-grant"
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var data any
		switch r.URL.Path {
		case "/auth-api/v0/dsh/auth_init":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			initRequests <- body
			data = map[string]any{"authorize_url": "http://" + r.Host + "/dsh/authorize", "authorize_id": "local-notice-auth", "expires_in": 60}
		case "/auth-api/v0/dsh/auth_exchange":
			data = map[string]any{"token": token, "authorized_url": "http://" + r.Host + "/dsh/authorized"}
		case "/auth-api/v0/users/current":
			profiles.Add(1)
			data = map[string]any{"id": "notice-fixture", "email": "local@example.invalid", "id_profile": map[string]string{"name": "Notice Fixture"}}
		case "/api/v0/users/get_user_summary":
			balances.Add(1)
			if reject.Load() {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte("{}"))
				return
			}
			data = map[string]any{"normal_wallets": []map[string]string{{"currency": "CNY", "balance": "1.00"}}, "bonus_wallets": []any{}}
		default:
			if strings.Contains(r.URL.Path, "notifications") || strings.Contains(r.URL.Path, "bonus") {
				notificationRequests.Add(1)
			}
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"biz_code": 0, "biz_data": data}})
	}))
	defer platform.Close()
	bootstrap := sdkTestClient(t, ctx, cfg)
	if err := bootstrap.Close(); err != nil {
		t.Fatal(err)
	}
	patchPath := filepath.Join(cfg.StateDir, "profiles", "native-desktop", "cordis.patch.yml")
	patch, err := os.OpenFile(patchPath, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintf(patch, `
- id: deepseek-account
  config:
    platformOrigin: %q
    inferenceOrigin: %q
    allowLoopbackHttp: true
    rewriteBrowserOrigin: true
`, platform.URL, platform.URL)
	closeErr := patch.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("patch SDK: %v %v", err, closeErr)
	}
	client := sdkTestClient(t, ctx, cfg)
	capabilities := sdkCall[map[string]any](t, ctx, client, "account", "capabilities")
	installed, _ := capabilities["installedVersion"].(string)
	methods, _ := capabilities["notificationMethods"].(map[string]any)
	supported := capabilities["notifications"] == true
	if installed == "" || capabilities["watch"] != true || capabilities["watchExpiry"] != true || len(methods) != 3 {
		t.Fatalf("unexpected installed capabilities: %v", capabilities)
	}
	for method, present := range methods {
		// notifications is all-or-nothing: one missing method keeps the gate.
		if present != supported {
			t.Fatalf("notifications=%v but %s=%v: %v", supported, method, present, capabilities)
		}
	}
	meta := map[string]any{"version": "test", "locale": "en-US", "timezoneOffsetSeconds": 0}
	for _, tc := range []struct {
		method    string
		args      []any
		signedOut string
	}{
		{"getNotifications", []any{meta}, "null"}, {"getNotificationContent", []any{"product-notice", meta}, "null"}, {"reportNotificationEvent", []any{"product-notice", "displayed", meta}, "false"},
	} {
		raw, err := client.Call(ctx, "account", tc.method, tc.args...)
		if !supported {
			// 0.2.1 exposes no notification API; the native gate names the upgrade.
			sdkRequestError(t, err, "account/sdk-upgrade-required")
			continue
		}
		// 0.2.2+ forwards to the official provider, which answers a signed-out
		// caller from its credential store without a platform request.
		if err != nil || string(raw) != tc.signedOut {
			t.Fatalf("%s while signed out: %s %v", tc.method, raw, err)
		}
	}
	if profiles.Load() != 0 || notificationRequests.Load() != 0 {
		t.Fatal("signed-out notification calls made a profile/bonus/notification request")
	}
	state := sdkCall[map[string]any](t, ctx, client, "account", "getState")
	links, _ := state["links"].(map[string]any)
	if links["usageUrl"] != platform.URL+"/usage" {
		t.Fatal("refusing OAuth outside local fixture")
	}
	sdkCall[json.RawMessage](t, ctx, client, "account", "startSignIn", meta)
	var init map[string]string
	select {
	case init = <-initRequests:
	case <-time.After(10 * time.Second):
		t.Fatal("no OAuth initialization")
	}
	sdkWait(t, func() bool {
		view := sdkCall[map[string]any](t, ctx, client, "account", "getState")
		attempt, _ := view["attempt"].(map[string]any)
		return attempt["phase"] == "waiting-browser"
	}, "account provider registering its waiting-browser callback")
	redirect, err := url.Parse(init["redirect_uri"])
	if err != nil || redirect.Scheme != "http" || redirect.Hostname() != "127.0.0.1" || redirect.Path != "/oauth/callback" || init["state"] == "" {
		t.Fatal("unsafe OAuth callback")
	}
	redirect.RawQuery = url.Values{"state": []string{init["state"]}, "code": []string{"notice-fixture-code"}}.Encode()
	browser := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := browser.Get(redirect.String())
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusFound {
		t.Fatalf("OAuth callback status %d", response.StatusCode)
	}
	waitStatus := func(status string, expiryRequired bool) {
		t.Helper()
		deadline := time.NewTimer(15 * time.Second)
		defer deadline.Stop()
		expired, stateSeen := false, false
		for !stateSeen || expiryRequired && !expired {
			select {
			case event, ok := <-client.Events():
				if !ok {
					t.Fatal("SDK event stream ended")
				}
				if strings.Contains(string(event.Raw)+event.Text, token) {
					t.Fatal("credential leaked to native events")
				}
				if event.Type == "account-stream-failed" {
					t.Fatalf("SDK stream failure: %s", event.Raw)
				}
				if event.Type == "deepseek-account/session-expired" {
					expired = true
				}
				if event.Type == "account" {
					var view struct{ Status, UpdateType string }
					if err := json.Unmarshal(event.Raw, &view); err != nil {
						t.Fatal(err)
					}
					if view.Status == status {
						stateSeen = true
					}
				}
			case <-deadline.C:
				t.Fatalf("missing account status=%s or expiry=%v", status, expiryRequired)
			}
		}
	}
	waitStatus("credential-stored", false)
	sdkCall[json.RawMessage](t, ctx, client, "account", "getBalance", meta)
	reject.Store(true)
	if raw := sdkCall[json.RawMessage](t, ctx, client, "account", "getBalance", meta); string(raw) != "null" {
		t.Fatalf("unauthorized query returned %s", raw)
	}
	waitStatus("signed-out", true)
	if got := sdkCall[map[string]any](t, ctx, client, "account", "getState")["status"]; got != "signed-out" {
		t.Fatal(got)
	}
	if notificationRequests.Load() != 0 {
		t.Fatal("nonbilling notification calls used billing routes")
	}
	if evidence := os.Getenv("DSH_MYGO_ACCOUNT_NOTICES_EVIDENCE"); evidence != "" {
		hashes := map[string]string{}
		for _, module := range []string{"dsh/package.json", "dsh-api-account-controller/lib/index.js", "dsh-deepseek-account/lib/index.js", "dsh-deepseek-account-platform/lib/index.js"} {
			data, err := os.ReadFile(filepath.Join(cfg.RuntimeRoot, "node_modules", "@deepseek-ai", filepath.FromSlash(module)))
			if errors.Is(err, fs.ErrNotExist) {
				// 0.2.2 retired dsh-api-account-controller; record the absence.
				hashes[module] = "absent"
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			hashes[module] = fmt.Sprintf("%x", sha256.Sum256(data))
		}
		gate := "account/sdk-upgrade-required"
		if supported {
			gate = "forwarded to the official provider; signed-out calls answer null/false without HTTP"
		}
		raw, _ := json.MarshalIndent(map[string]any{"sourceHashes": hashes, "capabilities": capabilities, "oauthCallback": "127.0.0.1/oauth/callback", "expiryPath": "getBalance -> local HTTP 401 -> SDK credential deletion -> accountController.watchExpiry -> native event + signed-out watch state", "profiles": profiles.Load(), "balanceRequests": balances.Load(), "bonusAndNotificationHTTPRequests": notificationRequests.Load(), "notificationCalls": gate, "grantLeaked": false}, "", "  ")
		if err := os.WriteFile(evidence, append(raw, 10), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%s callback, watchExpiry and signed-out state verified; notifications supported=%v; local profiles=%d balances=%d billing/notice requests=%d", installed, supported, profiles.Load(), balances.Load(), notificationRequests.Load())
}
