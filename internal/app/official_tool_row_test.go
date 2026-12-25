package app

import "testing"

// TestToolExitCode reads the recorded shell exit code, and refuses one that was
// never recorded or belongs to a non-terminal call.
func TestToolExitCode(t *testing.T) {
	cases := []struct {
		tool *toolRecord
		code int
		ok   bool
	}{
		{&toolRecord{Name: "pwsh", Detail: "out\nexit code: 3"}, 3, true},
		{&toolRecord{Name: "bash", Detail: "exit code: 0\nmore"}, 0, true},
		{&toolRecord{Name: "pwsh", Detail: "no code here"}, 0, false},
		{&toolRecord{Name: "read", Detail: "exit code: 2"}, 0, false},
		{&toolRecord{Name: "pwsh", Detail: "exit code: notanumber"}, 0, false},
	}
	for _, tc := range cases {
		code, ok := toolExitCode(tc.tool)
		if code != tc.code || ok != tc.ok {
			t.Errorf("toolExitCode(%+v) = %d, %v; want %d, %v", tc.tool, code, ok, tc.code, tc.ok)
		}
	}
}
func TestToolErrorSummary(t *testing.T) {
	cases := []struct {
		detail string
		want   string
	}{
		{"\n\npermission denied\nsecond", "permission denied"},
		{"  exit status 1  ", "exit status 1"},
		{"", ""},
		{"\n \r\n", ""},
	}
	for _, tc := range cases {
		if got := toolErrorSummary(&toolRecord{Detail: tc.detail}); got != tc.want {
			t.Errorf("toolErrorSummary(%q) = %q, want %q", tc.detail, got, tc.want)
		}
	}
}
