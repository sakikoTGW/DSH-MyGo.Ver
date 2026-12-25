package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// The pinned ui-input-trigger controller owns its menu per Session binding and
// stamps draftRev; input/facade.ts rejects stale claim/reference/text spans.
// These fixtures use a real richtext editor and queue picks through its OnKey.
func TestComposerMenuQueuedOwnerParity56(t *testing.T) {
	for _, action := range composerMenuOwnerActions56 {
		for _, transition := range []string{"same-workspace", "cross-workspace", "return-same-id", "rebuilt-document", "changed-text", "same-text-new-revision"} {
			t.Run(action+"/"+transition, func(t *testing.T) {
				f := newComposerMenuOwnerFixture56(t, action)
				var want workspace.DraftSnapshot
				f.onPick = func() {
					f.navigate(t, transition)
					want = f.a.composerDraftSnapshot()
				}
				key := ui.KeyEnter
				if action == "directory-drill" {
					key = ui.KeyTab
				}
				f.view.Key(0, key)
				f.view.Frame()
				if f.onPick != nil {
					t.Fatal("the real editor did not queue the menu pick before navigation")
				}
				if got := f.a.composerDraftSnapshot(); !composerSnapshotsEqual(got, want) {
					t.Errorf("a queued %s from the previous owner changed the current draft/references: got=%+v want=%+v", action, got, want)
				}
				if f.runs != 0 || f.activations != 0 {
					t.Errorf("a stale menu invoked a callback: run=%d activate=%d", f.runs, f.activations)
				}
			})
		}
	}
}

func TestComposerMenuCurrentOwnerParity56(t *testing.T) {
	for _, action := range composerMenuOwnerActions56 {
		t.Run(action, func(t *testing.T) {
			assertComposerMenuInvalidSpans56(t, action)
			f := newComposerMenuOwnerFixture56(t, action)
			before := f.a.composerDraftSnapshot()
			key := ui.KeyEnter
			if action == "directory-drill" {
				key = ui.KeyTab
			}
			f.view.Key(0, key)
			f.view.Frame()
			switch action {
			case "run":
				if f.runs != 1 || strings.Contains(f.a.draft, "/设置") {
					t.Fatalf("current owner command did not consume its token once: runs=%d draft=%q", f.runs, f.a.draft)
				}
			case "sticky":
				if f.runs != 1 || !composerSnapshotsEqual(f.a.composerDraftSnapshot(), before) {
					t.Fatalf("current owner launcher changed its zero-length span: runs=%d draft=%+v", f.runs, f.a.composerDraftSnapshot())
				}
			case "native-activate":
				if f.activations != 1 || !composerSnapshotsEqual(f.a.composerDraftSnapshot(), before) {
					t.Fatalf("native activation did not retain its original draft: activations=%d draft=%+v", f.activations, f.a.composerDraftSnapshot())
				}
			case "claim":
				if !strings.HasPrefix(f.a.draft, "/claimed ") {
					t.Fatalf("current owner claim was not inserted: %q", f.a.draft)
				}
			case "file", "path", "session":
				refs := f.a.composerDraftReferences()
				if len(refs) != 2 || refs[1].ID != "keep-id" {
					t.Fatalf("current owner reference lost the existing suffix atom: %+v", refs)
				}
				if action == "session" && refs[0].ID != "picked-session" || action != "session" && refs[0].ID != filepath.Join(f.pathA, "alpha.txt") {
					t.Fatalf("reference was resolved against another owner: %+v", refs)
				}
			case "directory-drill":
				if !strings.HasPrefix(f.a.draft, "@src/") || len(f.a.composerDraftReferences()) != 1 {
					t.Fatalf("current owner directory pick did not retain a literal path: %+v", f.a.composerDraftSnapshot())
				}
			}
		})
	}
}

func TestComposerMenuStableEditorNavigationParity56(t *testing.T) {
	for _, action := range []string{"file", "session", "run", "sticky"} {
		for _, transition := range []string{"same-workspace", "cross-workspace", "rebuilt-document"} {
			t.Run(action+"/"+transition, func(t *testing.T) {
				f := newComposerMenuOwnerFixture56(t, "file")
				// Replace the fixture view with the complete production composer:
				// its stable keyed editor must bind its menu before consuming a pick.
				f.a.sessions = []dsh.Session{{ID: "picked-session", Title: "picked-session-title", CWD: f.pathA}}
				token, row := "@alpha", "alpha.txt"
				if action == "session" {
					token, row = "@picked-session-title", "picked-session-title"
				} else if action == "run" {
					token, row = "/设置", "设置"
				} else if action == "sticky" {
					token, row = "", "设置"
				}
				f.a.restoreComposerDraft(composerMenuOwnerSnapshot56(token))
				doc := f.a.composerDraftDocument()
				at := len([]rune(token))
				doc.SetSelection(at, at)
				f.a.focusInput = true
				f.view = ui.NewTester(func(c *ui.Context) {
					c.SetTheme(workbenchTheme)
					if f.beforeFrame != nil {
						f.beforeFrame()
					}
					c.SetKeyboardObserver(func(event ui.InputEvent, prevented bool) bool {
						if event.Kind == ui.InputKeyDown && event.Key == ui.KeyEnter && f.onPick != nil {
							if !prevented {
								t.Error("the old menu did not own Enter before navigation")
							}
							pick := f.onPick
							f.onPick = nil
							pick()
						}
						return false
					})
					ui.Column(c).Fill().Padding(24).Children(func() { ui.Spacer(c); f.a.composerCard(c) })
				}, 1000, 700)
				f.view.SetLocale("zh-CN")
				f.view.Frame()
				if action == "sticky" {
					if err := f.view.Click("打开命令菜单"); err != nil {
						t.Fatal(err)
					}
					// Select the visible Settings row with the pointer. Navigation
					// happens on the second build, after the row queued its pick.
					f.queuePointerNavigation(t, row, transition)
				} else {
					if !f.view.HasText(row) {
						t.Fatalf("production menu row %q is missing: %q", row, f.view.Texts())
					}
					var want workspace.DraftSnapshot
					f.onPick = func() { f.navigate(t, transition); want = f.a.composerDraftSnapshot() }
					f.view.Key(0, ui.KeyEnter)
					f.view.Frame()
					if f.onPick != nil || !composerSnapshotsEqual(f.a.composerDraftSnapshot(), want) {
						t.Errorf("production queued %s changed another editor: got=%+v want=%+v", action, f.a.composerDraftSnapshot(), want)
					}
				}
				if f.a.panel != "" {
					t.Errorf("the old command ran against the new composer: panel=%q", f.a.panel)
				}
				if transition == "cross-workspace" {
					composerMenuOwnerImage56(t, f.view)
				}
			})
		}
	}
}

func TestComposerMenuBreadcrumbOwnerParity56(t *testing.T) {
	for _, transition := range []string{"same-workspace", "cross-workspace", "return-same-id", "rebuilt-document", "changed-text", "same-text-new-revision"} {
		t.Run(transition, func(t *testing.T) {
			f := newComposerMenuOwnerFixture56(t, "file")
			f.a.restoreComposerDraft(composerMenuOwnerSnapshot56("@src"))
			f.a.composerDraftDocument().SetSelection(4, 4)
			f.a.focusInput = true
			f.view = ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				if f.beforeFrame != nil {
					f.beforeFrame()
				}
				ui.Column(c).Fill().Padding(24).Children(func() { ui.Spacer(c); f.a.composerCard(c) })
			}, 1000, 700)
			f.view.SetLocale("zh-CN")
			f.view.Frame()
			f.view.Key(0, ui.KeyTab)
			f.view.Frame()
			if !strings.HasPrefix(f.a.draft, "@src/") || !f.view.HasText("工作区") {
				t.Fatalf("real directory drill did not open its breadcrumb: draft=%q texts=%q", f.a.draft, f.view.Texts())
			}
			f.queuePointerNavigation(t, "工作区", transition)
			if transition == "cross-workspace" {
				composerMenuOwnerImage56(t, f.view)
			}
		})
	}
}

func TestComposerMenuSubmissionOwnerSurvivesNavigationParity56(t *testing.T) {
	for _, transition := range []string{"same-workspace", "cross-workspace"} {
		t.Run(transition, func(t *testing.T) {
			f := newComposerMenuOwnerFixture56(t, "file")
			submission := &hostCommandSubmission{owner: composerDraftKey{f.pathA, "owner-a"}, draft: f.a.composerDraftSnapshot(), completed: make(chan hostCommandSettlement, 1)}
			f.menu.submission = submission
			f.navigate(t, transition)
			want := f.a.composerDraftSnapshot()
			f.view.Frame()
			if f.menu.submission != submission {
				t.Fatal("rebinding the menu dropped its independently owned command settlement")
			}
			submission.completed <- hostCommandSettlement{}
			f.view.Frame()
			if f.menu.submission != nil || !composerSnapshotsEqual(f.a.composerDraftSnapshot(), want) {
				t.Fatalf("previous-owner command did not settle without editing the current draft: pending=%v draft=%+v", f.menu.submission != nil, f.a.composerDraftSnapshot())
			}
		})
	}
}

func assertComposerMenuInvalidSpans56(t *testing.T, action string) {
	t.Helper()
	for _, invalid := range []string{"negative-start", "past-document", "reversed", "wrong-token"} {
		f := newComposerMenuOwnerFixture56(t, action)
		before, revision := f.a.composerDraftSnapshot(), f.a.composerDraftDocument().Version()
		f.onPick = func() {
			switch invalid {
			case "negative-start":
				f.menu.start = -1
			case "past-document":
				f.menu.end = f.a.composerDraftDocument().Text().Len() + 1
			case "reversed":
				f.menu.start, f.menu.end = 1, 0
			case "wrong-token":
				if action == "sticky" {
					f.menu.end++
				} else {
					f.menu.query += "stale"
				}
			}
		}
		key := ui.KeyEnter
		if action == "directory-drill" {
			key = ui.KeyTab
		}
		f.view.Key(0, key)
		f.view.Frame()
		if f.onPick != nil || f.a.composerDraftDocument().Version() != revision || !composerSnapshotsEqual(f.a.composerDraftSnapshot(), before) || f.runs != 0 || f.activations != 0 {
			t.Fatalf("%s %s span changed a current-owner draft or ran its callback: draft=%+v runs=%d activations=%d", action, invalid, f.a.composerDraftSnapshot(), f.runs, f.activations)
		}
	}
}

var composerMenuOwnerActions56 = []string{"file", "path", "session", "directory-drill", "run", "claim", "native-activate", "sticky"}

type composerMenuOwnerFixture56 struct {
	a                   *desktop
	view                *ui.Tester
	menu                *composerTriggerMenu
	pathA, pathB        string
	onPick, beforeFrame func()
	runs, activations   int
}

func newComposerMenuOwnerFixture56(t *testing.T, action string) *composerMenuOwnerFixture56 {
	t.Helper()
	mentionIndexOwnerPreserve(t)
	f := &composerMenuOwnerFixture56{a: &desktop{sessionID: "owner-a", focusInput: true}, pathA: t.TempDir(), pathB: t.TempDir()}
	for _, path := range []string{filepath.Join(f.pathA, "alpha.txt"), filepath.Join(f.pathA, "src", "child.txt")} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("candidate"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.a.project = workspace.Project{Path: f.pathA, SessionID: f.a.sessionID}
	token := "@alpha"
	if action == "run" || action == "claim" || action == "native-activate" {
		token = "/设置"
	} else if action == "sticky" {
		token = ""
	}
	f.a.restoreComposerDraft(composerMenuOwnerSnapshot56(token))
	f.a.composerDraftDocument().SetSelection(len([]rune(token)), len([]rune(token)))
	var menu *composerTriggerMenu
	var gesture composerGestureState
	openSticky := action == "sticky"
	f.view = ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		c.SetKeyboardObserver(func(event ui.InputEvent, prevented bool) bool {
			if event.Kind == ui.InputKeyDown && (event.Key == ui.KeyEnter || event.Key == ui.KeyTab) && f.onPick != nil {
				if !prevented {
					t.Error("the fixture did not queue a real editor menu pick")
				}
				pick := f.onPick
				f.onPick = nil
				pick()
			}
			return false
		})
		if f.beforeFrame != nil {
			f.beforeFrame()
		}
		ui.Column(c).Fill().Padding(24).Children(func() {
			ui.Spacer(c)
			doc := f.a.composerDraftDocument()
			input := richtext.EditorBase(c, doc, richtext.EditorOptions{Label: "消息", NoMarkdown: true, OnKey: func(key ui.Key, mods ui.Modifiers) bool { return f.a.composerRichKey(menu, &gesture, key, mods) }}).FillWidth().Height(80)
			menu = ui.Local(input, "composer-trigger-menu", newComposerTriggerMenu)
			f.menu = menu
			if f.a.focusInput {
				input.Focus()
				f.a.focusInput = false
			}
			if menu.pick >= 0 {
				f.a.applyRichComposerTriggerPick(menu)
			}
			f.a.trackRichComposerTrigger(doc, input, menu)
			if openSticky {
				f.a.toggleRichCommandList(doc, input, menu)
				openSticky = false
			}
			if menu.open {
				item := triggerItem{name: "Pick original owner"}
				switch action {
				case "file":
					item.path = "alpha.txt"
				case "path":
					item.path = filepath.Join(f.pathA, "alpha.txt")
				case "session":
					item.sessionID, item.name = "picked-session", "picked"
				case "directory-drill":
					item.path, item.dir = "src", true
				case "run", "sticky":
					item.run = func() { f.runs++ }
				case "claim":
					item.claim = "/claimed "
				case "native-activate":
					item.activate = func(map[string]any) { f.activations++ }
				}
				menu.items, menu.highlight = []triggerItem{item}, 0
			}
		})
	}, 900, 500)
	f.view.SetLocale("zh-CN")
	f.view.Frame()
	if menu == nil || !menu.open {
		t.Fatalf("the original trigger menu did not open: %q", f.view.Texts())
	}
	return f
}

func composerMenuOwnerSnapshot56(token string) workspace.DraftSnapshot {
	text := token + " suffix @keep"
	return workspace.DraftSnapshot{Text: text, References: []workspace.DraftReference{{Kind: composerReferenceSession, ID: "keep-id", Title: "keep", Offset: len([]rune(token + " suffix ")), Length: 5}}}
}

func (f *composerMenuOwnerFixture56) navigate(t *testing.T, transition string) {
	t.Helper()
	current := f.a.composerDraftSnapshot()
	switch transition {
	case "same-workspace", "cross-workspace":
		if transition == "cross-workspace" {
			f.a.project.Path = f.pathB
		}
		f.a.sessionID = "owner-b"
		f.a.restoreProjectComposerDraft(workspace.Project{Path: f.a.project.Path, SessionID: f.a.sessionID, Drafts: map[string]workspace.DraftSnapshot{f.a.sessionID: composerMenuOwnerSnapshot56("B 的未提交草稿")}})
	case "return-same-id":
		f.a.sessionID = "owner-b"
		f.a.restoreComposerDraft(composerMenuOwnerSnapshot56("B"))
		f.a.sessionID = "owner-a"
		f.a.restoreProjectComposerDraft(workspace.Project{Path: f.pathA, SessionID: f.a.sessionID, Drafts: map[string]workspace.DraftSnapshot{f.a.sessionID: current}})
	case "rebuilt-document":
		f.a.composerState = nil
		f.a.restoreProjectComposerDraft(workspace.Project{Path: f.pathA, SessionID: f.a.sessionID, Drafts: map[string]workspace.DraftSnapshot{f.a.sessionID: current}})
	case "changed-text":
		doc := f.a.composerDraftDocument()
		doc.SetSelection(doc.Text().Len(), doc.Text().Len())
		doc.InsertText(" 新编辑")
		f.a.syncComposerDraftFromDocument()
	case "same-text-new-revision":
		doc := f.a.composerDraftDocument()
		doc.SetText(doc.Text())
	default:
		t.Fatalf("unknown owner transition %q", transition)
	}
}

func (f *composerMenuOwnerFixture56) queuePointerNavigation(t *testing.T, row, transition string) {
	t.Helper()
	bounds, ok := f.view.Find(row)
	if !ok {
		t.Fatalf("production row %q missing: %q", row, f.view.Texts())
	}
	x, y := bounds.X+bounds.W/2, bounds.Y+bounds.H/2
	f.view.Press(x, y)
	builds := 0
	var want workspace.DraftSnapshot
	f.beforeFrame = func() {
		builds++
		if builds == 2 {
			f.beforeFrame = nil
			f.navigate(t, transition)
			want = f.a.composerDraftSnapshot()
		}
	}
	f.view.Release(x, y)
	f.view.Frame()
	if f.beforeFrame != nil {
		t.Fatal("pointer selection did not queue a next-frame menu pick")
	}
	if !composerSnapshotsEqual(f.a.composerDraftSnapshot(), want) {
		t.Errorf("queued pointer pick from %s changed the new draft/references: got=%+v want=%+v", row, f.a.composerDraftSnapshot(), want)
	}
}

func composerMenuOwnerImage56(t *testing.T, view *ui.Tester) {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_COMPOSER_OWNER_PARITY56_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, strings.ReplaceAll(t.Name(), "/", "-")+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
}
