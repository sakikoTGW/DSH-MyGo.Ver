package app

import (
	"context"
	"time"
)

// Desktop product analytics follows the official client: events go to the
// Host's productAnalytics service, which refuses them while the synchronized
// policy is disabled (packages/client/product-analytics/src/client/index.ts:
// 20-70). Reporting is fire-and-forget; a missing provider never interrupts an
// interaction.

// trackProductEvent submits one typed event. The Host owns the policy check.
func (a *desktop) trackProductEvent(name string, attributes map[string]any) {
	client := a.client
	if client == nil || name == "" {
		return
	}
	parent := a.appContext()
	go func() {
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		defer cancel()
		_ = client.TrackProductEvent(ctx, name, attributes)
	}()
}

// welcomeAnalyticsClient is the existing Host analytics boundary. Isolated UI
// fixtures supply this boundary without a real profile, window or network.
type welcomeAnalyticsClient interface {
	ProductAnalyticsEnabled(context.Context) (bool, error)
	TrackProductEvent(context.Context, string, map[string]any) error
}

// trackWelcomeEvent only constructs the three payloads accepted by rc5's
// welcome-window.ts. A live policy read precedes submission, and the Host
// performs its own final policy check. Reporting never blocks the UI action.
func (a *desktop) trackWelcomeEvent(name, button string) {
	attributes := map[string]any{}
	switch name {
	case "auth_page_view", "api_key_save_click":
		if button != "" {
			return
		}
	case "auth_page_click":
		if button != "sign_in" && button != "api-key" {
			return
		}
		attributes["button_name"] = button
	default:
		return
	}
	var client welcomeAnalyticsClient = a.welcomePresentation.analytics
	if client == nil {
		if a.client == nil {
			return
		}
		client = a.client
	}
	parent := a.appContext()
	a.welcomePresentation.analyticsJobs.Add(1)
	go func() {
		defer a.welcomePresentation.analyticsJobs.Done()
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		defer cancel()
		enabled, err := client.ProductAnalyticsEnabled(ctx)
		if err != nil || !enabled {
			return
		}
		_ = client.TrackProductEvent(ctx, name, attributes)
	}()
}

// sendAnalyticsAttributes builds the official send_button_click fields
// (packages/client/product-analytics/src/events.ts:27-37).
func (a *desktop) sendAnalyticsAttributes(sessionID, mode string) map[string]any {
	runMode := "default"
	if a.sessionMeta.PlanActive {
		runMode = "plan"
	}
	attributes := map[string]any{
		"session_id":     sessionID,
		"run_mode":       runMode,
		"msg_type":       mode,
		"is_new_session": !a.hasChatHistory(),
	}
	if a.modelLabel != "" {
		attributes["model_name"] = a.modelLabel
	}
	if preset := a.sessionMeta.AgentPreset; preset != "" {
		attributes["agent_preset"] = preset
	}
	return attributes
}

// trackAppLaunch reports the once-per-process desktop_app_launch event after
// the first project runtime connects.
func (a *desktop) trackAppLaunch() {
	if a.analyticsLaunched {
		return
	}
	a.analyticsLaunched = true
	a.trackProductEvent("desktop_app_launch", map[string]any{})
}
