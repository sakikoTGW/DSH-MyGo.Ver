package app

import "testing"

// TestDocumentFileURL builds the file URL the PDF viewer loads, escaping spaces
// and keeping the drive letter.
func TestDocumentFileURL(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{`C:\docs\a.pdf`, "file:///C:/docs/a.pdf"},
		{`C:\my docs\a b.pdf`, "file:///C:/my%20docs/a%20b.pdf"},
		{`/home/me/a.pdf`, "file:///home/me/a.pdf"},
	}
	for _, tc := range cases {
		if got := documentFileURL(tc.path); got != tc.want {
			t.Errorf("documentFileURL(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}
