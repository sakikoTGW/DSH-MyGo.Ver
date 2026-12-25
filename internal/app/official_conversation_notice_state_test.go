package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A displayed tool card owns real ui.Local disclosure state. A transient
// error notice must not close it or discard the history around it.
func TestConversationNoticePreservesExpandedReadCard(t *testing.T) {
	a, _, _ := workspaceSwitchFixture(t)
	a.sessionID = "notice-state"
	a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": "verbose"}}
	a.expanded = map[string]bool{"tool:tool:notice-read": true}
	tool := readCardFixture(t)
	tool.CallID = "notice-read"
	a.transcript.rows = []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "keep the source visible"},
		{ID: "tool:notice-read", Role: "tool", Kind: "tool", Tool: tool},
	}
	view := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.mainPane(c) }, 1200, 1000)
	view.SetLocale("zh-CN")
	view.Frame()
	if err := view.Click("… 其余 2 行"); err != nil {
		t.Fatalf("expand source: %v; %q", err, view.Texts())
	}
	view.Frame()
	for index, notice := range []string{"", "DeepSeek Messages transport failed", "", "DeepSeek Messages transport failed"} {
		a.notice = notice
		view.Frame()
		for _, want := range []string{"keep the source visible", "line 45", "line 46", "收起"} {
			if !view.HasText(want) {
				t.Fatalf("notice transition %d reset content/disclosure: missing %q; %q", index, want, view.Texts())
			}
		}
		if dir := os.Getenv("DSH_MYGO_IMPORT_FIX_EVIDENCE"); dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			name := "notice-hidden.png"
			if notice != "" {
				name = "notice-shown.png"
			}
			file, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(file, view.Image())
			_ = file.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}
