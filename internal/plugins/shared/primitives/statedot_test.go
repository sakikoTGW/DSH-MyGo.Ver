package primitives

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestStateDotRepaintsWithoutLayout(t *testing.T) {
	builds := 0
	v := ui.NewTester(func(c *ui.Context) {
		builds++
		StateDot(c, DarkPalette(), StateDotProps{State: StateDotOngoing})
	}, 32, 32)
	v.SetScale(2)
	v.Frame()
	check := func(movement bool) {
		t.Helper()
		n := builds
		before := bytes.Clone(v.Image().Pix)
		v.Advance(350 * time.Millisecond)
		if changed := !bytes.Equal(before, v.Image().Pix); changed != movement || n != builds {
			t.Fatalf("moving=%t, pixels changed=%t, extra layouts=%d", movement, changed, builds-n)
		}
	}
	check(true)
	v.SetPreferences(ui.Preferences{ReduceMotion: true})
	v.Frame()
	check(false)
	v.SetPreferences(ui.Preferences{})
	v.SetWindowActive(false)
	v.Frame()
	check(false)
	v.SetWindowActive(true)
	v.Frame()
	check(true)
}
