package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Exercise a settled player frame independently of the decoder and GPU.
func BenchmarkPocketPlayerFrame(b *testing.B) {
	a := &desktop{stateDir: b.TempDir()}
	a.settings.theme, a.settings.locale = "dark", "zh-CN"
	s := a.localShelf()
	defer s.dispose()
	s.initPocket()
	s.openPocket("music")
	s.pocket.path, s.pocket.duration, s.pocket.position = "sample.mp3", 180000, 30000
	v := ui.NewTester(s.view, shelfMinWidth, pocketMusicHeight)
	v.Frame()
	b.ReportAllocs()
	for b.Loop() {
		v.Frame()
	}
}
