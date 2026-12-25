package genui

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/dop251/goja"
)

func TestAdvancedXRegexUTF16AndLegacyStatics(t *testing.T) {
	vm := goja.New()
	if err := advancedInstallTwitterRegex(vm); err != nil {
		t.Fatal(err)
	}
	checks := []string{
		`JSON.stringify([/(https?):\/\/(example)\.com/.exec("https://example.com"), RegExp.$1, RegExp.$2]) === '[["https://example.com","https","example"],"https","example"]'`,
		`(function(){const r=/(?:\ud83d[\udc68\udc69])(?:\ud83c[\udffb-\udfff])?\u200d(?:\u2695\ufe0f|\ud83d[\udcbb\udcbc\udd27\udd2c\ude80\ude92])/g;const m=r.exec("a👩‍💻b");return m[0]==="👩‍💻"&&m.index===1&&r.lastIndex===6;})()`,
		`(function(){const m=/[\u0000-\uffff]/g.exec("👩");return m[0].length===1&&m[0].charCodeAt(0)===0xd83d;})()`,
		`/[^\u0000-\uffff]/.exec("👩")==null`,
		`/[\ud800-\udfff]+/.exec("👩")[0]==="👩"`,
		`/\ud83d\udc69/.exec("󰀽󰑩")==null`,
		`/󰀽󰑩/.exec("󰀽󰑩")[0]==="󰀽󰑩"`,
		`/[\ue000-\uf8ff]+/.exec("\ue000\uf8ff")[0]==="\ue000\uf8ff"`,
		`/[^\ud800-\udfff]+/.exec("a👩b")[0]==="a"`,
		`/[\s\u0000-\uffff]/.exec("👩")[0].charCodeAt(0)===0xd83d`,
	}
	for i, check := range checks {
		value, err := vm.RunString(check)
		if err != nil || !value.ToBoolean() {
			t.Fatalf("UTF-16 regexp check %d failed: %v (%v)", i, value, err)
		}
	}
	start := strings.Index(advancedTwitterJS, "exports.default = /(?:\\ud83d")
	if start < 0 {
		t.Fatal("official emoji expression not found")
	}
	expression := advancedTwitterJS[start+len("exports.default = "):]
	expression = expression[:strings.Index(expression, ";\n")]
	for _, withCoreJS := range []bool{false, true} {
		if withCoreJS {
			if _, err := vm.RunString(advancedTwitterJS); err != nil {
				t.Fatal(err)
			}
		}
		value, err := vm.RunString(`JSON.stringify((` + expression + `).exec("👩‍💻"))`)
		if err != nil || value.String() != `["👩‍💻",null]` {
			t.Fatalf("original complete emoji expression, core-js=%v: %v (%v)", withCoreJS, value, err)
		}
	}
}

// This fixture is the exact vendored twitter-text 3.1.0 bundle executed by Node,
// not expectations reconstructed from the Go implementation.
func TestAdvancedXOfficialNodeConformanceCorpus(t *testing.T) {
	data, err := os.ReadFile("testdata/advanced_twitter_official_v3.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Text           string         `json:"text"`
		Limit          int            `json:"limit"`
		WeightedLength int            `json:"weightedLength"`
		Valid          bool           `json:"valid"`
		Permillage     int            `json:"permillage"`
		URLs           []advancedXURL `json:"urls"`
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 160 {
		t.Fatalf("official corpus truncated: %d", len(cases))
	}
	for i, tc := range cases {
		got := advancedXMeasure(tc.Text, tc.Limit)
		if got.Error != "" || got.WeightedLength != tc.WeightedLength || got.Valid != tc.Valid || got.Permillage != tc.Permillage || !reflect.DeepEqual(got.URLs, tc.URLs) {
			t.Errorf("official Node case %d (%q, limit %d): got %+v; want %+v", i, tc.Text, tc.Limit, got, tc)
		}
	}
}

func TestAdvancedXOfficialTwitterTextRules(t *testing.T) {
	cases := []struct {
		Text  string
		Count int
		Valid bool
		URLs  int
	}{
		{"hello", 5, true, 0}, {"你好", 4, true, 0}, {"e\u0301", 1, true, 0},
		{"👩‍💻", 2, true, 0}, {"🇨🇳", 2, true, 0}, {"👨‍👩‍👧‍👦", 2, true, 0}, {"1️⃣", 2, true, 0},
		{"https://example.com/a-very-long-link", 23, true, 1},
		{"example.com", 23, true, 1}, {"https://en.wikipedia.org/wiki/Foo_(bar).", 24, true, 1},
		{"foo@example.com", 15, true, 0}, {"\ufeff", 2, false, 0}, {"", 0, false, 0},
		{"\U000f003d\U000f0469", 4, true, 0}, {"\ue000\uf8ff\ufffd", 6, true, 0},
		{"👩🏽‍💻", 2, true, 0}, {"🏳️‍🌈", 2, true, 0}, {"👩‍❤️‍💋‍👩", 2, true, 0},
		{"https://例子.中国/👩‍💻", 25, true, 1},
	}
	for _, tc := range cases {
		t.Run(tc.Text, func(t *testing.T) {
			got := advancedXMeasure(tc.Text, 280)
			if got.Error != "" || got.WeightedLength != tc.Count || got.Valid != tc.Valid || len(got.URLs) != tc.URLs {
				t.Fatalf("official twitter-text(%q)=%+v, want count=%d valid=%v urls=%d", tc.Text, got, tc.Count, tc.Valid, tc.URLs)
			}
		})
	}
	if got := advancedXMeasure(strings.Repeat("a", 281), 280); got.Valid || got.WeightedLength != 281 {
		t.Fatalf("overflow was not rejected: %+v", got)
	}
	if got := advancedXMeasure(strings.Repeat("a", 281), 300); !got.Valid || got.WeightedLength != 281 {
		t.Fatalf("custom limit changed X weights: %+v", got)
	}
}
