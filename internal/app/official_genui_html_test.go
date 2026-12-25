package app

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestGenuiHTMLReportsBoundedContentHeightAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		height any
		want   float32
	}{
		{"content", 73.2, 74}, {"empty", 0.0, 0}, {"ceiling", 9000.0, 4096},
		{"negative", -1.0, 150}, {"NaN", math.NaN(), 150}, {"infinite", math.Inf(1), 150},
		{"wrong type", "300", 150},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := genuiHTMLView{height: 150}
			report := map[string]any{"ready": true, "height": tc.height, "error": strings.Repeat("错🙂", 500)}
			if !state.applyReport(report) || !state.ready || state.height != tc.want {
				t.Fatalf("height=%v ready=%v; want %v", state.height, state.ready, tc.want)
			}
			if got := len([]rune(state.contentError)); got != 800 {
				t.Fatalf("bounded UTF-8 error has %d runes", got)
			}
			if state.applyReport(report) {
				t.Fatal("unchanged report requested another native redraw")
			}
		})
	}
}

func TestGenuiHTMLReplacementClearsReportsAndCancelsOldReader(t *testing.T) {
	state := genuiHTMLView{}
	state.load(nil, "<p>one</p>", "One", ui.DarkTheme())
	state.applyReport(map[string]any{"ready": true, "height": 777.0, "error": "old error"})
	cancelled, unsubscribed := false, false
	state.cancel = func() { cancelled = true }
	state.off = []func(){func() { unsubscribed = true }}
	generation := state.generation
	state.load(nil, "<p>two</p>", "Two", ui.LightTheme())
	if !cancelled || !unsubscribed || state.generation <= generation || state.cancel != nil || len(state.off) != 0 {
		t.Fatal("replacement retained the old reader or subscriptions")
	}
	if state.height != 150 || state.ready || state.contentError != "" || state.title != "Two" {
		t.Fatalf("replacement retained a previous report: %+v", state)
	}
}

func TestGenuiHTMLThemeQueueKeepsNewestThemeWithoutRebuild(t *testing.T) {
	state := genuiHTMLView{generation: 7, document: "original runtime", themes: make(chan string, 1)}
	state.setTheme(genuiHTMLTheme(ui.LightTheme()))
	state.setTheme(genuiHTMLTheme(ui.DarkTheme()))
	if got := <-state.themes; got != genuiHTMLTheme(ui.DarkTheme()) {
		t.Fatalf("queued obsolete theme: %s", got)
	}
	if state.generation != 7 || state.document != "original runtime" {
		t.Fatal("theme change replaced the running document")
	}
}
