package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// The desktop's own apply-inject.client.spec.tsx:565-648 is the oracle:
// paths remain absolute, ordinary files/folders are references, raster images
// upload, selected text survives, and invalid batches have no side effects.
func TestComposerDesktopIntakeReferencesPathsAndUploadsOnlyRasterImages(t *testing.T) {
	dir, paths := writeComposerTestFiles(t, "a note.txt", "shot.PNG", "b note.txt")
	folder := filepath.Join(dir, "my project")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	stubComposerAttachments(t, nil, "r-image")
	var uploaded []string
	composerStageUpload = func(_ context.Context, _ *dsh.Client, session, path string) (composerUpload, error) {
		if session != "s1" {
			t.Fatalf("upload session = %q, want s1", session)
		}
		uploaded = append(uploaded, path)
		return composerUpload{ReceiptID: "r-image"}, nil
	}
	a := &desktop{sessionID: "s1", client: &dsh.Client{}}
	a.project.Path = dir
	a.setComposerDraftText("读取后续")
	doc := a.composerDraftDocument()
	doc.SetSelection(2, 0) // Reversed selection still inserts after its end.
	a.addComposerFiles(nil, []string{paths[0], paths[1], folder, paths[2]})
	want := "读取 @\"" + paths[0] + "\" @\"" + folder + "/\" @\"" + paths[2] + "\" 后续"
	if a.draft != want || a.composerPromptText() != want {
		t.Fatalf("draft=%q prompt=%q; want %q", a.draft, a.composerPromptText(), want)
	}
	if len(uploaded) != 1 || uploaded[0] != paths[1] {
		t.Fatalf("uploads=%v; only the PNG may upload", uploaded)
	}
	if list := a.composerAttachmentList(); len(list) != 1 || list[0].Path != paths[1] {
		t.Fatalf("rail=%+v; ordinary files and folders must not be staged", list)
	}
	refs := a.composerDraftReferences()
	if len(refs) != 3 || refs[0].ID != paths[0] || refs[1].ID != folder || refs[1].Kind != "folder" || refs[2].ID != paths[2] {
		t.Fatalf("reference order/identity=%+v", refs)
	}
	if refs[0].Title != "a note.txt" || refs[1].Title != "my project/" {
		t.Fatalf("chip labels=%+v; labels must not replace canonical paths", refs)
	}
	a.project.Path = t.TempDir()
	if got := a.composerPromptText(); got != want {
		t.Fatalf("moving cwd changed the references to %q", got)
	}
	doc.Undo()
	a.syncComposerDraftFromDocument()
	if a.draft != "读取后续" || len(a.composerDraftReferences()) != 0 {
		t.Fatalf("one undo left %q / %+v", a.draft, a.composerDraftReferences())
	}
}

func TestComposerDesktopIntakeRejectsInvalidLaterPathBeforeAnyMutation(t *testing.T) {
	dir, paths := writeComposerTestFiles(t, "good.txt", "shot.png")
	stubComposerAttachments(t, nil, "must-not-upload")
	uploads := 0
	composerStageUpload = func(_ context.Context, _ *dsh.Client, _, _ string) (composerUpload, error) {
		uploads++
		return composerUpload{ReceiptID: "must-not-upload"}, nil
	}
	for _, bad := range []string{"bad\"name", "bad\nname", "bad\u0085name"} {
		a := &desktop{sessionID: "s1"}
		a.setComposerDraftText("keep this text")
		a.addComposerFiles(nil, []string{paths[0], paths[1], filepath.Join(dir, bad)})
		if a.draft != "keep this text" || len(a.composerAttachmentList()) != 0 || uploads != 0 {
			t.Fatalf("invalid batch mutated draft=%q rail=%+v uploads=%d", a.draft, a.composerAttachmentList(), uploads)
		}
		if a.notice != "路径含有无法引用的字符，请改名后再试" {
			t.Fatalf("unsafe path notice=%q", a.notice)
		}
	}
}

func TestComposerDesktopOrdinaryFileCanSendWithoutAnUploadReceipt(t *testing.T) {
	_, paths := writeComposerTestFiles(t, "note.txt", "vector.svg", "photo.bmp")
	stubComposerAttachments(t, nil, "must-not-upload")
	a := &desktop{sessionID: "s1", client: &dsh.Client{}}
	a.addComposerFiles(nil, paths)
	if !a.composerSendable() || a.composerUploading() || len(a.readyComposerReceipts()) != 0 {
		t.Fatalf("ordinary references incorrectly require receipts: draft=%q rail=%+v", a.draft, a.composerAttachmentList())
	}
	if refs := a.composerDraftReferences(); len(refs) != 3 {
		t.Fatalf("SVG and BMP are file references, not accepted raster uploads: %+v", refs)
	}
}

func TestComposerFileMentionMatchesDesktopGrammar(t *testing.T) {
	for _, tc := range []struct {
		path string
		dir  bool
		want string
	}{
		{`C:\proj\notes.md`, false, `@C:\proj\notes.md`},
		{`C:\my project`, true, `@"C:\my project/"`},
		{"/Users/me/notes.md", false, "@/Users/me/notes.md"},
		{"/Users/me/my project", true, `@"/Users/me/my project/"`},
		{"/proj/a\u00a0b.txt", false, "@\"/proj/a\u00a0b.txt\""},
		{"/proj/a\ufeffb.txt", false, "@\"/proj/a\ufeffb.txt\""},
	} {
		got, ok := composerFileMention(tc.path, tc.dir)
		if !ok || got != tc.want {
			t.Errorf("mention(%q,%v)=%q,%v; want %q", tc.path, tc.dir, got, ok, tc.want)
		}
	}
}

func TestComposerReferenceUsesOfficialTransparentRestingTreatment(t *testing.T) {
	ref := composerReference{Kind: "file", ID: `/proj/long.txt`, Title: strings.Repeat("long", 50)}
	atom := composerReferenceAttachment(ref)
	if atom.Width > 240 || atom.Height != 24 || atom.Name != ref.Title {
		t.Fatalf("inline reference=%+v; upstream caps width, inherits 14/24, preserves full label", atom)
	}
	// A native paint assertion, not a self-derived styling constant: the 4px
	// resting padding must show the white canvas, not a permanent accent pill.
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Box(c).Fill().Background(ui.Hex("#ffffff")).Draw(func(p *ui.Painter, _ ui.Rect) {
			atom.Draw(p, ui.Rect{X: 20, Y: 20, W: atom.Width, H: atom.Height})
		})
	}, 300, 64)
	pixel := view.Image().RGBAAt(22, 32)
	if pixel.R != 255 || pixel.G != 255 || pixel.B != 255 || pixel.A != 255 {
		t.Fatalf("resting reference padding=%v; official resting background is transparent", pixel)
	}
	// The atom keeps identity through editor edits, including deletion.
	a := &desktop{}
	a.insertComposerReference(ref)
	doc := a.composerDraftDocument()
	doc.SetSelection(0, 1)
	doc.InsertText("")
	a.syncComposerDraftFromDocument()
	if len(a.composerDraftReferences()) != 0 || a.composerPromptText() != "" {
		t.Fatal("deleting the file chip left an invisible reference in the prompt")
	}
}
