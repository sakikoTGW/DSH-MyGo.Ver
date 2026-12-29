package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestComposerEnterPendingReferenceDecoration(t *testing.T) {
	for _, tc := range []struct {
		name, draft, editAfterEnter string
	}{
		{"link only", "请检查 @notes.md 的内容", ""},
		{"later text edit", "请检查这份文档", "，还有附件"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The pending attachment makes sendDraft observable synchronously
			// without connecting a client, reading a file, or sending anything.
			a := &desktop{sessionID: "test", focusInput: true, composerFiles: map[string][]*composerAttachment{
				"test": {{Name: "sample.txt", Uploading: true}},
			}}
			a.project.Path = t.TempDir()
			doc := a.composerDraftDocument()
			var nextEdit string
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				if nextEdit != "" {
					doc.InsertText(nextEdit)
					nextEdit = ""
				}
				a.composerCard(c)
			}, 760, 300)
			view.SetLocale("zh-CN")
			view.Frame()
			if !view.Focused("消息") || a.notice != "" {
				t.Fatal("expected a ready composer")
			}
			// Insert directly so the editor sees Enter before any frame has
			// decorated the new text. A later edit runs just before consumption.
			doc.InsertText(tc.draft)
			nextEdit = tc.editAfterEnter
			view.Key(0, ui.KeyEnter)
			view.Frame()
			if got := a.composerDraftText(); got != tc.draft+tc.editAfterEnter {
				t.Fatalf("unexpected draft %q", got)
			}
			if tc.editAfterEnter == "" {
				if len(a.typedRefs) != 1 || a.notice != "附件上传中，请稍候" {
					t.Fatalf("Enter did not reach sendDraft after link decoration: refs=%d notice=%q", len(a.typedRefs), a.notice)
				}
			} else if a.notice != "" {
				t.Fatalf("stale Enter reached sendDraft after a real edit: %q", a.notice)
			}
		})
	}
}
