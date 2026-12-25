package nativeplugin

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"dsh-mygo/internal/plugins/shared/slots"
)

// slots_test.go covers the short registration label: the settings navigation
// used to show "<full package name>:<slot>", which wraps in its 164px rail. The
// rule is IR slots[].title first, then the package tail without the official
// dsh-client-ui- prefix, then a short stable hash.

func TestSlotTitlePrefersIRTitle(t *testing.T) {
	ir, source := loadCounter(t)
	runtime, err := New(ir, source, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = runtime.Close() }()
	contributions := runtime.Slots()
	if len(contributions) != 1 {
		t.Fatalf("counter fixture declares %d slots, want 1", len(contributions))
	}
	if got := contributions[0].Title(); got != "计数器" {
		t.Fatalf("Title() = %q, want the IR slots[].title", got)
	}
}

func TestSlotTitleDerivedFromPackageTail(t *testing.T) {
	cases := []struct {
		plugin string
		slot   string
		want   string
	}{
		{"@deepseek-ai/dsh-client-ui-settings-shell", "settings.general.item", "settings-shell"},
		{"@deepseek-ai/dsh-client-ui-plugin-manager", "plugins.item", "plugin-manager"},
		{"@mygo-fixture/native-plugin-ir-features", "settings.general.item", "native-plugin-ir-features"},
		{"unscoped-plugin", "root", "unscoped-plugin"},
	}
	for _, test := range cases {
		contribution := SlotContribution{Plugin: test.plugin, Name: test.slot}
		if got := contribution.Title(); got != test.want {
			t.Errorf("Title(%q) = %q, want %q", test.plugin, got, test.want)
		}
	}
}

func TestSlotTitleHashFallback(t *testing.T) {
	plugin := "@deepseek-ai/dsh-client-ui-"
	slot := "settings.general.item"
	got := SlotTitle(plugin, slot)
	if !regexp.MustCompile(`^[0-9a-f]{6}$`).MatchString(got) {
		t.Fatalf("hash fallback = %q, want six lowercase hex characters", got)
	}
	if again := SlotTitle(plugin, slot); again != got {
		t.Fatalf("hash fallback is not stable: %q then %q", got, again)
	}
	// The slot is part of the hash, so two fallback slots of one plugin stay
	// distinguishable in the navigation.
	if other := SlotTitle(plugin, "plugins.item"); other == got {
		t.Fatalf("two slots fell back to the same label %q", got)
	}
}

// TestSlotRegistrationUsesShortTitle is the integration-facing half: the kernel
// settings registry receives the short label, which is what the navigation row
// draws (official_settings.go falls back to row.Title for unknown IDs).
func TestSlotRegistrationUsesShortTitle(t *testing.T) {
	dir := filepath.Join(fixtureRoot, "ui-settings-session-log", "expected")
	if _, err := os.Stat(filepath.Join(dir, IRFileName)); err != nil {
		t.Skip("compiler fixture ui-settings-session-log is not present")
	}
	runtime, err := LoadDir(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = runtime.Close() }()
	unregister := runtime.RegisterSlots()
	defer unregister()
	id := runtime.PluginName() + ":settings.general.item"
	for _, section := range slots.SettingsSections() {
		if section.ID != id {
			continue
		}
		if section.Title != "settings-session-log" {
			t.Fatalf("settings section %q title = %q, want the short package tail", id, section.Title)
		}
		return
	}
	t.Fatalf("settings section %q was not registered", id)
}

// TestSlotRegistrationKeepsIRTitle checks the first rule end to end: a declared
// title reaches the kernel registry unchanged.
func TestSlotRegistrationKeepsIRTitle(t *testing.T) {
	ir, source := loadCounter(t)
	runtime, err := New(ir, source, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = runtime.Close() }()
	unregister := runtime.RegisterSlots()
	defer unregister()
	id := runtime.PluginName() + ":settings.general.section"
	for _, section := range slots.SettingsSections() {
		if section.ID != id {
			continue
		}
		if section.Title != "计数器" {
			t.Fatalf("settings section %q title = %q, want the IR title", id, section.Title)
		}
		return
	}
	t.Fatalf("settings section %q was not registered", id)
}
