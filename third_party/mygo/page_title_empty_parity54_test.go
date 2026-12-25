//go:build !js

package mygo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestPageTitleEmptyEventParity54 enters the same WindowHandler used by the
// platform backends. The optional trace contains only events the real Page
// observer received; the native browser regression replays that boundary.
func TestPageTitleEmptyEventParity54(t *testing.T) {
	t.Run("default_window_title", func(t *testing.T) {
		w, fw := testWindow(t, WindowOptions{Title: "Host window"})
		var observed []string
		off := w.Page().OnPageTitleUpdated(func(event *TitleEvent) {
			observed = append(observed, event.Title)
		})
		t.Cleanup(off)
		onMain(func() {
			fw.H.TitleChanged("Document A")
			fw.H.TitleChanged("")
		})
		if want := []string{"Document A", ""}; !reflect.DeepEqual(observed, want) {
			t.Errorf("Page title events = %#v, want %#v", observed, want)
		}
		if w.Title() != "Document A" || fw.Title() != "Document A" {
			t.Errorf("an empty page title changed the host title: Window=%q backend=%q", w.Title(), fw.Title())
		}
	})

	t.Run("browser_observer_trace", func(t *testing.T) {
		w, fw := testWindow(t, WindowOptions{Title: "Browser host"})
		type step struct {
			Input       string   `json:"input"`
			Events      []string `json:"events"`
			NativeTitle string   `json:"nativeTitle"`
		}
		trace := struct {
			Version   int    `json:"version"`
			URL       string `json:"url"`
			HostTitle string `json:"hostTitle"`
			Steps     []step `json:"steps"`
		}{Version: 1, URL: "https://title.example/document", HostTitle: "Browser host"}
		off := w.Page().OnPageTitleUpdated(func(event *TitleEvent) {
			current := &trace.Steps[len(trace.Steps)-1]
			current.Events = append(current.Events, event.Title)
			event.PreventDefault()
		})
		t.Cleanup(off)
		onMain(func() {
			fw.H.NavigationCommitted(trace.URL)
			for _, input := range []string{"Document A", ""} {
				trace.Steps = append(trace.Steps, step{Input: input, Events: []string{}})
				fw.H.TitleChanged(input)
				trace.Steps[len(trace.Steps)-1].NativeTitle = fw.Title()
			}
		})
		// Write before assertions so a failing run preserves the missing event.
		if path := os.Getenv("DSH_BROWSER_TITLE_PARITY54_TRACE_OUT"); path != "" {
			data, err := json.MarshalIndent(trace, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Logf("real Page observer trace: %s", path)
		}
		for _, current := range trace.Steps {
			if want := []string{current.Input}; !reflect.DeepEqual(current.Events, want) {
				t.Errorf("TitleChanged(%q) produced Page events %#v, want %#v", current.Input, current.Events, want)
			}
			if current.NativeTitle != trace.HostTitle {
				t.Errorf("prevented title %q changed the native host title to %q", current.Input, current.NativeTitle)
			}
		}
		if w.Title() != trace.HostTitle {
			t.Errorf("prevented Page events changed Window.Title to %q", w.Title())
		}
		off()
		before := len(trace.Steps[len(trace.Steps)-1].Events)
		onMain(func() { fw.H.TitleChanged("After unsubscribe") })
		if len(trace.Steps[len(trace.Steps)-1].Events) != before {
			t.Error("unsubscribed Page observer received a later title")
		}
		if w.Title() != "After unsubscribe" || fw.Title() != "After unsubscribe" {
			t.Errorf("nonempty title default changed: Window=%q backend=%q", w.Title(), fw.Title())
		}
	})
}
