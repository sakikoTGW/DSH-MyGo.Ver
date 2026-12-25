package genui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAdvancedCatalogNineOriginalExamplesHaveNoErrorDiagnostics(t *testing.T) {
	root, err := filepath.Abs("../../../.tmp/genui-catalog")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "assets/cover-a.png")); err != nil {
		t.Skip("generate the official/native catalog assets before this integration check")
	}
	wanted := map[string]bool{"svg": true, "visual": true, "mermaid": true, "diagram": true, "scene3d": true, "quiz": true, "entity-card": true, "x-post": true, "linkedin-post": true}
	checked := 0
	for _, entry := range Catalog() {
		if !wanted[entry.Type] {
			continue
		}
		t.Run(entry.Type, func(t *testing.T) {
			checked++
			if len(entry.Spec.Items) != 1 {
				t.Fatalf("expected one original catalog node, got %d", len(entry.Spec.Items))
			}
			n := entry.Spec.Items[0]
			htmlPassed := false
			o := Options{State: NewState(), MediaURL: func(source string) string {
				if strings.HasPrefix(source, "assets/") {
					return filepath.Join(root, filepath.FromSlash(source))
				}
				return source
			}, HTML: func(c *ui.Context, node Node) ui.Element {
				htmlPassed = strings.Contains(node.String("html"), "addEventListener")
				return ui.Text(c, "Host HTML adapter connected")
			}}
			if entry.Type == "mermaid" {
				result := advancedSystemMermaidResults(t)[n.String("code")]
				o.Mermaid = func(context.Context, MermaidRequest) (MermaidResult, error) { return result, nil }
			}
			tt := advancedTestUI(t, &n, o, 800, 700)
			if entry.Type == "mermaid" {
				advancedWaitMermaidView(t, tt)
			}
			if entry.Type == "visual" && !htmlPassed {
				t.Fatal("catalog visual was not forwarded as arbitrary HTML")
			}
			for _, text := range tt.Texts() {
				for _, bad := range []string{"未支持", "暂不支持", "无法", "失败", "未执行", "未解析到", "原型没有被执行", "没有合法", "没有有效"} {
					if strings.Contains(text, bad) {
						t.Fatalf("catalog %s has diagnostic %q", entry.Type, text)
					}
				}
			}
			if entry.Type == "quiz" {
				advancedClick(t, tt, "assets/cover-a.png")
				if !tt.HasText("得分 1/1") {
					t.Fatal("catalog quiz not answerable")
				}
			}
			advancedEvidence(t, tt, "catalog-"+entry.Type)
		})
	}
	if checked != 9 {
		t.Fatalf("checked %d catalog advanced kinds, want 9", checked)
	}
}
