package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestChatSelectionFailuresAreVisibleAndKeepCurrentChoice(t *testing.T) {
	for _, tc := range []struct {
		name   string
		choose func(*desktop)
	}{
		{"model", func(a *desktop) { a.selectModel("other", "different", "high") }},
		{"preset", func(a *desktop) { a.selectAgentPreset("minimal") }},
		{"permission", func(a *desktop) { a.selectPermissionPreset("read-only") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &desktop{sessionID: "current", modelLabel: "Before"}
			a.project.Path = t.TempDir()
			a.sessionMeta.ModelSelection = &sessionModelSelection{Next: &sessionSelectedModel{Provider: "before", Model: "before"}}
			a.sessionMeta.AgentPreset = "standard"
			a.sessionMeta.PermissionPreset = "workspace-write"
			tc.choose(a)
			if a.notice == "" {
				t.Fatalf("%s selection was rejected without feedback in the chat", tc.name)
			}
			if a.settings.error != "" {
				t.Fatal("chat failure was stored in the hidden settings error channel")
			}
			if a.modelLabel != "Before" || a.sessionMeta.ModelSelection.Next.Model != "before" || a.sessionMeta.AgentPreset != "standard" || a.sessionMeta.PermissionPreset != "workspace-write" {
				t.Fatal("a rejected selection changed the current choice")
			}
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Children(func() { a.noticeBanner(c) })
			}, 900, 160)
			view.SetLocale("zh-CN")
			view.Frame()
			if !view.HasText(a.notice) {
				t.Fatalf("chat notice is not rendered: %q; %v", a.notice, view.Texts())
			}
			if dir := os.Getenv("DSH_MYGO_COMPATIBILITY_EVIDENCE"); dir != "" {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				file, err := os.Create(filepath.Join(dir, "selection-"+tc.name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(file, view.Image()); err != nil {
					_ = file.Close()
					t.Fatal(err)
				}
				if err := file.Close(); err != nil {
					t.Fatal(err)
				}
			}
			a.openSettings("general")
			if a.notice == "" {
				t.Fatal("opening settings erased the chat failure")
			}
		})
	}
}

func TestChatSelectionWriterHeldKeepsDiagnosticCause(t *testing.T) {
	err := fmt.Errorf("selection: %w", &dsh.RequestError{Code: "session/writer-held", Message: "held by another client"})
	text := selectionFailureNotice("切换模型", err)
	if !strings.Contains(text, "session/writer-held") || !strings.Contains(text, "切换模型") {
		t.Fatalf("writer-held feedback lost its operation or diagnostic: %q", text)
	}
	if !strings.Contains(text, "占用") && !strings.Contains(text, "使用") {
		t.Fatalf("writer-held feedback does not explain the occupied conversation: %q", text)
	}
}
