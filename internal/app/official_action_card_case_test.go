package app

import "testing"

// TestActionCardFenceCaseInsensitive proves an upper-case fence language still
// parses: the official reader lowercases the info string, and the early-out must
// match it (fence.ts:18-19).
func TestActionCardFenceCaseInsensitive(t *testing.T) {
	text := "```ACTION-CARD\n{\"action\":\"pick\",\"title\":\"Choose\",\"brief\":\"One\",\"details\":{}}\n```"
	fields, ok := actionCardParse(text)
	if !ok {
		t.Fatal("upper-case fence did not parse")
	}
	if fields.Action != "pick" || fields.Title != "Choose" {
		t.Fatalf("fields = %+v", fields)
	}
}
