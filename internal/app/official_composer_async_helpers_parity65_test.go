package app

import (
	"testing"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

// composerAsync65 routes production UI callbacks onto the test goroutine, as the
// real window does. Without it a VM settlement goroutine edits the draft while
// the test pumps frames, and the race shows up only under full-suite timing.
func composerAsync65(t *testing.T, a *desktop) chan func() {
	t.Helper()
	updates := make(chan func(), 64)
	a.runtimeUI = func(fn func()) { updates <- fn }
	return updates
}

// pumpComposerAsync65 drains queued UI callbacks, pumps the VM, and frames.
func pumpComposerAsync65(runtime *nativeplugin.Runtime, view *ui.Tester, updates chan func()) {
	for {
		select {
		case fn := <-updates:
			fn()
		default:
			runtime.PumpHostCalls()
			view.Frame()
			select {
			case fn := <-updates:
				fn()
			default:
				return
			}
		}
	}
}
