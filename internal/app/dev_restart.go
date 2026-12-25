package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Only the local dev launcher sets this environment variable. A PID-addressed
// request turns its next window close into the ordinary, draft-saving quit;
// closing the window by hand still hides to the tray.
func (a *desktop) devRestartRequested() bool {
	if os.Getenv("DSH_MYGO_DEV") != "1" {
		return false
	}
	request, err := os.ReadFile(filepath.Join(a.stateDir, "dev-restart.request"))
	return err == nil && strings.TrimSpace(string(request)) == strconv.Itoa(os.Getpid())
}
