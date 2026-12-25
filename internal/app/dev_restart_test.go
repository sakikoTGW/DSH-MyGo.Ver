package app

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestDevRestartRequestOnlyAddressesItsOwnDevProcess(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	request := filepath.Join(a.stateDir, "dev-restart.request")
	for _, test := range []struct {
		name, mode, body string
		want             bool
	}{
		{"ordinary close", "1", "", false},
		{"release ignores request", "", strconv.Itoa(os.Getpid()), false},
		{"other instance ignores request", "1", "-1", false},
		{"malformed request", "1", "not a pid", false},
		{"own dev restart", "1", strconv.Itoa(os.Getpid()) + "\n", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("DSH_MYGO_DEV", test.mode)
			if err := os.WriteFile(request, []byte(test.body), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := a.devRestartRequested(); got != test.want {
				t.Fatalf("restart requested = %v, want %v", got, test.want)
			}
		})
	}
}
