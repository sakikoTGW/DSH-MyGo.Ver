package app

import (
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCommandCleanupStoredDraftAndOwnerProtection(t *testing.T) {
	for _, change := range []string{"hidden-suffix", "hidden-replacement", "hidden-same-label", "reconnected", "workspace-retained", "workspace-disposed"} {
		t.Run(change, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			file := f.staged("owned.pdf", "receipt-owned")
			f.view.Frame()
			f.view.Type("/计划 Review ")
			f.a.insertComposerReference(composerReference{Kind: composerReferenceSession, ID: "submitted", Title: "同名"})
			f.view.Frame()
			submission, _ := f.a.captureHostCommandSubmission()
			oldPath := f.a.project.Path
			if change == "reconnected" {
				f.a.client = nil
				f.a.notice = "new connection"
			} else {
				if change == "hidden-suffix" {
					f.view.Type("🙂 下一条 ")
					f.a.insertComposerReference(composerReference{Kind: composerReferenceSession, ID: "suffix", Title: "新参考"})
				} else if change == "hidden-replacement" || change == "hidden-same-label" {
					f.view.Key(ui.Cmd, ui.KeyA)
					f.view.Key(0, ui.KeyBackspace)
					if change == "hidden-replacement" {
						f.view.Type("replacement")
					} else {
						f.view.Type("/计划 Review ")
						f.a.insertComposerReference(composerReference{Kind: composerReferenceSession, ID: "replacement", Title: "同名"})
					}
				}
				f.view.Frame()
				if !f.a.flushDraft() {
					t.Fatal(f.a.notice)
				}
				if strings.HasPrefix(change, "workspace-") {
					project, err := f.a.store.Select(t.TempDir())
					if err != nil {
						t.Fatal(err)
					}
					f.a.runtimes = map[string]*projectRuntime{oldPath: {client: f.a.client}}
					if change == "workspace-disposed" {
						delete(f.a.runtimes, oldPath)
					}
					f.a.project = project
				}
				if !f.a.activateComposerSession("two", false) {
					t.Fatal(f.a.notice)
				}
				f.a.sessionID = "two"
				if strings.HasPrefix(change, "workspace-") {
					f.a.client = nil
				}
				f.a.setComposerDraftText("selected draft")
			}
			current := f.a.composerDraftSnapshot()
			f.a.completeHostCommandSubmission(submission, hostCommandSettlement{accepted: true, notice: "old accepted"}, true)
			if !composerSnapshotsEqual(current, f.a.composerDraftSnapshot()) {
				t.Fatal("stale or hidden-owner settlement changed the selected semantic draft")
			}
			stale := change == "reconnected" || change == "workspace-disposed"
			if stale {
				if !reflect.DeepEqual(f.a.composerFiles["one"], []*composerAttachment{file}) || file.uploadRevision != 0 {
					t.Fatal("disposed runtime released a draft attachment from another generation")
				}
				return
			}
			if len(f.a.composerFiles["one"]) != 0 || file.uploadRevision != 1 {
				t.Fatal("accepted hidden-session command kept its submitted attachment")
			}
			var stored = submission.draft
			for _, project := range f.a.store.Snapshot().Projects {
				if project.Path == oldPath {
					stored = project.ComposerDraft("one")
				}
			}
			switch change {
			case "hidden-suffix":
				if !strings.HasPrefix(stored.Text, "🙂 下一条 ") || len(stored.References) != 1 || stored.References[0].ID != "suffix" || stored.References[0].Offset != len([]rune("🙂 下一条 ")) {
					t.Fatalf("stored suffix lost text, reference identity or rune offsets: %+v", stored)
				}
			case "hidden-replacement":
				if stored.Text != "replacement" {
					t.Fatalf("stored replacement was erased: %+v", stored)
				}
			case "hidden-same-label":
				if len(stored.References) != 1 || stored.References[0].ID != "replacement" {
					t.Fatalf("stored same-label reference was erased: %+v", stored)
				}
			default:
				if stored.Text != "" || len(stored.References) != 0 {
					t.Fatalf("submitted hidden workspace draft was retained: %+v", stored)
				}
			}
		})
	}
}

func TestCommandCleanupAttachmentIdentityAndRevision(t *testing.T) {
	for _, change := range []string{"remove-and-readd-same-receipt", "new-upload-revision"} {
		t.Run(change, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			original := f.staged("same.pdf", "same-receipt")
			f.view.Frame()
			f.view.Type("/计划 Review")
			f.view.Key(0, ui.KeyEnter)
			f.submitted(t)
			var fresh *composerAttachment
			if change == "remove-and-readd-same-receipt" {
				if err := f.view.Click("移除附件"); err != nil {
					t.Fatal(err)
				}
				fresh = f.staged("same.pdf", "same-receipt")
			} else {
				original.cancelComposerUpload()
				original.ReceiptID, original.Uploading = "", true
				fresh = original
			}
			f.view.Frame()
			f.settle(t, "success")
			var expectedRevision uint64
			if change == "new-upload-revision" {
				expectedRevision = 1
			}
			if !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{fresh}) || fresh.uploadRevision != expectedRevision {
				t.Fatal("old acceptance consumed a newly staged identity or restarted upload")
			}
		})
	}
}
