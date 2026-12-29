package app

import (
	"math"
	"testing"
	"time"
)

func TestPocketPlaybackSyncBoundaries(t *testing.T) {
	s := &shelfController{app: &desktop{}}
	p := &s.pocket
	at := time.Unix(100, 0)
	for i, step := range []struct {
		playing bool
		ms      int
	}{
		{true, 10000}, {true, 5000}, {false, 5000}, {true, 5000}, {false, 60000},
	} {
		stamp := at.Add(time.Duration(i) * time.Second)
		p.lyricDrawnMS = 1234
		s.syncPocketPlayback(step.playing, step.ms, 60000, stamp)
		if p.playbackEpoch != uint64(i+1) || p.playing != step.playing || p.position != step.ms ||
			p.duration != 60000 || p.sampledAt != stamp || p.lyricDrawnMS != 0 || p.end != nil {
			t.Fatalf("step %d: epoch=%d playing=%t position=%d/%d sampled=%v", i, p.playbackEpoch, p.playing, p.position, p.duration, p.sampledAt)
		}
	}
}

func TestPocketPlaybackSyncPauseNearEnd(t *testing.T) {
	for _, mode := range []pocketOrder{pocketSequence, pocketRepeatOne} {
		for _, position := range []int{59969, 59970, 59980, 59999, 60000} {
			s := &shelfController{app: &desktop{}}
			p := &s.pocket
			p.current.ID, p.mode = "current", mode
			if mode == pocketSequence {
				p.nextID = "next"
			}
			next := p.nextID
			// Feed the successful command's observed position directly. No
			// audio device exists for a spurious repeat to restart.
			s.syncPocketPlayback(true, 59000, 60000, time.Unix(100, 0))
			s.syncPocketToggle(false, position, 60000)
			if p.playing || p.end != nil || p.position != position || p.duration != 60000 ||
				p.playbackEpoch != 2 || p.current.ID != "current" || p.nextID != next || p.loading {
				t.Fatalf("pause advanced playback in mode %d at %d ms", mode, position)
			}
			if position < 60000 {
				s.syncPocketToggle(true, position, 60000)
				if !p.playing || p.position != position || p.playbackEpoch != 3 {
					t.Fatalf("resume lost the paused position in mode %d at %d ms", mode, position)
				}
			}
		}
	}
}

func TestPocketPlaybackSyncScrubCancelAndFailedSeek(t *testing.T) {
	s := &shelfController{app: &desktop{}}
	p := &s.pocket
	// An unopened player rejects commands without initializing an audio device.
	p.audio, p.path = &pocketPlayback{}, "unopened"
	at := time.Unix(100, 0)
	s.syncPocketPlayback(true, 1000, 60000, at)
	for i := 0; i < 3; i++ {
		for _, angle := range []float64{0, math.Pi / 4, math.Pi / 2} {
			p.scrub.turn(angle, p.position, p.duration)
		}
		if !p.scrub.active || p.displayPosition() != 8500 || p.position != 1000 || p.playbackEpoch != 1 {
			t.Fatal("scrub preview must not seek or replace the playback clock")
		}
		switch i {
		case 0:
			s.finishPocketScrub(false)
		case 1:
			s.selectPocketPage("home")
		case 2:
			s.finishPocketScrub(true)
			if p.playing || p.scrub.active || p.duration != 0 || p.playbackEpoch != 2 || p.notice == "" {
				t.Fatal("failed seek left a stale playback clock or no feedback")
			}
			return
		}
		if p.scrub.active || !p.playing || p.displayPosition() != 1000 || p.sampledAt != at || p.playbackEpoch != 1 {
			t.Fatal("cancellation must discard only the preview")
		}
	}
}

func TestPocketPlaybackSyncHiddenStreamFailure(t *testing.T) {
	s := &shelfController{app: &desktop{}}
	p := &s.pocket
	device := &pocketPlayback{}
	p.audio, p.current.ID, p.nextID = device, "current", "next"
	p.scrub.active = true
	s.syncPocketPlayback(true, 1000, 60000, time.Unix(100, 0))
	var posted func()
	device.onStreamError = func() { posted = func() { s.handlePocketStreamError(device) } }
	device.signalStreamError()
	if posted == nil || !p.playing || p.playbackEpoch != 1 {
		t.Fatal("the audio worker must post the failure without changing UI state")
	}
	device.streamFailed.Store(false) // The same player has opened a new stream.
	posted()
	device.signalStreamError()
	p.audio = &pocketPlayback{} // Or the old player has been replaced.
	posted()
	if !p.playing || p.playbackEpoch != 1 || p.notice != "" {
		t.Fatal("stale stream error stopped the replacement")
	}
	p.audio = device
	posted()
	posted()
	if p.playing || p.scrub.active || p.duration != 0 || p.playbackEpoch != 2 || p.notice == "" ||
		p.nextID != "next" || p.current.ID != "current" || p.loading {
		t.Fatal("hidden playback must stop once without advancing the queue")
	}
}
