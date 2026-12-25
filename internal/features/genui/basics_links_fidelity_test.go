package genui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBasicsFileLinkSafeIntegerAndUTF16Limits(t *testing.T) {
	for _, line := range []int64{2147483648, 9007199254740991} {
		var action Action
		href := "source.go#L2147483648"
		if line > 2147483648 {
			href = "source.go#L9007199254740991"
		}
		target, ok := basicsParseFileLink(href)
		if !ok || target.line != line {
			t.Fatalf("safe line truncated: %+v/%v expected %d", target, ok, line)
		}
		tt := ui.NewTester(func(c *ui.Context) {
			basicsInline(c, "[source]("+href+")", 16, c.Theme().Text, Options{OnAction: func(a Action) { action = a }})
		}, 300, 80)
		tt.ClickAt(12, 8)
		if got, ok := action.Form["line"].(int64); !ok || got != line {
			t.Fatalf("safe integer click=%v (%T), expected int64(%d)", action.Form["line"], action.Form["line"], line)
		}
	}
	// Each emoji occupies two UTF-16 units, while an ASCII letter occupies one.
	valid, invalid := strings.Repeat("😀", 1024), strings.Repeat("😀", 1024)+"a"
	if _, ok := basicsParseFileLink(valid); !ok {
		t.Fatal("exact 2048 UTF16 code units rejected")
	}
	if _, ok := basicsParseFileLink(invalid); ok {
		t.Fatal("2049 UTF16 code units accepted")
	}
	prefix := "https://example.com/"
	validURL := prefix + strings.Repeat("😀", (2048-len(prefix))/2)
	if !basicsInlineExternal(validURL) || basicsInlineExternal(validURL+"ab") {
		t.Fatal("external link policy does not use UTF16 length")
	}
}
