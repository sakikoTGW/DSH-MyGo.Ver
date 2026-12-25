package app

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestPocketShuffleBack(t *testing.T) {
	a := pocketProviderTrack(pocketNetease, "111", "A", "")
	b := pocketProviderTrack(pocketNetease, "222", "B", "")
	c := pocketProviderTrack(pocketNetease, "333", "C", "")
	d := pocketProviderTrack(pocketNetease, "444", "D", "")
	q := pocketQueue{mode: pocketShuffle, tracks: []pocketTrack{a, b, c, d}}
	for _, song := range []pocketTrack{a, d, b} {
		q.started(song, false)
	}
	for _, want := range []pocketTrack{d, a} {
		prev, ok := q.nextSong(-1, false)
		if !ok || prev != want {
			t.Fatal(prev, want)
		}
		q.started(prev, true)
	}
	if _, ok := q.nextSong(-1, false); ok {
		t.Fatal("Back wrapped into a song that was never heard")
	}
	q.started(c, false)
	q.started(b, false)
	back := pocketAdvance{step: -1, back: true}
	if prev, ok := back.skip(&q, c.ID, errPocketUnavailable); !ok || prev != a {
		t.Fatal("unavailable history", prev)
	}
	if prev, _ := q.nextSong(-1, false); prev != c {
		t.Fatal("failed attempt consumed history")
	}
	q.setQueue([]pocketTrack{b, d, a}, true)
	if prev, _ := q.nextSong(-1, false); prev != a {
		t.Fatal("removed song survived", prev)
	}
	q.playNext(d)
	if next, _ := q.nextSong(1, false); next != d {
		t.Fatal("manual play next", next)
	}
}

func TestPocketAdvanceOnce(t *testing.T) {
	a := pocketProviderTrack(pocketNetease, "111", "A", "")
	b := pocketProviderTrack(pocketNetease, "222", "B", "")
	c := pocketProviderTrack(pocketNetease, "333", "C", "")
	for _, mode := range []pocketOrder{pocketSequence, pocketLoop, pocketShuffle, pocketRepeatOne} {
		order := []pocketTrack{a, b, {ID: "metadata:x"}, c, b}
		q := pocketQueue{mode: mode, tracks: slices.Clone(order), current: a}
		run := pocketAdvance{step: 1, automatic: true}
		next, ok := run.skip(&q, b.ID, errPocketUnavailable)
		if !ok || next != c {
			t.Fatal(mode, next)
		}
		if _, ok := run.skip(&q, c.ID, errPocketPath); ok {
			t.Fatal("repeated an unavailable track", mode)
		}
		if q.current != a || !slices.Equal(q.tracks, order) {
			t.Fatal("queue changed", mode)
		}
		if _, ok := run.skip(&q, b.ID, errPocketNetwork); ok {
			t.Fatal("network outage retried for every track")
		}
	}
}

func TestPocketBufferOwnership(t *testing.T) {
	next := pocketProviderTrack(pocketNetease, "222", "B", "")
	for _, accept := range []bool{false, true} {
		removed := make(chan struct{})
		q := pocketQueue{mode: pocketShuffle, tracks: []pocketTrack{next}}
		q.warm = bufferPocketTrack(t.Context(), next, q.mode, func(context.Context, pocketTrack, string) pocketBufferedFile {
			return pocketBufferedFile{recording: next, path: "prepared.mp3", cleanup: func() { close(removed) }}
		})
		if accept {
			if got, ok := q.nextSong(1, false); !ok || got != next {
				t.Fatal("reshuffled a buffered song")
			}
			file := q.takeBuffer(next.ID).resolve(t.Context(), next)
			if file.err != nil || file.recording != next || file.path != "prepared.mp3" || q.warm != nil {
				t.Fatal(file.err, file.path)
			}
			select {
			case <-removed:
				t.Fatal("premature cleanup")
			default:
			}
			file.cleanup()
		} else {
			q.setQueue(nil, false)
		}
		select {
		case <-removed:
		case <-time.After(time.Second):
			t.Fatal("leaked temporary file")
		}
	}
}
