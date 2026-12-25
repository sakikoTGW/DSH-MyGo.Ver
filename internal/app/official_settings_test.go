package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNativeThemeBootstrapPreservesLocalSystemPreference(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "client-preferences.json"), []byte(`{"theme":"system"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &desktop{stateDir: dir}
	service := a.nativeThemeFace()
	if got := service.snapshot()["preference"]; got != "system" {
		t.Fatalf("native theme bootstrap preference = %v, want system", got)
	}
	if got := a.settings.theme; got != "system" {
		t.Fatalf("loaded local preference = %q, want system", got)
	}
}

func TestSettingsSchemaResolvesUIDReferences(t *testing.T) {
	var schema map[string]any
	data := `{"uid":3784,"refs":{"3783":{"type":"boolean","meta":{"default":true}},"3784":{"type":"object","dict":{"enabled":3783,"mode":3786,"items":3787}},"3785":{"type":"const","value":"dark"},"3786":{"type":"union","list":[3785,3788]},"3787":{"type":"array","inner":3783},"3788":{"type":"const","value":"light"}}}`
	if err := json.Unmarshal([]byte(data), &schema); err != nil {
		t.Fatal(err)
	}
	root := settingsSchemaRoot(schema)
	if root == nil || root["type"] != "object" {
		t.Fatalf("root uid did not resolve: %#v", root)
	}
	refs := settingsSchemaRefs(schema)
	fields := settingsMap(root["dict"])
	for field, want := range map[string]string{"enabled": "boolean", "mode": "union", "items": "array"} {
		node := settingsSchemaNode(refs, fields[field])
		if got := node["type"]; got != want {
			t.Errorf("%s node type = %v, want %s", field, got, want)
		}
	}
	if got, want := settingsUnionOptions(refs, settingsSchemaNode(refs, fields["mode"])), []string{"dark", "light"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("union options = %#v, want %#v", got, want)
	}
}

func TestSettingsDraftReadsEffectiveDescribeValue(t *testing.T) {
	var describe settingsDescribeView
	data := `{"writable":true,"hasDocument":true,"namespaces":[{"ns":"permission","value":{"defaultPreset":"safe"},"base":{},"user":{},"revision":2,"schema":{"uid":10,"refs":{"10":{"type":"object","dict":{"defaultPreset":11}},"11":{"type":"string"}}}}]}`
	if err := json.Unmarshal([]byte(data), &describe); err != nil {
		t.Fatal(err)
	}
	if len(describe.Namespaces) != 1 {
		t.Fatalf("namespace count = %d", len(describe.Namespaces))
	}
	var effective map[string]any
	if err := json.Unmarshal(describe.Namespaces[0].Value, &effective); err != nil {
		t.Fatal(err)
	}
	if got := effective["defaultPreset"]; got != "safe" {
		t.Fatalf("effective value = %#v; an empty user patch must not erase the configured value", got)
	}
}

func TestSettingsNestedValueUpdatePreservesSiblings(t *testing.T) {
	root := map[string]any{"web": map[string]any{"count": float64(4), "sendOriginalQuestion": true}}
	if got := settingsValueAt(root, []string{"web", "count"}); got != float64(4) {
		t.Fatalf("nested value = %#v", got)
	}
	settingsSetValueAt(root, []string{"web", "count"}, float64(9))
	web := settingsMap(root["web"])
	if web["count"] != float64(9) || web["sendOriginalQuestion"] != true {
		t.Fatalf("nested update lost value or sibling: %#v", web)
	}
}

func TestSettingsSecretPathsAreExactAndRedacted(t *testing.T) {
	secrets := []settingsSecretView{{Path: []string{"web", "apiKey"}, Set: true}}
	if !settingsSecretPath(secrets, []string{"web", "apiKey"}) || !settingsSecretSet(secrets, []string{"web", "apiKey"}) {
		t.Fatal("configured secret path was not recognized")
	}
	if settingsSecretPath(secrets, []string{"apiKey"}) || settingsSecretSet(secrets, []string{"web", "apiKeyEnv"}) {
		t.Fatal("secret metadata matched a different path")
	}
}

func TestClientPreferencesPersistThemeAndLocale(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "client-preferences.json")
	if err := os.WriteFile(path, []byte(`{"theme":"light","locale":"en"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &desktop{stateDir: dir}
	a.loadClientPreferences()
	if got := a.clientTheme(); got != "light" {
		t.Fatalf("loaded theme = %q", got)
	}
	if got := a.settings.locale; got != "en" {
		t.Fatalf("loaded locale = %q", got)
	}
	a.settings.theme = "dark"
	a.settings.locale = "zh-CN"
	a.saveClientPreferences()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved["theme"] != "dark" || saved["locale"] != "zh-CN" {
		t.Fatalf("persisted preferences = %#v", saved)
	}
}
