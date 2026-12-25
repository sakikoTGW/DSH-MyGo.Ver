package primitives

import "testing"

func TestDesignTokenTableIsComplete(t *testing.T) {
	const want = 450
	if len(DesignTokenNames) != want {
		t.Fatalf("design tokens = %d, want %d", len(DesignTokenNames), want)
	}
	if len(LightDesignTokens) != want || len(DarkDesignTokens) != want {
		t.Fatalf("light=%d dark=%d maps, want %d", len(LightDesignTokens), len(DarkDesignTokens), want)
	}
	for _, name := range DesignTokenNames {
		if _, ok := LightDesignTokens[name]; !ok {
			t.Errorf("missing light value for %s", name)
		}
		if _, ok := DarkDesignTokens[name]; !ok {
			t.Errorf("missing dark value for %s", name)
		}
	}
	if got := LightDesignTokens["--dsw-alias-bg-base"]; got != "rgb(255, 255, 255)" {
		t.Errorf("light bg-base = %q", got)
	}
	if got := DarkDesignTokens["--dsw-alias-bg-base"]; got != "rgb(21, 21, 23)" {
		t.Errorf("dark bg-base = %q", got)
	}
	if got, ok := DesignTokenValue("--dsw-alias-bg-base", true); !ok || got != "rgb(21, 21, 23)" {
		t.Fatalf("DesignTokenValue = %q, %v", got, ok)
	}
	if _, ok := DesignTokenValue("--not-a-token", false); ok {
		t.Fatal("unknown token resolved")
	}
}
