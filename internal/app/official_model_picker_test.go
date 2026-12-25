package app

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestModelPickerUsesExactProviderForModelAndReasoning(t *testing.T) {
	a := settingsSelectsFixture(t)
	catalog := `{"groups":[{"id":"deepseek-account","name":"DeepSeek 账号","models":[{"id":"deepseek-flash","name":"DeepSeek-V4.1-Flash account","reasoning":{"defaultEffort":"high","efforts":[{"id":"high","name":"High"}]}}]},{"id":"deepseek-official","name":"DeepSeek API","models":[{"id":"deepseek-flash","name":"DeepSeek-V4.1-Flash API"}]}]}`
	if err := json.Unmarshal([]byte(catalog), &a.settings.models); err != nil {
		t.Fatal(err)
	}
	a.settings.modelsLoaded = true

	current := sessionSelectedModel{Provider: "deepseek-official", Model: "deepseek-flash"}
	if got := a.modelCatalogName(current); got != "DeepSeek-V4.1-Flash API" {
		t.Fatalf("model name = %q, want the exact provider's catalog name", got)
	}
	if a.modelHasReasoning(current) {
		t.Fatal("reasoning from deepseek-account leaked into the deepseek-official route")
	}
	if _, ok := a.selectedPickerModel(sessionSelectedModel{Model: "deepseek-flash"}); ok {
		t.Fatal("selection without a provider ambiguously borrowed catalog metadata")
	}

	current.Provider = "deepseek-account"
	if got := a.modelCatalogName(current); got != "DeepSeek-V4.1-Flash account" {
		t.Fatalf("model name = %q, want the selected provider's catalog name", got)
	}
	if !a.modelHasReasoning(current) {
		t.Fatal("reasoning levels missing for the exact provider/model route")
	}
}

func TestModelCatalogRepairsOnlyUnavailableAccountDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, catalog string
		want          bool
	}{
		{"missed login initialization", `{"default":{"provider":"deepseek-official","model":"deepseek-flash"},"groups":[{"id":"deepseek-account","models":[{"id":"deepseek-flash"}]}]}`, true},
		{"available account default", `{"default":{"provider":"deepseek-account","model":"deepseek-flash"},"groups":[{"id":"deepseek-account","models":[{"id":"deepseek-flash"}]}]}`, false},
		{"available API default", `{"default":{"provider":"api","model":"model-a"},"groups":[{"id":"api","models":[{"id":"model-a"}]},{"id":"deepseek-account","models":[{"id":"deepseek-flash"}]}]}`, false},
		{"signed out", `{"default":{"provider":"deepseek-official","model":"deepseek-flash"},"groups":[]}`, false},
		{"default provider temporarily failed", `{"default":{"provider":"api","model":"model-a"},"groups":[{"id":"deepseek-account","models":[{"id":"deepseek-flash"}]}],"failures":[{"id":"api","message":"temporary failure"}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var catalog modelCatalogView
			if err := json.Unmarshal([]byte(tc.catalog), &catalog); err != nil {
				t.Fatal(err)
			}
			if got := catalog.needsAccountDefaultInitialization(); got != tc.want {
				t.Fatalf("initialize unavailable default = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestModelPickerCatalogFailureCanRetry(t *testing.T) {
	a := settingsSelectsFixture(t)
	a.settings.modelsLoaded, a.settings.modelsError = true, "temporary connection failure"
	view := ui.NewTester(func(c *ui.Context) {
		a.modelPickerSummary(c, sessionSelectedModel{}, "")
	}, 500, 240)
	view.SetLocale("zh-CN")
	if err := view.Click("重试"); err != nil {
		t.Fatalf("catalog error has no retry action: %v; %q", err, view.Texts())
	}
	if a.settings.modelsLoaded || a.settings.modelsError != "" {
		t.Fatal("retry retained the failed catalog instead of allowing a fresh Host request")
	}
}

func TestModelPickerDisplaysResolvedAccountReasoningLevels(t *testing.T) {
	a := settingsSelectsFixture(t)
	// The installed account adapter's resolved catalog, including its default.
	if err := json.Unmarshal([]byte(`{"default":{"provider":"deepseek-account","model":"deepseek-flash","reasoningEffort":"high"},"groups":[{"id":"deepseek-account","name":"DeepSeek Account","models":[{"id":"deepseek-flash","name":"DeepSeek-V4.1-Flash","reasoning":{"defaultEffort":"high","efforts":[{"id":"off","name":"Off"},{"id":"low","name":"Low"},{"id":"high","name":"High"},{"id":"max","name":"Max"}]}}]}]}`), &a.settings.models); err != nil {
		t.Fatal(err)
	}
	a.settings.modelsLoaded = true
	view := ui.NewTester(func(c *ui.Context) { a.modelMenu(c) }, 800, 500)
	view.SetLocale("zh-CN")
	if err := view.Click("选择模型，当前 DeepSeek-V4.1-Flash，推理等级 High"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("推理等级"); err != nil {
		t.Fatalf("resolved model has no reasoning menu: %v; %q", err, view.Texts())
	}
	for _, label := range []string{"Off", "Low", "High", "Max"} {
		row, ok := view.AccessByRole(ui.RoleMenuItemRadio, label)
		if !ok || row.Checked != (label == "High") {
			t.Fatalf("reasoning level %s is missing or has the wrong selection: %+v; %q", label, row, view.Texts())
		}
	}
}
