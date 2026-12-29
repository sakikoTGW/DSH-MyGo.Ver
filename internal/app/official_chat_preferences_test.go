package app

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestChatMarkdownFontsFollowPreferenceChanges(t *testing.T) {
	a := &desktop{}
	a.settings.drafts = map[string]map[string]any{"ui-theme": {
		"fontSize": float64(18), "codeFontSize": float64(15),
		"textFontFamily": `"Arial", sans-serif`, "codeFontFamily": `"Cascadia Code", monospace`,
	}}
	initial := a.markdownStyle().Theme
	for i, want := range []float32{25, 23, 22, 18} {
		if got := initial.Headings[i].Size * initial.FontSize; math.Abs(float64(got-want)) > .01 {
			t.Errorf("H%d = %.1fpx at 18px body, want %.1fpx", i+1, got, want)
		}
	}
	if initial.FontSize != 18 || initial.Font != "Arial, sans-serif" || initial.CodeFont != "Cascadia Code, monospace" || initial.CodeSize*initial.FontSize != 16 {
		t.Fatalf("preferences did not reach Markdown: %+v", initial)
	}
	a.settings.drafts["ui-theme"]["fontSize"] = float64(12)
	a.settings.drafts["ui-theme"]["codeFontSize"] = float64(10)
	updated := a.markdownStyle().Theme
	if updated.FontSize != 12 || updated.CodeSize*updated.FontSize != 11 {
		t.Fatalf("Markdown retained old sizes: %+v", updated)
	}
	if initial.FontSize != 18 || markdownTheme.FontSize != bodySize {
		t.Fatal("updating one conversation mutated an earlier theme or the global theme")
	}
	fonts := a.chatFonts()
	if fonts.codeSize != 10 || fonts.codeFamily != "Cascadia Code, monospace" {
		t.Fatalf("tool/preview code preferences = %+v", fonts)
	}
}

func TestChatFontSizesRespectRoleBounds(t *testing.T) {
	for _, tc := range []struct {
		value                    any
		min, max, fallback, want float32
	}{
		{float64(99), 10, 22, 14, 22},
		{float64(-1), 10, 16, 11, 10},
		{math.NaN(), 10, 16, 11, 11},
		{nil, 10, 22, 14, 14},
	} {
		if got := chatFontSize(tc.value, tc.min, tc.max, tc.fallback); got != tc.want {
			t.Errorf("font size %v = %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestChatDetailDefaultsMoveWithCurrentTurnAndHonorExplicitChoice(t *testing.T) {
	old := transcriptMessage{ID: "tool-old", Role: "tool", Kind: "tool"}
	current := transcriptMessage{ID: "tool-current", Role: "tool", Kind: "tool"}
	a := &desktop{sessionID: "s", running: map[string]bool{"s": true}, expanded: map[string]bool{}}
	a.transcript.rows = []transcriptMessage{{ID: "u1", Role: "user"}, old, {ID: "u2", Role: "user"}, current}
	a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": "detailed", "collapseTiming": "completion"}}
	if a.chatDetailOpen("tool:old", []transcriptMessage{old}) || !a.chatDetailOpen("tool:current", []transcriptMessage{current}) {
		t.Fatal("detailed mode did not distinguish the current turn from history")
	}
	a.running["s"] = false
	if a.chatDetailOpen("tool:current", []transcriptMessage{current}) {
		t.Fatal("completion timing did not collapse after the turn settled")
	}
	a.settings.drafts["ui-chat"]["collapseTiming"] = "next-input"
	if !a.chatDetailOpen("tool:current", []transcriptMessage{current}) {
		t.Fatal("next-input timing collapsed the current turn too early")
	}
	a.transcript.rows = append(a.transcript.rows, transcriptMessage{ID: "u3", Role: "user"})
	if a.chatDetailOpen("tool:current", []transcriptMessage{current}) {
		t.Fatal("previous current turn did not become history after the next input")
	}
	a.expanded["tool:current"] = true
	if !a.chatDetailOpen("tool:current", []transcriptMessage{current}) {
		t.Fatal("explicit expansion did not override the history default")
	}
	a.settings.drafts["ui-chat"]["transcriptView"] = "verbose"
	a.expanded["tool:current"] = false
	if a.chatDetailOpen("tool:current", []transcriptMessage{current}) || !a.chatDetailOpen("tool:old", []transcriptMessage{old}) {
		t.Fatal("verbose mode ignored an explicit collapse or did not expand other details")
	}
}

func TestChatFooterCompactKeepsSpeedCacheAndContext(t *testing.T) {
	a := &desktop{}
	capacity, used := int64(10000), int64(2500)
	a.sessionMeta.Activity = &sessionActivity{Turns: 2, Steps: 7, DecodeMs: 1000, DecodeTokens: 50}
	a.sessionMeta.Usage = &sessionUsage{UncachedInputTokens: 100, CacheReadTokens: 300, OutputTokens: 100}
	a.sessionMeta.Context = &sessionContext{ContextWindow: &capacity, ProjectedTokens: &used}
	a.settings.drafts = map[string]map[string]any{"ui-chat": {"performanceUsage": "detailed"}}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.metadataFooter(c) })
	}, 1000, 200)
	view.Frame()
	full := strings.Join(view.Texts(), " ")
	for _, text := range []string{"2 轮", "7 步", "500 tok", "50 tok/s", "缓存命中 75%", "25%"} {
		if !strings.Contains(full, text) {
			t.Errorf("detailed footer missing %q: %s", text, full)
		}
	}
	a.settings.drafts["ui-chat"]["performanceUsage"] = "compact"
	view.Frame()
	compact := strings.Join(view.Texts(), " ")
	for _, text := range []string{"2 轮", "7 步", "500 tok"} {
		if strings.Contains(compact, text) {
			t.Errorf("compact footer retained %q: %s", text, compact)
		}
	}
	for _, text := range []string{"50 tok/s", "缓存命中 75%", "25%"} {
		if !strings.Contains(compact, text) {
			t.Errorf("compact footer removed %q: %s", text, compact)
		}
	}
}

func TestChatTranscriptLegacyModes(t *testing.T) {
	a := &desktop{}
	if got := a.chatTranscriptMode(); got != "standard" {
		t.Fatalf("default mode = %s", got)
	}
	a.settings.drafts = map[string]map[string]any{"ui-chat": {}}
	for _, legacy := range []string{"normal", "expanded"} {
		a.settings.drafts["ui-chat"]["transcriptView"] = legacy
		if got := a.chatTranscriptMode(); got != "detailed" {
			t.Errorf("legacy %s maps to %s", legacy, got)
		}
	}
}
