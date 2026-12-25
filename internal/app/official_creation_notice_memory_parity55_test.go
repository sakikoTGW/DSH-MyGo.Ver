//go:build windows

package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Pinned alpha.2: ui-creation-recommendations/src/client/info-store.ts:6-7,
// mount.ts:22-26 and Card.tsx:76-111. The shared boolean is an acknowledgement,
// while an explicit info toggle belongs to its own card. Storage and rendering
// stay real here; only the external actionCards transport is replaced.
const (
	creationNoticeMemoryKey55  = "creationInfoDismissed"
	creationNoticeMemoryCopy55 = "创建可能耗时较长，并消耗大量 token"
	creationNoticeMemoryInfo55 = "创建方式与 token 消耗"
)

type creationNoticeMemoryFixture55 struct {
	a       *desktop
	view    *ui.Tester
	acts    []string
	actMode string
}

func resetCreationNoticeDrafts55(t *testing.T) {
	t.Helper()
	previous := actionCardDrafts
	actionCardDrafts = map[string]*actionCardDraft{}
	t.Cleanup(func() { actionCardDrafts = previous })
}

func creationNoticeSeedPreferences55(t *testing.T, stateDir string, dismissed bool) []byte {
	t.Helper()
	fields := map[string]any{
		"theme": "dark", "locale": "zh-CN", "developerTools": true,
		"openInAppChoice": "code", "futureOwner": map[string]any{"nested": []any{"retained", true, float64(7)}},
		"mandatoryUpdatePolicy": map[string]any{"owner": "deployment", "enabled": true},
	}
	if dismissed {
		fields[creationNoticeMemoryKey55] = true
	}
	data, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "client-preferences.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func newCreationNoticeMemoryFixture55(t *testing.T, stateDir, session, cardID, project string, owner *desktop) *creationNoticeMemoryFixture55 {
	t.Helper()
	f := &creationNoticeMemoryFixture55{}
	f.a = actionCardTurn(t, "已整理好建议。\n\n```action-card\n{\"action\":\"create_personalized_page\",\"title\":\"新增个性化页面\",\"brief\":\"把任务看板加到右侧栏\",\"details\":{\"slot\":\"sidebar-right\"}}\n```")
	f.a.stateDir = stateDir
	if owner != nil {
		// Native detached renderers capture settings by value but share the root
		// desktop, as newRightbarWindowHost does without opening a real window.
		f.a.detachedRightbar = &rightbarNativeWindow{app: owner}
		f.a.settings = owner.settings
	}
	f.a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service != "actionCards" || len(args) == 0 || args[0] != f.a.sessionID {
			t.Fatalf("unexpected external transport address: %s/%s %#v", service, method, args)
		}
		switch method {
		case "view":
			done(actionCardHostResponse(t, f.a, nil), nil)
		case "act":
			card, ok := f.a.actionCardOf(f.a.transcript.rows[1], 1)
			if !ok || len(args) != 4 || args[1] != card.ID {
				t.Fatalf("native click addressed a different card: %#v", args)
			}
			verb, ok := args[2].(string)
			if !ok || verb != "create" && verb != "dismiss" {
				t.Fatalf("unexpected creation verb: %#v", args[2])
			}
			payload, ok := args[3].(map[string]any)
			if !ok || len(payload) != 1 || payload["slot"] != "sidebar-right" {
				t.Fatalf("native click lost its placement: %#v", args[3])
			}
			f.acts = append(f.acts, verb)
			switch f.actMode {
			case "transport":
				done(nil, errors.New("external transport lost reply"))
			case "refused":
				done(json.RawMessage(`{"status":"refused","reason":"read-only"}`), nil)
			case "unconfirmed":
				done(json.RawMessage(`{"status":"unconfirmed","reason":"unavailable"}`), nil)
			default:
				done(json.RawMessage(`{"status":"accepted"}`), nil)
			}
		default:
			t.Fatalf("unexpected external method: %s", method)
		}
	}
	f.view = ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(20).Children(func() { f.a.actionCardView(c, f.a.transcript.rows[1], 1) })
	}, 900, 650)
	f.view.SetLocale("zh-CN")
	f.show(session, cardID, project)
	return f
}

func (f *creationNoticeMemoryFixture55) show(session, cardID, project string) {
	f.a.sessionID = session
	f.a.project.Path = project
	f.a.transcript.rows[1].MessageID = cardID
	f.a.transcript.set(f.a.transcript.rows)
	f.view.Frame()
}

func (f *creationNoticeMemoryFixture55) click(t *testing.T, label string) {
	t.Helper()
	button, shown := f.view.AccessByRole(ui.RoleButton, label)
	if !shown || button.Disabled {
		t.Fatalf("fixture has no actionable %q control: shown=%v button=%+v texts=%v", label, shown, button, f.view.Texts())
	}
	if err := f.view.Click(label); err != nil {
		t.Fatal(err)
	}
	f.view.Frame()
}

func (f *creationNoticeMemoryFixture55) notice(t *testing.T, stage string, want bool) {
	t.Helper()
	if !f.view.HasText("新增个性化页面") {
		t.Fatalf("%s: production card did not render: %v", stage, f.view.Texts())
	}
	if got := f.view.HasText(creationNoticeMemoryCopy55); got != want {
		t.Errorf("%s: visible token-cost notice=%v, want %v; texts=%v", stage, got, want, f.view.Texts())
	}
}

func creationNoticeEvidence55(t *testing.T, view *ui.Tester, stage string) {
	t.Helper()
	root := os.Getenv("DSH_MYGO_CREATION_NOTICE_PARITY55_EVIDENCE")
	if root == "" {
		root = t.ArtifactDir()
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	name := strings.ReplaceAll(t.Name(), "/", "-") + "-" + stage + ".png"
	path := filepath.Join(root, name)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(file, view.Image())
	closeErr := file.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	t.Logf("native ui.Tester screenshot: %s", path)
}

func creationNoticeCheckDisk55(t *testing.T, stateDir string, want bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(stateDir, "client-preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if got, exists := fields[creationNoticeMemoryKey55]; !exists || got != want {
		t.Errorf("real client preference %q=%#v (present=%v), want %v", creationNoticeMemoryKey55, got, exists, want)
	}
	unknown := map[string]any{"nested": []any{"retained", true, float64(7)}}
	policy := map[string]any{"owner": "deployment", "enabled": true}
	if !reflect.DeepEqual(fields["futureOwner"], unknown) || !reflect.DeepEqual(fields["mandatoryUpdatePolicy"], policy) || fields["developerTools"] != true || fields["openInAppChoice"] != "code" {
		t.Errorf("dismissal/settings save lost existing preferences: %s", data)
	}
}

func TestCreationNoticeDismissMemoryParity55(t *testing.T) {
	for _, tc := range []struct{ name, label, verb string }{
		{"close-info", creationNoticeMemoryInfo55, ""},
		{"create", "创建", "create"},
		{"dismiss", "暂不需要", "dismiss"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetCreationNoticeDrafts55(t)
			stateDir := t.TempDir()
			creationNoticeSeedPreferences55(t, stateDir, false)
			projectA, projectB := filepath.Join(stateDir, "workspace-A"), filepath.Join(stateDir, "workspace-B")
			f := newCreationNoticeMemoryFixture55(t, stateDir, "memory-session-A", "card-A", projectA, nil)
			f.notice(t, "first offer", true)
			if !f.view.HasText(creationNoticeMemoryCopy55) {
				t.Fatal("RED precondition requires an initially visible cost notice")
			}
			creationNoticeEvidence55(t, f.view, "01-first-offer")
			f.click(t, tc.label)
			f.notice(t, "clicked card", false)
			creationNoticeEvidence55(t, f.view, "02-acknowledged-card")
			if tc.verb == "" && len(f.acts) != 0 || tc.verb != "" && !reflect.DeepEqual(f.acts, []string{tc.verb}) {
				t.Fatalf("native control dispatched verbs=%v, want %q", f.acts, tc.verb)
			}
			creationNoticeCheckDisk55(t, stateDir, true)
			f.show("memory-session-A", "card-B", projectA)
			f.notice(t, "another card in the same Session", false)
			creationNoticeEvidence55(t, f.view, "03-another-card")
			f.show("memory-session-B", "card-A", projectA)
			f.notice(t, "another Session", false)
			creationNoticeEvidence55(t, f.view, "04-another-session")
			f.show("memory-session-C", "card-A", projectB)
			f.notice(t, "another workspace", false)
			creationNoticeEvidence55(t, f.view, "05-another-workspace")
			f.a.settings.locale = "en"
			if err := f.a.saveClientPreferences(); err != nil {
				t.Fatal(err)
			}
			creationNoticeCheckDisk55(t, stateDir, true)
			// Rebuild every native card draft and desktop; only the real disk file
			// remains. A process-local bool or a remembered card cannot pass this.
			actionCardDrafts = map[string]*actionCardDraft{}
			restored := newCreationNoticeMemoryFixture55(t, stateDir, "memory-session-A", "card-A", projectA, nil)
			restored.notice(t, "desktop/card instance rebuilt from disk", false)
			creationNoticeEvidence55(t, restored.view, "06-rebuilt-from-disk")
		})
	}
}

func TestCreationNoticeInfoReopenIsLocalParity55(t *testing.T) {
	resetCreationNoticeDrafts55(t)
	stateDir := t.TempDir()
	creationNoticeSeedPreferences55(t, stateDir, false)
	project := filepath.Join(stateDir, "workspace")
	f := newCreationNoticeMemoryFixture55(t, stateDir, "reopen-session", "card-A", project, nil)
	f.notice(t, "first offer", true)
	f.click(t, creationNoticeMemoryInfo55)
	f.click(t, creationNoticeMemoryInfo55)
	f.notice(t, "explicitly reopened A", true)
	creationNoticeCheckDisk55(t, stateDir, true)
	creationNoticeEvidence55(t, f.view, "01-explicit-open-A")
	f.show("reopen-session", "card-B", project)
	f.notice(t, "B keeps the acknowledged shared default", false)
	// Open B explicitly, then close it. A's explicit-open override survives B's
	// acknowledgement; opening either card never resets the persistent bool.
	f.click(t, creationNoticeMemoryInfo55)
	f.notice(t, "explicitly reopened B", true)
	f.click(t, creationNoticeMemoryInfo55)
	f.notice(t, "B closed again", false)
	f.show("reopen-session", "card-A", project)
	f.notice(t, "A remains explicitly open after B closes", true)
	creationNoticeEvidence55(t, f.view, "02-A-override-survives")
	creationNoticeCheckDisk55(t, stateDir, true)
	actionCardDrafts = map[string]*actionCardDraft{}
	restored := newCreationNoticeMemoryFixture55(t, stateDir, "reopen-session", "card-A", project, nil)
	restored.notice(t, "local reopening does not survive instance reconstruction", false)
	creationNoticeEvidence55(t, restored.view, "03-rebuild-default-closed")
}

func TestCreationNoticeUsesRootOwnerParity55(t *testing.T) {
	resetCreationNoticeDrafts55(t)
	stateDir := t.TempDir()
	creationNoticeSeedPreferences55(t, stateDir, false)
	project := filepath.Join(stateDir, "workspace")
	main := newCreationNoticeMemoryFixture55(t, stateDir, "root-session", "root-card", project, nil)
	floating := newCreationNoticeMemoryFixture55(t, stateDir, "floating-session", "floating-card", project, main.a)
	main.notice(t, "main offer", true)
	floating.notice(t, "floating offer", true)
	main.click(t, creationNoticeMemoryInfo55)
	floating.view.Frame()
	floating.notice(t, "already mounted floating card observes root acknowledgement", false)
	creationNoticeEvidence55(t, floating.view, "01-floating-default-closed")
	floating.click(t, creationNoticeMemoryInfo55)
	floating.notice(t, "floating local reopen", true)
	creationNoticeCheckDisk55(t, stateDir, true)
	// The detached renderer captured settings before the acknowledgement.
	// Its ordinary appearance save must use the root's current notice bool.
	floating.a.settings.locale = "en"
	if err := floating.a.saveClientPreferences(); err != nil {
		t.Fatal(err)
	}
	creationNoticeCheckDisk55(t, stateDir, true)
	main.show("root-session-B", "root-card-B", project)
	main.notice(t, "root remains closed after floating local reopen/save", false)
	creationNoticeEvidence55(t, main.view, "02-root-remains-closed")
}

func TestCreationNoticeTransportFailureKeepsAcknowledgementParity55(t *testing.T) {
	for _, verb := range []string{"create", "dismiss"} {
		for _, mode := range []string{"transport", "refused", "unconfirmed"} {
			t.Run(verb+"/"+mode, func(t *testing.T) {
				resetCreationNoticeDrafts55(t)
				stateDir := t.TempDir()
				creationNoticeSeedPreferences55(t, stateDir, false)
				project := filepath.Join(stateDir, "workspace")
				f := newCreationNoticeMemoryFixture55(t, stateDir, "failed-session-A", "failed-card-A", project, nil)
				f.actMode = mode
				label := "创建"
				if verb == "dismiss" {
					label = "暂不需要"
				}
				f.click(t, label)
				f.notice(t, "failed/unconfirmed action still acknowledges current notice", false)
				if !reflect.DeepEqual(f.acts, []string{verb}) {
					t.Fatalf("notice handling blocked action dispatch: %v", f.acts)
				}
				creationNoticeCheckDisk55(t, stateDir, true)
				f.show("failed-session-B", "failed-card-B", project)
				f.notice(t, "external failure does not undo shared acknowledgement", false)
				creationNoticeEvidence55(t, f.view, "another-session-keeps-acknowledgement")
			})
		}
	}
}

func TestCreationNoticeStorageFailureKeepsMemoryParity55(t *testing.T) {
	for _, tc := range []struct{ name, label, verb string }{
		{"close-info", creationNoticeMemoryInfo55, ""}, {"create", "创建", "create"}, {"dismiss", "暂不需要", "dismiss"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetCreationNoticeDrafts55(t)
			stateDir := t.TempDir()
			original := creationNoticeSeedPreferences55(t, stateDir, false)
			path := filepath.Join(stateDir, "client-preferences.json")
			project := filepath.Join(stateDir, "workspace")
			f := newCreationNoticeMemoryFixture55(t, stateDir, "locked-session-A", "locked-card-A", project, nil)
			// Real Windows file sharing denies replacement, while reads still work.
			// This exercises the native atomic disk writer without mocking storage.
			wide, err := syscall.UTF16PtrFromString(path)
			if err != nil {
				t.Fatal(err)
			}
			handle, err := syscall.CreateFile(wide, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = syscall.CloseHandle(handle) })
			f.click(t, tc.label)
			if tc.verb != "" && !reflect.DeepEqual(f.acts, []string{tc.verb}) || tc.verb == "" && len(f.acts) != 0 {
				t.Fatalf("real storage failure blocked or invented action dispatch: %v", f.acts)
			}
			f.show("locked-session-B", "locked-card-B", project)
			f.notice(t, "write failure keeps the shared in-memory acknowledgement", false)
			creationNoticeEvidence55(t, f.view, "01-locked-disk-memory-closed")
			if err := f.a.saveClientPreferences(); err == nil {
				t.Fatal("real file lock did not reject native atomic preference replacement")
			}
			unchanged, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(unchanged, original) {
				t.Fatalf("failed atomic replacement changed existing preference bytes: err=%v bytes=%s", err, unchanged)
			}
			actionCardDrafts = map[string]*actionCardDraft{}
			restored := newCreationNoticeMemoryFixture55(t, stateDir, "locked-session-A", "locked-card-A", project, nil)
			restored.notice(t, "unpersisted acknowledgement does not survive a new desktop", true)
			creationNoticeEvidence55(t, restored.view, "02-rebuild-unpersisted-default-open")
		})
	}
}

func TestCreationNoticePreferencesSeedAndOrdinarySaveParity55(t *testing.T) {
	resetCreationNoticeDrafts55(t)
	stateDir := t.TempDir()
	creationNoticeSeedPreferences55(t, stateDir, true)
	project := filepath.Join(stateDir, "workspace")
	f := newCreationNoticeMemoryFixture55(t, stateDir, "seeded-session", "seeded-card", project, nil)
	f.notice(t, "existing real preference hides first offer", false)
	creationNoticeEvidence55(t, f.view, "01-seeded-preference-closed")
	f.click(t, creationNoticeMemoryInfo55)
	f.notice(t, "seeded preference can be locally reopened", true)
	creationNoticeCheckDisk55(t, stateDir, true)
	f.a.settings.theme = "light"
	if err := f.a.saveClientPreferences(); err != nil {
		t.Fatal(err)
	}
	creationNoticeCheckDisk55(t, stateDir, true)
	actionCardDrafts = map[string]*actionCardDraft{}
	restored := newCreationNoticeMemoryFixture55(t, stateDir, "seeded-session", "seeded-card", project, nil)
	restored.notice(t, "ordinary preference save preserves acknowledgement on rebuild", false)
	creationNoticeEvidence55(t, restored.view, "02-settings-save-rebuild-closed")
}
