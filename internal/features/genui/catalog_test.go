package genui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestCatalogEntriesParseWithSpec(t *testing.T) {
	entries := Catalog()
	if len(entries) != 65 {
		t.Fatalf("catalog has %d entries, want all 65 official types", len(entries))
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		t.Run(entry.Type, func(t *testing.T) {
			if entry.Group == "" || entry.Type == "" || entry.Label == "" {
				t.Fatal("catalog metadata must name a group, type and label")
			}
			if seen[entry.Type] {
				t.Fatalf("duplicate component example %q", entry.Type)
			}
			seen[entry.Type] = true
			if entry.Height < 96 || entry.Height > 420 {
				t.Fatalf("height %d is outside the catalog's 96..420 pixel range", entry.Height)
			}
			encoded, err := json.Marshal(entry.Spec)
			if err != nil {
				t.Fatal(err)
			}
			parsed := Specs("```dsh-ui\n" + string(encoded) + "\n```")
			if len(parsed) != 1 {
				t.Fatalf("catalog example is not accepted by the real fence parser: %s", encoded)
			}
			var raw map[string]any
			if err := json.Unmarshal(encoded, &raw); err != nil {
				t.Fatal(err)
			}
			count := 0
			walkCatalogNodes(raw["items"], func(node map[string]any) {
				if node["type"] == entry.Type {
					count++
				}
			})
			if count != 1 {
				t.Fatalf("example must demonstrate exactly one %s node, found %d", entry.Type, count)
			}
		})
	}
}

// Read the actual upstream union, then resolve its interface names to their
// discriminants. This deliberately does not compare against another local list
// that could drift in exactly the same way as the catalog.
func TestCatalogExactlyMatchesOfficialUnion(t *testing.T) {
	sourceRoot := catalogOfficialSource(t)
	data, err := os.ReadFile(filepath.Join(sourceRoot, "spec.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	start := strings.Index(source, "export type GenuiNode =")
	if start < 0 {
		t.Fatal("official spec.ts no longer declares the GenuiNode union")
	}
	nextExport := strings.Index(source[start+len("export type GenuiNode ="):], "export ")
	if nextExport < 0 {
		t.Fatal("cannot locate end of the official GenuiNode union")
	}
	union := source[start : start+len("export type GenuiNode =")+nextExport]
	interfaceNames := regexp.MustCompile(`\bGenui[A-Z][A-Za-z0-9]*\b`).FindAllString(union, -1)
	official := map[string]bool{}
	for _, name := range interfaceNames {
		if name == "GenuiNode" || name == "GenuiLayoutHints" {
			continue
		}
		pattern := `(?s)export interface ` + regexp.QuoteMeta(name) + `\s*\{.*?\btype:\s*'([^']+)'`
		match := regexp.MustCompile(pattern).FindStringSubmatch(source)
		if len(match) != 2 {
			t.Fatalf("cannot resolve official interface %s to its type discriminator", name)
		}
		official[match[1]] = true
	}
	if len(official) != 65 {
		t.Fatalf("official union now has %d types; update the 65-type catalog requirement explicitly", len(official))
	}
	actual := map[string]bool{}
	for _, entry := range Catalog() {
		if actual[entry.Type] {
			t.Fatalf("catalog repeats %s", entry.Type)
		}
		actual[entry.Type] = true
	}
	var missing, extra []string
	for component := range official {
		if !actual[component] {
			missing = append(missing, component)
		}
	}
	for component := range actual {
		if !official[component] {
			extra = append(extra, component)
		}
	}
	slices.Sort(missing)
	slices.Sort(extra)
	if len(missing) != 0 || len(extra) != 0 {
		t.Fatalf("catalog differs from official GenuiNode union: missing=%v extra=%v", missing, extra)
	}
}

func TestCatalogReturnsDeepCopies(t *testing.T) {
	baseline := Catalog()
	mutated := Catalog()
	for i := range mutated {
		mutated[i].Group = "mutated"
		mutated[i].Type = "mutated"
		mutated[i].Label = "mutated"
		mutated[i].Height = -1
		mutated[i].Spec.Title = "mutated"
		mutateCatalogNodes(mutated[i].Spec.Items)
	}
	if !reflect.DeepEqual(Catalog(), baseline) {
		t.Fatal("mutating a returned catalog polluted a later call, including nested fields or raw buffers")
	}
}

func TestCatalogChoicesCanSubmitSelection(t *testing.T) {
	for _, entry := range Catalog() {
		if entry.Type != "choices" {
			continue
		}
		encoded, err := json.Marshal(entry.Spec)
		if err != nil {
			t.Fatal(err)
		}
		var actions []Action
		tt, _ := controlsTestMount(t, string(encoded), NewState(), &actions)
		controlsTestClick(t, tt, "开始阅读")
		if len(actions) != 0 {
			t.Fatalf("unselected choices submitted: %+v", actions)
		}
		controlsTestClick(t, tt, "沿途浏览")
		controlsTestClick(t, tt, "开始阅读")
		if len(actions) != 1 || actions[0].ID != "catalog_verification_choose" || actions[0].Form["catalog_verification"] != "沿途浏览" {
			t.Fatalf("catalog selection did not reach its action: %+v", actions)
		}
		return
	}
	t.Fatal("choices catalog entry missing")
}

func TestCatalogMediaAreLocalAndSubmitHasRealFields(t *testing.T) {
	allowedMedia := map[string]bool{
		"assets/cover-a.png": true,
		"assets/cover-b.png": true,
		"assets/sample.wav":  true,
		"assets/sample.mp4":  true,
	}
	for _, entry := range Catalog() {
		t.Run(entry.Type, func(t *testing.T) {
			encoded, err := json.Marshal(entry.Spec)
			if err != nil {
				t.Fatal(err)
			}
			var raw map[string]any
			if err := json.Unmarshal(encoded, &raw); err != nil {
				t.Fatal(err)
			}
			fields := map[string]bool{}
			var submits []map[string]any
			walkCatalogNodes(raw["items"], func(node map[string]any) {
				kind, _ := node["type"].(string)
				for _, key := range []string{"src", "poster", "image", "avatar"} {
					if value, exists := node[key]; exists && !allowedMedia[fmt.Sprint(value)] {
						t.Errorf("%s.%s must use a generated local asset, got %v", kind, key, value)
					}
				}
				if href, ok := node["href"].(string); ok && href != "https://example.com" {
					t.Errorf("external link must be the explicitly allowed click target: %q", href)
				}
				switch kind {
				case "input", "select", "textarea", "slider", "date-picker", "segmented-control", "editor", "map", "diagram":
					id, _ := node["id"].(string)
					if id == "" {
						t.Errorf("interactive %s must have a stable field id", kind)
					}
					fields[id] = true
				case "button", "switch", "quiz", "radio", "checkbox":
					if node["action"] == nil && node["group"] == nil {
						t.Errorf("interactive %s needs an action or submission group", kind)
					}
				case "choices":
					if node["group"] == nil || node["action"] == nil || node["submit"] == nil {
						t.Error("choices must show a functioning grouped selection and action")
					}
					if group, ok := node["group"].(string); ok && group != "" {
						fields[group] = true
					}
				case "submit":
					submits = append(submits, node)
				}
			})
			walkCatalogValues(raw, func(key string, value any) {
				if key == "src" || key == "poster" || key == "image" || key == "avatar" {
					if !allowedMedia[fmt.Sprint(value)] {
						t.Errorf("nested media must be local: %s=%v", key, value)
					}
				}
				if key == "images" {
					for _, image := range value.([]any) {
						if !allowedMedia[fmt.Sprint(image)] {
							t.Errorf("social media image must be local: %v", image)
						}
					}
				}
			})
			for _, submit := range submits {
				groups, _ := submit["groups"].([]any)
				if len(groups) == 0 || submit["action"] == nil {
					t.Error("submit example needs required member keys and an action")
				}
				for _, key := range groups {
					if !fields[fmt.Sprint(key)] {
						t.Errorf("submit refers to nonexistent field %v", key)
					}
				}
			}
		})
	}
}

// When the official source checkout and a capable Node.js are available, use
// the actual schema/guard, including its nested-record and submission checks.
// A distributed Go plugin intentionally does not require the TS checkout.
func TestCatalogOfficialRuntimeValidation(t *testing.T) {
	sourceRoot := catalogOfficialSource(t)
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is unavailable; Go parser and source union tests remain active")
	}
	scriptPath, err := filepath.Abs("catalog_validate.mjs")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--experimental-transform-types", scriptPath, sourceRoot)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if bytes.Contains(output, []byte("bad option: --experimental-transform-types")) {
			t.Skipf("Node.js cannot execute the official TS guard: %s", output)
		}
		t.Fatalf("official runtime rejected catalog or failed its negative controls: %v\n%s", err, output)
	}
	t.Log(strings.TrimSpace(string(output)))
}

func catalogOfficialSource(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".tmp", "dsh-genui", "src", "client"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "spec.ts")); os.IsNotExist(err) {
		t.Skip("official TS source is not shipped with the Go plugin; checked workspace source is unavailable")
	} else if err != nil {
		t.Fatal(err)
	}
	return root
}

// Visit actual component positions only, so data records with their own type
// fields (file-tree entries and diagram nodes) cannot masquerade as components.
func walkCatalogNodes(value any, visit func(map[string]any)) {
	list, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range list {
		node, ok := item.(map[string]any)
		if !ok {
			continue
		}
		kind, _ := node["type"].(string)
		if kind == "" {
			continue
		}
		visit(node)
		switch kind {
		case "row", "col", "grid", "card", "carousel", "list":
			walkCatalogNodes(node["items"], visit)
		case "tabs":
			if tabs, ok := node["tabs"].([]any); ok {
				for _, tab := range tabs {
					if holder, ok := tab.(map[string]any); ok {
						walkCatalogNodes(holder["items"], visit)
					}
				}
			}
		case "accordion":
			if holders, ok := node["items"].([]any); ok {
				for _, item := range holders {
					if holder, ok := item.(map[string]any); ok {
						walkCatalogNodes(holder["items"], visit)
					}
				}
			}
		case "table":
			if details, ok := node["details"].([]any); ok {
				for _, detail := range details {
					walkCatalogNodes(detail, visit)
				}
			}
		}
	}
}

func walkCatalogValues(value any, visit func(string, any)) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			visit(key, child)
			walkCatalogValues(child, visit)
		}
	case []any:
		for _, child := range typed {
			walkCatalogValues(child, visit)
		}
	}
}

func mutateCatalogNodes(nodes []Node) {
	for i := range nodes {
		nodes[i].Type = "mutated"
		for key, value := range nodes[i].Fields {
			nodes[i].Fields[key] = mutateCatalogValue(value)
		}
		if len(nodes[i].Raw) != 0 {
			nodes[i].Raw[0] = '!'
		}
		mutateCatalogNodes(nodes[i].Items)
	}
}

func mutateCatalogValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			typed[key] = mutateCatalogValue(child)
		}
		typed["mutation"] = true
		return typed
	case []any:
		for i, child := range typed {
			typed[i] = mutateCatalogValue(child)
		}
		return typed
	case string:
		return typed + " mutated"
	case float64:
		return typed + 1000
	case bool:
		return !typed
	default:
		return "mutated"
	}
}
