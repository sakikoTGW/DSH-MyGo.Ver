package app

import "testing"

// TestCodeFilePath reads file names from code spans without mistaking ordinary
// code for one.
func TestCodeFilePath(t *testing.T) {
	cases := []struct {
		code string
		path string
		line int
		ok   bool
	}{
		{"src/app.go:12", "src/app.go", 12, true},
		{"internal/app/x.go", "internal/app/x.go", 0, true},
		{"a.go:7", "a.go", 7, true},
		{"a.go", "", 0, false}, // a bare name is ordinary code
		{"go build", "", 0, false},
		{"fmt.Println", "", 0, false},
		{"注意", "", 0, false},
	}
	for _, tc := range cases {
		path, line, ok := codeFilePath(tc.code)
		if path != tc.path || line != tc.line || ok != tc.ok {
			t.Errorf("codeFilePath(%q) = %q, %d, %v; want %q, %d, %v", tc.code, path, line, ok, tc.path, tc.line, tc.ok)
		}
	}
}

// TestCodeFileLinkRoundTrip keeps a path with spaces intact through the link.
func TestCodeFileLinkRoundTrip(t *testing.T) {
	dest := codeFileLink(`internal/app/a b.go`, 12)
	path, line, ok := parseCodeFileLink(dest)
	if !ok || path != `internal/app/a b.go` || line != 12 {
		t.Fatalf("parse(%q) = %q, %d, %v", dest, path, line, ok)
	}
	if _, _, ok := parseCodeFileLink("https://example.com"); ok {
		t.Fatalf("an http destination parsed as a code link")
	}
}
