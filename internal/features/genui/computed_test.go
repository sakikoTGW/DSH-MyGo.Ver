package genui

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func computedTestSpec(t *testing.T, raw string) Spec {
	t.Helper()
	var spec Spec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

func computedTestNoRuntimeError(t *testing.T, result ComputedEvaluation) {
	t.Helper()
	if err := result.Errors[computedRuntimeError]; err != "" {
		t.Fatal(err)
	}
}

func TestComputedDependencyGraphAndSecurity(t *testing.T) {
	spec := computedTestSpec(t, `{"computed":[{"id":"tax","expr":"annual*rate"},{"id":"annual","expr":"monthly*12"},{"id":"constant","expr":"sin(pi/2)+pow(2,3)+2^3^2-2^2"}],"items":[{"type":"input","id":"monthly","value":"10000"},{"type":"input","id":"rate","value":"0.1"}]}`)
	result := EvaluateComputed(spec, nil)
	computedTestNoRuntimeError(t, result)
	if !reflect.DeepEqual(result.Values, map[string]float64{"tax": 12000, "annual": 120000, "constant": 517}) || len(result.Errors) != 0 {
		t.Fatalf("dependency values: %+v", result)
	}
	result = EvaluateComputed(spec, map[string]string{"monthly": "20000", "rate": "0.2"})
	if result.Values["tax"] != 48000 {
		t.Fatalf("live values: %+v", result)
	}
	cases := []struct {
		name               string
		definitions        []ComputedDefinition
		inputs, duplicates []string
		errorID, message   string
	}{
		{"unknown", []ComputedDefinition{{ID: "v", Expr: "absent+1"}}, nil, nil, "v", "未声明字段"},
		{"invalid-id", []ComputedDefinition{{ID: "bad-id", Expr: "1"}}, nil, nil, "bad-id", "ID 格式无效"},
		{"duplicate-formula", []ComputedDefinition{{ID: "v", Expr: "1"}, {ID: "v", Expr: "2"}}, nil, nil, "v", "ID 重复"},
		{"duplicate-input", []ComputedDefinition{{ID: "v", Expr: "amount+1"}}, []string{"amount"}, []string{"amount"}, "v", "输入字段 amount ID 重复"},
		{"input-collision-dependent", []ComputedDefinition{{ID: "amount", Expr: "9"}, {ID: "v", Expr: "amount+1"}}, []string{"amount"}, nil, "v", "依赖字段 amount 无效"},
		{"cycle", []ComputedDefinition{{ID: "a", Expr: "b+1"}, {ID: "b", Expr: "a+1"}, {ID: "v", Expr: "a+1"}}, nil, nil, "v", "依赖字段 a 无效"},
		{"self-cycle", []ComputedDefinition{{ID: "v", Expr: "v+1"}}, nil, nil, "v", "循环依赖"},
		{"property-access", []ComputedDefinition{{ID: "v", Expr: "Math.sin(0)"}}, nil, nil, "v", "表达式无效"},
		{"unsafe-call", []ComputedDefinition{{ID: "v", Expr: "constructor(1)"}}, nil, nil, "v", "表达式无效"},
		{"implicit-var-disabled", []ComputedDefinition{{ID: "v", Expr: "x+1"}}, nil, nil, "v", "未声明字段"},
		{"depth", []ComputedDefinition{{ID: "v", Expr: strings.Repeat("(", 40) + "1" + strings.Repeat(")", 40)}}, nil, nil, "v", "表达式无效"},
		{"length", []ComputedDefinition{{ID: "v", Expr: strings.Repeat("1+", 256) + "1"}}, nil, nil, "v", "表达式无效"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			graph := BuildComputedGraph(tc.definitions, tc.inputs, tc.duplicates, false)
			if !strings.Contains(graph.Errors[tc.errorID], tc.message) {
				t.Fatalf("graph: %+v", graph)
			}
			for _, d := range graph.Order {
				if d.ID == tc.errorID {
					t.Fatal("invalid formula is executable")
				}
			}
		})
	}
	definitions := make([]ComputedDefinition, 51)
	for i := range definitions {
		definitions[i] = ComputedDefinition{ID: fmt.Sprintf("f%d", i), Expr: "1"}
	}
	if graph := BuildComputedGraph(definitions, nil, nil, false); !strings.Contains(graph.Errors["f50"], "超过 50") || len(graph.Order) != 50 {
		t.Fatalf("bounded graph: %+v", graph)
	}
	prototype := computedTestSpec(t, `{"computed":[{"id":"total","expr":"__proto__+constructor+toString+pi"}],"items":[{"type":"input","id":"__proto__","value":"2"},{"type":"input","id":"constructor","value":"3"},{"type":"textarea","id":"toString","value":"4"},{"type":"input","id":"pi","value":"5"}]}`)
	if got := EvaluateComputed(prototype, nil); got.Values["total"] != 14 {
		t.Fatalf("prototype-safe and constant shadowing: %+v", got)
	}
}

func TestComputedDefaultsInputsAndInvalidResults(t *testing.T) {
	spec := computedTestSpec(t, `{"computed":[{"id":"total","expr":"a+b+c+d+e+f"},{"id":"passwordRead","expr":"secret+1"},{"id":"editorRead","expr":"editor+1"},{"id":"invalidIDRead","expr":"missing+1"}],"items":[{"type":"row","items":[{"type":"input","id":"a","value":"2"},{"type":"textarea","id":"b","value":"3"}]},{"type":"tabs","tabs":[{"label":"T","items":[{"type":"slider","id":"c","min":4,"max":20}]}]},{"type":"accordion","items":[{"title":"A","items":[{"type":"select","id":"d","options":["5","6"],"selected":1}]}]},{"type":"list","items":[{"type":"input","id":"e","value":"7"}]},{"type":"table","columns":["Name"],"rows":[["r"]],"details":[[{"type":"input","id":"f","value":"8"}]]},{"type":"input","id":"secret","inputType":"password","value":"999"},{"type":"editor","id":"editor","value":"1"}]}`)
	got := EvaluateComputed(spec, map[string]string{"secret": "10", "editor": "2", "missing": "3"})
	computedTestNoRuntimeError(t, got)
	if got.Values["total"] != 30 || !strings.Contains(got.Errors["passwordRead"], "未声明字段") || !strings.Contains(got.Errors["editorRead"], "未声明字段") || !strings.Contains(got.Errors["invalidIDRead"], "未声明字段") {
		t.Fatalf("defaults and restricted fields: %+v", got)
	}
	numeric := computedTestSpec(t, `{"computed":[{"id":"double","expr":"amount*2"},{"id":"divide","expr":"amount/0"},{"id":"dependent","expr":"divide+1"},{"id":"nan","expr":"sqrt(-1)"}],"items":[{"type":"input","id":"amount","value":"2"}]}`)
	for _, value := range []string{"", " ", "-", "1x", "0x10", "0b10", "0o10", "NaN", "Infinity", "1e999"} {
		result := EvaluateComputed(numeric, map[string]string{"amount": value})
		if _, ok := result.Values["double"]; ok || !strings.Contains(result.Errors["double"], "需要有效数值") {
			t.Errorf("invalid input %q produced %+v", value, result)
		}
	}
	if result := EvaluateComputed(numeric, map[string]string{"amount": "1.25e2"}); result.Values["double"] != 250 || !strings.Contains(result.Errors["divide"], "超出有效数值范围") || !strings.Contains(result.Errors["dependent"], "需要有效数值") || !strings.Contains(result.Errors["nan"], "超出有效数值范围") {
		t.Fatalf("non-finite results: %+v", result)
	}
	duplicate := computedTestSpec(t, `{"computed":[{"id":"good","expr":"a*2"},{"id":"bad","expr":"b+1"},{"id":"child","expr":"bad+1"}],"items":[{"type":"input","id":"a","value":"5"},{"type":"input","id":"b","value":"1"},{"type":"textarea","id":"b","value":"2"}]}`)
	if result := EvaluateComputed(duplicate, nil); result.Values["good"] != 10 || !strings.Contains(result.Errors["bad"], "ID 重复") || !strings.Contains(result.Errors["child"], "依赖字段 bad 无效") {
		t.Fatalf("unrelated duplicate isolation: %+v", result)
	}
	group := computedTestSpec(t, `{"computed":[{"id":"read","expr":"hidden+1"}],"items":[{"type":"table","columns":["Name","Value"],"types":["group","num"],"rows":[["Group",""]],"details":[[{"type":"input","id":"hidden","value":"9"}]]}]}`)
	if result := EvaluateComputed(group, nil); !strings.Contains(result.Errors["read"], "未声明字段") {
		t.Fatalf("unreachable group detail leaked: %+v", result)
	}
}

func TestComputedIntlMatchesIndependentICU(t *testing.T) {
	raw, err := os.ReadFile("vendor/computed/intl-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Node, ICU string
		Cases     []struct {
			Value    float64
			Format   ComputedFormat
			Expected string
		}
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	t.Logf("independent Node %s ICU %s; %d locale/style cases", reference.Node, reference.ICU, len(reference.Cases))
	for i, tc := range reference.Cases {
		t.Run(fmt.Sprintf("%02d-%s-%s-%s", i, tc.Format.Locale, tc.Format.Style, tc.Format.Currency), func(t *testing.T) {
			spec := Spec{Computed: []ComputedDefinition{{ID: "value", Expr: strconv.FormatFloat(tc.Value, 'g', -1, 64), Format: &tc.Format}}}
			got := EvaluateComputed(spec, nil)
			computedTestNoRuntimeError(t, got)
			if got.Formatted["value"] != tc.Expected {
				t.Fatalf("format %g %+v = %q; ICU requires %q; errors %+v", tc.Value, tc.Format, got.Formatted["value"], tc.Expected, got.Errors)
			}
		})
	}
	// No format uses ECMAScript Number::toString, rather than default Intl rounding.
	spec := Spec{Computed: []ComputedDefinition{{ID: "tiny", Expr: "1e-7"}, {ID: "large", Expr: "1e21"}, {ID: "third", Expr: "1/3"}}}
	if got := EvaluateComputed(spec, nil); got.Formatted["tiny"] != "1e-7" || got.Formatted["large"] != "1e+21" || got.Formatted["third"] != "0.3333333333333333" {
		t.Fatalf("Number string conversion: %+v", got)
	}
}

func TestComputedStrictTemplateScopesAndRawData(t *testing.T) {
	spec := computedTestSpec(t, `{"title":"Sum {{n}}","computed":[{"id":"n","expr":"12"}],"items":[{"type":"button","id":"{{n}}","label":"Show {{n}}","action":"run {{n}}","when":{"field":"{{n}}"}},{"type":"link","label":"Go {{n}}","href":"https://example.com/{{n}}"},{"type":"image","src":"/images/{{n}}","alt":"Picture {{n}}","caption":"Caption {{n}}"},{"type":"input","id":"field","label":"Amount {{n}}","placeholder":"Type {{n}}","value":"{{n}}","options":["{{n}}"]},{"type":"select","label":"Choice {{n}}","options":["{{n}}"]},{"type":"copy","label":"Copy {{n}}","text":"raw {{n}}"},{"type":"code","code":"const s='{{n}}'"},{"type":"svg","title":"SVG {{n}}","code":"<svg>{{n}}</svg>"},{"type":"mermaid","code":"A[{{n}}] --> B"},{"type":"json","value":{"type":"text","content":"{{n}}","nested":{"$computed":"n"}}},{"type":"blocks","title":"B {{n}}","rows":[{"label":"{{n}}","color":"{{n}}","cells":["{{n}}",{"text":"{{n}}","sub":"{{n}}","color":"{{n}}"}]}]},{"type":"tabs","tabs":[{"label":"Tab {{n}}","action":"{{n}}","items":[{"type":"text","content":"Nested {{n}}"}]}]},{"type":"accordion","items":[{"title":"Section {{n}}","items":[{"type":"text","content":"Deep {{n}}"}]}]},{"type":"list","items":["Item {{n}}",{"type":"text","content":"Node {{n}}"},{"type":"json","value":{"type":"text","content":"raw {{n}}"}}]},{"type":"table","columns":["Col {{n}}"],"rows":[["Cell {{n}}"]],"details":[[{"type":"text","content":"Detail {{n}}"}]]},{"type":"echart","title":"Chart {{n}}","option":{"graphic":[{"type":"text","style":{"text":"raw {{n}}"}}],"metadata":{"type":"chart","data":[{"value":null},{"value":{"$computed":"n"}}]}}}]}`)
	original, _ := json.Marshal(spec)
	resolved := ResolveComputedSpec(spec, nil)
	if resolved.Title != "Sum 12" {
		t.Fatalf("root title %q", resolved.Title)
	}
	checks := []struct {
		i         int
		key, want string
	}{{0, "label", "Show 12"}, {0, "id", "{{n}}"}, {0, "action", "run {{n}}"}, {1, "label", "Go 12"}, {1, "href", "https://example.com/{{n}}"}, {2, "src", "/images/{{n}}"}, {2, "alt", "Picture 12"}, {3, "placeholder", "Type 12"}, {3, "value", "{{n}}"}, {5, "label", "Copy 12"}, {5, "text", "raw {{n}}"}, {6, "code", "const s='{{n}}'"}, {7, "title", "SVG 12"}, {7, "code", "<svg>{{n}}</svg>"}, {8, "code", "A[{{n}}] --> B"}}
	for _, check := range checks {
		if got := resolved.Items[check.i].String(check.key); got != check.want {
			t.Errorf("item%d.%s = %q, want %q", check.i, check.key, got, check.want)
		}
	}
	if got := resolved.Items[4].Strings("options"); !reflect.DeepEqual(got, []string{"{{n}}"}) {
		t.Fatalf("select identity changed: %#v", got)
	}
	if !reflect.DeepEqual(spec.Items[9].Any("value"), resolved.Items[9].Any("value")) {
		t.Fatal("component-shaped raw JSON was interpolated")
	}
	rows := resolved.Items[10].Any("rows").([]any)
	row := rows[0].(map[string]any)
	cell := row["cells"].([]any)[1].(map[string]any)
	if row["label"] != "12" || row["color"] != "{{n}}" || cell["text"] != "12" || cell["sub"] != "12" || cell["color"] != "{{n}}" {
		t.Fatalf("blocks text whitelist: %#v", row)
	}
	all, _ := json.Marshal(resolved)
	for _, expected := range []string{"Tab 12", "Nested 12", "Section 12", "Deep 12", "Item 12", "Node 12", "Col 12", "Cell 12", "Detail 12"} {
		if !strings.Contains(string(all), expected) {
			t.Errorf("missing nested interpolation %q: %s", expected, all)
		}
	}
	option := resolved.Items[15].Any("option").(map[string]any)
	graphic := option["graphic"].([]any)[0].(map[string]any)
	if graphic["style"].(map[string]any)["text"] != "raw {{n}}" {
		t.Fatal("ECharts raw type was treated as GenUI node")
	}
	if point := option["metadata"].(map[string]any)["data"].([]any)[1].(map[string]any); point["value"] != float64(12) {
		t.Fatalf("ECharts numeric reference not resolved: %+v", point)
	}
	after, _ := json.Marshal(spec)
	if string(original) != string(after) {
		t.Fatal("author spec was mutated")
	}
}

func TestComputedTableCellsAndChartGaps(t *testing.T) {
	spec := computedTestSpec(t, `{"computed":[{"id":"high","expr":"20","format":{"locale":"en-US","style":"currency","currency":"USD","maximumFractionDigits":0}},{"id":"low","expr":"3","format":{"locale":"de-DE","style":"currency","currency":"EUR","maximumFractionDigits":0}},{"id":"huge","expr":"1e13"},{"id":"edge","expr":"1e12"}],"items":[{"type":"table","columns":["Name","Amount"],"rows":[["High",{"$computed":"high"}],["Low",{"$computed":"low"}],["Invalid",{"$computed":"missing"}],["Literal",{"$computed":"low","extra":true}]]},{"type":"chart","data":[{"label":"Good","value":{"$computed":"low"}},{"label":"Missing","value":{"$computed":"missing"}},{"label":"Huge","value":{"$computed":"huge"}},{"label":"Edge","value":{"$computed":"edge"}}],"series":[{"label":"S","data":[{"label":"Good","value":{"$computed":"low"}},{"label":"Huge","value":{"$computed":"huge"}}]}]},{"type":"echart","option":{"series":[{"data":[1,{"$computed":"missing"},{"$computed":"high"},{"$computed":"huge"}]}]}}]}`)
	out := ResolveComputedSpec(spec, nil)
	rows := out.Items[0].Any("rows").([]any)
	high, ok := rows[0].([]any)[1].(DataComputedCell)
	if !ok || high.Value != 20 || high.Formatted != "$20" {
		t.Fatalf("typed cell = %#v", rows[0])
	}
	low, ok := rows[1].([]any)[1].(DataComputedCell)
	if !ok || low.Value != 3 || low.Formatted != "3\u00a0€" {
		t.Fatalf("locale/raw cell = %#v", rows[1])
	}
	if rows[2].([]any)[1] != "无效输入" {
		t.Fatalf("invalid table reference = %#v", rows[2])
	}
	if _, ok := rows[3].([]any)[1].(DataComputedCell); ok {
		t.Fatal("non-singleton $computed object was accepted")
	}
	// Independent formatted strings have the opposite lexical ordering.
	clean := out.Items[0]
	clean.Fields["rows"] = rows[:2]
	sorted := dataTableRows(clean, "", 1, 1, nil)
	if len(sorted) != 2 || sorted[0].index != 1 || dataTableText(sorted[0].cells[1]) != low.Formatted {
		t.Fatalf("sort used formatted text: %+v", sorted)
	}
	sum := 0.0
	for _, row := range sorted {
		value, ok := dataTableNumber(row.cells[1])
		if !ok {
			t.Fatal("cell lost numeric type")
		}
		sum += value
	}
	if sum != 23 || !strings.Contains(dataTableCSV(clean), low.Formatted) {
		t.Fatalf("raw sum/display export = %g/%q", sum, dataTableCSV(clean))
	}
	points := out.Items[1].Objects("data")
	if len(points) != 2 || points[0].Any("value") != float64(3) || points[1].Any("value") != float64(1e12) {
		t.Fatalf("invalid single-series filtering: %#v", points)
	}
	series := out.Items[1].Any("series").([]any)[0].(map[string]any)["data"].([]any)
	if len(series) != 2 || series[1].(map[string]any)["value"] != nil {
		t.Fatalf("series positional gap lost: %#v", series)
	}
	option := out.Items[2].Any("option").(map[string]any)["series"].([]any)[0].(map[string]any)["data"].([]any)
	if !reflect.DeepEqual(option, []any{float64(1), nil, float64(20), nil}) {
		t.Fatalf("ECharts null gaps = %#v", option)
	}
}

func TestComputedStaticValidationAndPanelExternalReferences(t *testing.T) {
	valid := computedTestSpec(t, `{"computed":[{"id":"result","expr":"amount*2"}],"items":[{"type":"input","id":"amount"},{"type":"text","content":"{{result}}"}]}`)
	if err := ValidateComputedSpec(valid, false); err != nil {
		t.Fatal(err)
	}
	// No current numeric amount is required to validate the specification.
	if got := EvaluateComputed(valid, nil); got.Errors["result"] == "" {
		t.Fatal("empty numeric field should fail only at evaluation time")
	}
	for _, raw := range []string{
		`{"computed":[{"id":"v","expr":"secret+1"}],"items":[{"type":"input","id":"secret","inputType":"password"}]}`,
		`{"computed":[{"id":"v","expr":"1","format":{"locale":"en-US-US"}}],"items":[]}`,
		`{"computed":[{"id":"v","expr":"1","format":{"style":"currency"}}],"items":[]}`,
		`{"computed":[{"id":"v","expr":"1","format":{"minimumFractionDigits":3,"maximumFractionDigits":2}}],"items":[]}`,
		`{"items":[{"type":"text","content":"{{missing}}"}]}`,
		`{"items":[{"type":"table","rows":[[{"$computed":"missing"}]],"columns":["A"]}]}`,
	} {
		if err := ValidateComputedSpec(computedTestSpec(t, raw), false); err == nil {
			t.Errorf("invalid spec accepted: %s", raw)
		}
	}
	delta := computedTestSpec(t, `{"computed":[{"id":"total","expr":"prior+field"}],"items":[{"type":"text","content":"{{total}} {{earlier}}"}]}`)
	if err := ValidateComputedSpec(delta, true); err != nil {
		t.Fatalf("panel external references rejected: %v", err)
	}
	if err := ValidateComputedSpec(delta, false); err == nil {
		t.Fatal("merged panel accepted unresolved references")
	}
	code := computedTestSpec(t, `{"items":[{"type":"code","code":"{{raw}}"},{"type":"select","options":["{{raw}}"]},{"type":"json","value":{"type":"text","content":"{{raw}}"}}]}`)
	if err := ValidateComputedSpec(code, false); err != nil {
		t.Fatalf("raw source should not be template validated: %v", err)
	}
}

func computedTestClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}
func computedTestScreenshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("GENUI_COMPUTED_PREVIEW")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(file, tt.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	t.Log("native screenshot:", path)
}

func TestComputedNativeLiveInputTableChartAndCheckboxIdentity(t *testing.T) {
	spec := computedTestSpec(t, `{"title":"Total {{total}}","computed":[{"id":"total","expr":"price*quantity","format":{"locale":"en-US","style":"currency","currency":"USD","maximumFractionDigits":0}},{"id":"high","expr":"20","format":{"locale":"en-US","style":"currency","currency":"USD","maximumFractionDigits":0}},{"id":"low","expr":"3","format":{"locale":"en-US","style":"currency","currency":"USD","maximumFractionDigits":0}}],"items":[{"type":"input","id":"price","label":"Price","inputType":"number","value":"12"},{"type":"input","id":"quantity","label":"Quantity","inputType":"number","value":"3"},{"type":"text","content":"Amount {{total}}"},{"type":"stat","label":"Live total","value":"{{total}}"},{"type":"chart","kind":"bars","data":[{"label":"Amount","value":{"$computed":"total"}}]},{"type":"table","columns":["Name","Amount"],"total":true,"rows":[["High",{"$computed":"high"}],["Low",{"$computed":"low"}],["Live",{"$computed":"total"}]]},{"type":"checkbox","label":"Accept {{total}}","group":"accepted","checked":true},{"type":"submit","label":"Send","action":"send"}]}`)
	state := NewState()
	var actions []Action
	tt := ui.NewTester(func(c *ui.Context) {
		Render(c, spec, Options{State: state, OnAction: func(a Action) { actions = append(actions, a) }})
	}, 760, 1100)
	if !tt.HasText("Total $36") || !tt.HasText("Amount $36") || !tt.HasText("Accept $36") || !tt.HasText("59") {
		t.Fatalf("initial native text: %q", tt.Texts())
	}
	if !reflect.DeepEqual(state.value("accepted", nil), []string{"Accept {{total}}"}) {
		t.Fatalf("default checkbox identity changed: %#v", state.value("accepted", nil))
	}
	computedTestScreenshot(t, tt, "computed-native-initial")
	computedTestClick(t, tt, "Price")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("20")
	if !tt.HasText("Total $60") || !tt.HasText("Amount $60") || !tt.HasText("Accept $60") || tt.HasText("Amount $36") || !tt.HasText("83") {
		t.Fatalf("native input failed to recompute text/stat/table/totals: %q", tt.Texts())
	}
	computedTestScreenshot(t, tt, "computed-native-updated")
	computedTestClick(t, tt, "排序 Amount")
	lowRect, lowFound := tt.Find("Low")
	highRect, highFound := tt.Find("High")
	if !lowFound || !highFound || lowRect.Y >= highRect.Y {
		t.Fatalf("native currency sorting is lexical: Low=%+v High=%+v", lowRect, highRect)
	}
	computedTestClick(t, tt, "Send")
	if len(actions) != 1 || !reflect.DeepEqual(actions[0].Form["accepted"], []string{"Accept {{total}}"}) || actions[0].Form["price"] != "20" {
		t.Fatalf("stable submit: %+v", actions)
	}
	computedTestClick(t, tt, "Accept $60")
	if values := controlsStrings(state.value("accepted", nil)); len(values) != 0 {
		t.Fatalf("updated label cannot toggle original selection: %#v", values)
	}
	computedTestClick(t, tt, "Accept $60")
	computedTestClick(t, tt, "Price")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("-")
	if state.value("price", nil) != "-" || !tt.HasText("Amount $60") {
		t.Fatalf("invalid intermediate draft lost last valid number: %q / %#v", tt.Texts(), state.value("price", nil))
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("1.")
	if !tt.HasText("Amount $3") {
		t.Fatalf("decimal draft did not update: %q", tt.Texts())
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	if !tt.HasText("Amount 无效输入") || tt.HasText("Amount $3") {
		t.Fatalf("clearing restored a default/previous number: %q", tt.Texts())
	}
	computedTestScreenshot(t, tt, "computed-native-cleared")
	if source := spec.Items[6].String("label"); source != "Accept {{total}}" {
		t.Fatalf("author label mutated: %q", source)
	}
}

func TestComputedNativeSelectSliderTextareaAndNestedDefaults(t *testing.T) {
	spec := computedTestSpec(t, `{"computed":[{"id":"total","expr":"choice+slide+notes"}],"items":[{"type":"select","id":"choice","label":"Choice","options":["2","7"],"selected":0},{"type":"slider","id":"slide","label":"Slide","min":3,"max":9,"value":3},{"type":"textarea","id":"notes","label":"Notes","value":"4"},{"type":"text","content":"Live sum {{total}}"}]}`)
	state := NewState()
	tt := ui.NewTester(func(c *ui.Context) { Render(c, spec, Options{State: state}) }, 700, 700)
	if !tt.HasText("Live sum 9") {
		t.Fatalf("initial total: %q", tt.Texts())
	}
	computedTestClick(t, tt, "Choice")
	tt.Key(0, ui.KeyDown)
	computedTestClick(t, tt, "7")
	if !tt.HasText("Live sum 14") {
		t.Fatalf("select update: %q", tt.Texts())
	}
	computedTestClick(t, tt, "Slide")
	tt.Key(0, ui.KeyEnd)
	if !tt.HasText("Live sum 20") {
		t.Fatalf("slider update: %q", tt.Texts())
	}
	computedTestClick(t, tt, "Notes")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("6")
	if !tt.HasText("Live sum 22") {
		t.Fatalf("textarea update: %q", tt.Texts())
	}
	computedTestScreenshot(t, tt, "computed-native-controls")
}

func TestComputedNativeNestedContainerCells(t *testing.T) {
	spec := computedTestSpec(t, `{"computed":[{"id":"high","expr":"amount","format":{"locale":"en-US","style":"currency","currency":"USD","maximumFractionDigits":0}},{"id":"low","expr":"3","format":{"locale":"de-DE","style":"currency","currency":"EUR","maximumFractionDigits":0}}],"items":[{"type":"input","id":"amount","label":"Nested amount","inputType":"number","value":"20"},{"type":"tabs","id":"nested-tabs","tabs":[{"label":"Overview","items":[{"type":"text","content":"Choose Ledger to inspect computed cells"}]},{"label":"Finance","items":[{"type":"accordion","id":"nested-accordion","items":[{"title":"Summary","items":[{"type":"text","content":"Summary panel"}]},{"title":"Ledger","items":[{"type":"table","title":"Parent records","columns":["Record"],"rows":[["Open nested detail"]],"details":[[{"type":"table","title":"Computed ledger","columns":["Item","Amount"],"total":true,"rows":[["High",{"$computed":"high"}],["Low",{"$computed":"low"}]]}]]}]}]}]}]}]}`)
	state := NewState()
	tt := ui.NewTester(func(c *ui.Context) { Render(c, spec, Options{State: state}) }, 840, 1000)
	if tt.HasText("High") {
		t.Fatal("inactive tab mounted its table")
	}
	computedTestClick(t, tt, "Finance")
	computedTestClick(t, tt, "Ledger")
	tt.Advance(300 * time.Millisecond)
	if tt.HasText("High") {
		t.Fatal("collapsed detail mounted its table")
	}
	computedTestClick(t, tt, "展开详情 1")
	for _, text := range []string{"Computed ledger", "$20", "3\u00a0€", "23"} {
		if !tt.HasText(text) {
			t.Fatalf("nested display/total lacks %q: %q", text, tt.Texts())
		}
	}
	// Exercise the same shared conversions used while mounting all three levels.
	resolved := ResolveComputedState(spec, state)
	tabs := resolved.Items[1].Objects("tabs")
	accordion := controlsChildren(tabs[1])[0]
	ledger := controlsChildren(controlsRecords(accordion)[1])[0]
	inner, ok := dataNode(dataArray(dataArray(ledger.Any("details"))[0])[0])
	if !ok {
		t.Fatal("nested detail table disappeared")
	}
	cell := dataArray(dataArray(inner.Any("rows"))[0])[1]
	if typed, ok := cell.(DataComputedCell); !ok || typed.Value != 20 || typed.Formatted != "$20" {
		t.Fatalf("nested typed cell lost raw/display identity: %#v", cell)
	}
	computedTestClick(t, tt, "排序 Amount")
	low, lowOK := tt.Find("Low")
	high, highOK := tt.Find("High")
	if !lowOK || !highOK || low.Y >= high.Y {
		t.Fatalf("nested ascending sort used currency text: Low=%+v High=%+v", low, high)
	}
	computedTestScreenshot(t, tt, "computed-native-nested-initial")
	computedTestClick(t, tt, "Nested amount")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("2")
	if !tt.HasText("$2") || !tt.HasText("5") || tt.HasText("$20") {
		t.Fatalf("nested table failed live value/display/total update: %q", tt.Texts())
	}
	low, lowOK = tt.Find("Low")
	high, highOK = tt.Find("High")
	if !lowOK || !highOK || high.Y >= low.Y {
		t.Fatalf("nested table did not retain numeric sort after update: High=%+v Low=%+v", high, low)
	}
	computedTestScreenshot(t, tt, "computed-native-nested-updated")
}

func TestComputedStateFiltersStaleSelectOptions(t *testing.T) {
	state := NewState()
	state.set("choice", "999")
	spec := computedTestSpec(t, `{"computed":[{"id":"total","expr":"choice*2"}],"items":[{"type":"select","id":"choice","options":["2","7"],"selected":0},{"type":"text","content":"Value {{total}}"}]}`)
	if got := ResolveComputedState(spec, state); got.Items[1].String("content") != "Value 无效输入" {
		t.Fatalf("stale select option entered computed: %q", got.Items[1].String("content"))
	}
	state.set("choice", "7")
	if got := ResolveComputedState(spec, state); got.Items[1].String("content") != "Value 14" {
		t.Fatalf("valid select option did not compute: %q", got.Items[1].String("content"))
	}
	spec.Items[0].Fields["options"] = []any{"2"}
	if got := ResolveComputedState(spec, state); got.Items[1].String("content") != "Value 无效输入" {
		t.Fatalf("removed select option survived spec replacement: %q", got.Items[1].String("content"))
	}
}

func TestComputedStateRejectsRemovedAndPasswordFields(t *testing.T) {
	state := NewState()
	state.set("amount", "8")
	state.set("secret", "999")
	state.set("removed", "77")
	spec := computedTestSpec(t, `{"computed":[{"id":"total","expr":"amount*2"},{"id":"leak","expr":"secret+removed"}],"items":[{"type":"input","id":"amount","inputType":"number"},{"type":"input","id":"secret","inputType":"password"},{"type":"text","content":"Total {{total}}; secret {{leak}}"}]}`)
	got := ResolveComputedState(spec, state)
	if got.Items[2].String("content") != "Total 16; secret 无效输入" {
		t.Fatalf("private or removed state entered computed: %q", got.Items[2].String("content"))
	}
	state.set("amount", "-")
	if got = ResolveComputedState(spec, state); got.Items[2].String("content") != "Total 16; secret 无效输入" {
		t.Fatal("last valid number lost")
	}
	state.set("amount", "")
	if got = ResolveComputedState(spec, state); got.Items[2].String("content") != "Total 无效输入; secret 无效输入" {
		t.Fatal("empty current draft did not invalidate")
	}
}
