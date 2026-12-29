package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPocketBarReorderStableSlotsOnReversal(t *testing.T) {
	s := &shelfController{app: &desktop{}}
	s.app.settings.locale = "zh-CN"
	s.pocket.page, s.pocket.layout = "home", defaultPocketLayout()
	v := ui.NewTester(s.drawPocket, pocketBarWidth, shelfBarHeight)
	keys := s.pocket.layout.Apps
	var centers []float32
	for _, key := range keys {
		x, _ := shelfTestCenter(t, v, s.pocketName(key))
		centers = append(centers, x)
	}
	const y = shelfBarHeight / 2
	v.Press(centers[0], y)
	v.Move(centers[0]+7, y)
	v.Advance(16 * time.Millisecond)
	for _, i := range []int{1, 2, 3, 2, 1} {
		v.Move(centers[i], y)
		v.Advance(220 * time.Millisecond)
		if s.pocket.motion.target != keys[i] {
			t.Fatalf("displaced icon changed slot %d from %q to %q", i, keys[i], s.pocket.motion.target)
		}
	}
	v.Release(centers[1], y)
	v.Frame()
	if !slices.Equal(s.pocket.layout.Apps, []string{"favorites", "shelf", "prompts", "music"}) {
		t.Fatalf("drop did not match the preview: %v", s.pocket.layout.Apps)
	}
}
