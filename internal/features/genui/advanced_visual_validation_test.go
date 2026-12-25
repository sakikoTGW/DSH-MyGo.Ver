package genui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAdvancedVisualOfficialHTMLGuard(t *testing.T) {
	cases := []struct {
		name  string
		html  any
		valid bool
	}{
		{"missing", nil, false}, {"number", 123, false}, {"object", map[string]any{"html": "unsafe coercion"}, false},
		{"empty", "", false}, {"space", " \t\r\n\u00a0\u3000", false}, {"BOM", "\ufeff", false},
		{"NEXT LINE is not JS whitespace", "\u0085", true},
		{"HTML", "<button>authored</button>", true},
		{"Chinese boundary", strings.Repeat("中", 12000), true},
		{"Chinese oversized", strings.Repeat("中", 12001), false},
		{"astral boundary", strings.Repeat("👩", 6000), true},
		{"astral oversized", strings.Repeat("👩", 6000) + "a", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := Node{Type: "visual", Fields: map[string]any{"title": "Authored title", "html": tc.html, "marker": "preserve full node"}}
			calls := 0
			tt := advancedTestUI(t, &n, Options{HTML: func(c *ui.Context, received Node) ui.Element {
				calls++
				if received.Any("html") != tc.html || received.String("marker") != "preserve full node" {
					t.Fatal("valid visual was reconstructed or changed before the host")
				}
				return ui.Text(c, "Real host hook")
			}}, 500, 200)
			if (calls == 1) != tc.valid || tt.HasText("Real host hook") != tc.valid || !tt.HasText("Authored title") {
				t.Fatalf("guard called host %d times, valid=%v, texts=%v", calls, tc.valid, tt.Texts())
			}
			if !tc.valid && !tt.HasText("HTML 内容无效") {
				t.Fatal("invalid visual did not expose its validation error")
			}
		})
	}
}
