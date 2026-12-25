package app

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

type welcomeAnalyticsEvent struct {
	name       string
	attributes map[string]any
}

type welcomeAnalyticsFixture struct {
	enabled bool
	err     error
	gate    <-chan struct{}
	checks  chan struct{}
	events  chan welcomeAnalyticsEvent
}

func (f *welcomeAnalyticsFixture) ProductAnalyticsEnabled(ctx context.Context) (bool, error) {
	f.checks <- struct{}{}
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	return f.enabled, f.err
}
func (f *welcomeAnalyticsFixture) TrackProductEvent(_ context.Context, name string, attrs map[string]any) error {
	f.events <- welcomeAnalyticsEvent{name, attrs}
	return errors.New("isolated analytics delivery refused")
}
func welcomeAnalyticsBoundary(enabled bool) *welcomeAnalyticsFixture {
	return &welcomeAnalyticsFixture{enabled: enabled, checks: make(chan struct{}, 32), events: make(chan welcomeAnalyticsEvent, 32)}
}
func expectWelcomeEvent(t *testing.T, f *welcomeAnalyticsFixture, name string, attributes map[string]any) {
	t.Helper()
	select {
	case got := <-f.events:
		if got.name != name || !reflect.DeepEqual(got.attributes, attributes) {
			t.Fatalf("event = %#v, want %s %#v", got, name, attributes)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("missing welcome event %s", name)
	}
}
func noWelcomeEvent(t *testing.T, a *desktop, f *welcomeAnalyticsFixture) {
	t.Helper()
	finished := make(chan struct{})
	go func() {
		a.welcomePresentation.analyticsJobs.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("welcome analytics jobs did not finish")
	}
	select {
	case got := <-f.events:
		t.Fatalf("unexpected welcome analytics: %#v", got)
	default:
	}
}

func TestWelcomeNativeEventsUsePolicyAndExactPayloads(t *testing.T) {
	a := onboardingWelcomeDesktop(t)
	fixture := welcomeAnalyticsBoundary(true)
	a.welcomePresentation.analytics = fixture
	view := onboardingWelcomeView(a, 1024, 680, "zh")
	expectWelcomeEvent(t, fixture, "auth_page_view", map[string]any{})
	for i := 0; i < 4; i++ {
		view.Frame()
	}
	noWelcomeEvent(t, a, fixture)
	if err := view.Click("添加 API Key"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	expectWelcomeEvent(t, fixture, "auth_page_click", map[string]any{"button_name": "api-key"})
	if !view.HasText(onboardingZh["welcomeKeyTitle"]) {
		t.Fatal("key entry did not navigate")
	}
	saveAccountNoticeFrame(t, view, "welcome-api-key-click")
	view.Type("sk-isolated-secret-never-report")
	if err := view.Click(onboardingZh["welcomeKeySave"]); err != nil {
		t.Fatal(err)
	}
	expectWelcomeEvent(t, fixture, "api_key_save_click", map[string]any{})
	if !a.welcomeKeyForm().busy {
		t.Fatal("analytics failure blocked saving")
	}
	a.saveWelcomeKey()
	noWelcomeEvent(t, a, fixture)
	takeWelcomeRequest(t, a, "settings", "describe").done(nil, errors.New("offline"))
	view.Frame()
	if strings.Contains(strings.Join(view.Texts(), " "), "sk-isolated-secret-never-report") {
		t.Fatal("secret rendered as plain text")
	}
	saveAccountNoticeFrame(t, view, "welcome-save-failure-retry")
	if err := view.Click(onboardingZh["welcomeKeyBack"]); err != nil {
		t.Fatal(err)
	}
	noWelcomeEvent(t, a, fixture)
	a.account.call = func(_ string, method string, _ []any, done func(json.RawMessage, error)) {
		if method == "startSignIn" {
			done(nil, errors.New("isolated sign-in refused"))
		}
	}
	if err := view.Click("登录"); err != nil {
		t.Fatal(err)
	}
	expectWelcomeEvent(t, fixture, "auth_page_click", map[string]any{"button_name": "sign_in"})
	if a.welcomePage != "account" {
		t.Fatal("analytics failure blocked login entry")
	}
	view.SetWindowHidden(true)
	view.Frame()
	noWelcomeEvent(t, a, fixture)
	view.SetWindowHidden(false)
	view.Frame()
	expectWelcomeEvent(t, fixture, "auth_page_view", map[string]any{})
}

func TestWelcomePolicyReadIsNonBlockingAndDisabledRefusesEvents(t *testing.T) {
	for _, policyError := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled", true: "unavailable"}[policyError], func(t *testing.T) {
			a := onboardingWelcomeDesktop(t)
			gate := make(chan struct{})
			fixture := welcomeAnalyticsBoundary(false)
			fixture.gate = gate
			if policyError {
				fixture.err = errors.New("policy unavailable")
			}
			a.welcomePresentation.analytics = fixture
			view := onboardingWelcomeView(a, 1024, 680, "zh")
			if err := view.Click("添加 API Key"); err != nil {
				t.Fatal(err)
			}
			if a.welcomePage != "key" {
				t.Fatal("policy request blocked navigation")
			}
			for i := 0; i < 2; i++ {
				select {
				case <-fixture.checks:
				case <-time.After(3 * time.Second):
					t.Fatal("missing live policy read")
				}
			}
			close(gate)
			noWelcomeEvent(t, a, fixture)
		})
	}
}

func TestWelcomeConsumesSessionExpiryOnceAtVisibleEntry(t *testing.T) {
	a := onboardingWelcomeDesktop(t)
	a.account.call = func(_ string, method string, _ []any, done func(json.RawMessage, error)) {
		if method != "getState" {
			t.Fatalf("unexpected expiry refresh %s", method)
		}
		done(json.RawMessage(`{"status":"signed-out"}`), nil)
	}
	a.accountSessionExpired()
	view := onboardingWelcomeView(a, 1024, 680, "zh")
	label := "登录信息已失效，请重新登录"
	if a.account.notifications.expiryToastPending || !view.HasText(label) {
		t.Fatalf("welcome did not display and consume notice: %q", view.Texts())
	}
	// The native toast fades in over 200ms; capture its visible state using
	// Tester time rather than a wall-clock sleep.
	view.Advance(250 * time.Millisecond)
	saveAccountNoticeFrame(t, view, "welcome-expired-entry")
	for i := 0; i < 4; i++ {
		view.Frame()
	}
	view.Advance(10 * time.Second)
	a.leaveWelcomePresentation()
	view.Frame()
	if a.account.notifications.expiryToastPending || view.HasText(label) {
		t.Fatal("same expired notice was shown twice")
	}
	if err := view.Click("添加 API Key"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if view.HasText(label) {
		t.Fatal("switching welcome pages replayed consumed notice")
	}
	view.SetWindowHidden(true)
	a.accountSessionExpired()
	view.Frame()
	if !a.account.notifications.expiryToastPending || view.HasText(label) {
		t.Fatal("hidden welcome consumed the pending expiry notice")
	}
	view.SetWindowHidden(false)
	view.Frame()
	if a.account.notifications.expiryToastPending || !view.HasText(label) {
		t.Fatal("showing welcome did not consume the deferred expiry notice")
	}
}

// Compile-time proof that the isolated fixture exercises the production Host
// policy/report boundary; the real event assembly and native click path run above.
var _ welcomeAnalyticsClient = (*welcomeAnalyticsFixture)(nil)
