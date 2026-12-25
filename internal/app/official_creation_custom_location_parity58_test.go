package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func creationCustomLocationEvidence58(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_CARDS58_EVIDENCE")
	if directory == "" {
		directory = t.ArtifactDir()
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	name = filepath.Join(directory, name+".png")
	file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("native ui.Tester screenshot: %s", name)
}

func TestCreationCardCustomLocationJavascriptTrimParity58(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
		disabled          bool
	}{
		{"interleaved-whitespace-bom-is-empty", " \uFEFF\t\uFEFF \n", "", true},
		{"text-with-interleaved-whitespace-bom", "\t\uFEFF  在左侧打开  \uFEFF\n", "在左侧打开", false},
		{"nel-is-not-javascript-trim-space", "\u0085", "\u0085", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, card := creationHostTurn(t)
			acts := 0
			var gotPayload map[string]any
			a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
				if service != "actionCards" {
					t.Fatalf("unexpected Host service %q/%q", service, method)
				}
				switch method {
				case "view":
					done(actionCardHostResponse(t, a, nil), nil)
				case "act":
					acts++
					if len(args) != 4 || args[0] != a.sessionID || args[1] != card.ID || args[2] != "create" {
						t.Fatalf("create request = %#v", args)
					}
					var ok bool
					gotPayload, ok = args[3].(map[string]any)
					if !ok {
						t.Fatalf("create payload = %#v", args[3])
					}
					done(json.RawMessage(`{"status":"accepted"}`), nil)
				default:
					t.Fatalf("unexpected Host method %q", method)
				}
			}

			view := creationHostView(a)
			view.SetLocale("zh-CN")
			view.Frame()
			if err := view.Click("添加到: 右侧栏"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if err := view.ChooseMenuItem("自行撰写"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			field, ok := view.AccessByRole(ui.RoleTextField, "你希望放在哪里？")
			if !ok || field.Bounds.W <= 0 || field.Bounds.H <= 0 {
				t.Fatalf("custom location TextArea unavailable: %+v, found=%v", field, ok)
			}
			view.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
			view.Type(tc.input)
			view.Frame()
			creationCustomLocationEvidence58(t, view, tc.name+"-input")
			inputField, found := view.AccessByRole(ui.RoleTextField, "你希望放在哪里？")
			if !found || inputField.Value != tc.input {
				t.Fatalf("custom location TextArea value = %q, found=%v; want exact input %q", inputField.Value, found, tc.input)
			}

			button, ok := view.AccessByRole(ui.RoleButton, "创建")
			if !ok || button.Disabled != tc.disabled {
				t.Fatalf("create button = %+v, found=%v; want disabled=%v; texts=%v", button, ok, tc.disabled, view.Texts())
			}
			clickErr := view.Click("创建")
			view.Frame()
			creationCustomLocationEvidence58(t, view, tc.name+"-after-click")
			if !tc.disabled && clickErr != nil {
				t.Fatal(clickErr)
			}
			if tc.disabled {
				if acts != 0 {
					t.Fatalf("blank custom location dispatched %d Host actions", acts)
				}
				return
			}
			if acts != 1 {
				t.Fatalf("nonblank custom location dispatched %d Host actions", acts)
			}
			if len(gotPayload) != 2 || gotPayload["slot"] != "sidebar-right" || gotPayload["customLocation"] != tc.want {
				t.Fatalf("create payload = %#v; want sidebar-right / %q", gotPayload, tc.want)
			}
		})
	}
}
