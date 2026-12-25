//go:build windows

package app

import (
	"bufio"
	"os"
	"testing"
)

// Place a field at a known MSB-first bit offset in synthetic side info.
func pocketSetMP3Field(side []byte, bit, width, value int) {
	for i := range width {
		at := bit + i
		side[at/8] |= byte((value>>(width-1-i))&1) << (7 - at%8)
	}
}

func TestPocketAudioMP3SideInfo(t *testing.T) {
	// Offsets measured from the first byte after the header and any CRC.
	for _, tc := range []struct {
		name         string
		header, mode byte
		bytes        int
		offsets      []int
	}{
		{"MPEG1-mono", 0xfb, 0xc0, 17, []int{18, 77}},
		{"MPEG1-stereo", 0xfb, 0, 32, []int{20, 79, 138, 197}},
		{"MPEG2-mono", 0xf3, 0xc0, 9, []int{9}},
		{"MPEG2-joint", 0xf3, 0x40, 17, []int{10, 73}},
		{"MPEG2.5-mono", 0xe3, 0xc0, 9, []int{9}},
		{"MPEG2.5-dual", 0xe3, 0x80, 17, []int{10, 73}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, crc := range []bool{false, true} {
				for _, bit := range tc.offsets {
					frame := []byte{0xff, tc.header, 0x90, tc.mode}
					if crc {
						frame[1] &^= 1
						frame = append(frame, 0xff, 0xff)
					}
					start := len(frame)
					frame = append(frame, make([]byte, tc.bytes)...)
					side := frame[start:]
					_, _, _, channels, samples := pocketMP3Frame(frame)
					pocketSetMP3Field(side, bit+21, 8, 173)
					if got := pocketMP3Level(frame, channels, samples); got != 0 {
						t.Fatalf("crc=%t bit=%d: gain from empty granule: %f", crc, bit, got)
					}
					pocketSetMP3Field(side, bit, 12, 301)
					pocketSetMP3Field(side, bit+12, 9, 3)
					if got := pocketMP3Level(frame, channels, samples); got != float32(173)/255 {
						t.Fatalf("crc=%t bit=%d: wrong gain: %f", crc, bit, got)
					}
					for n := 0; n < len(frame); n++ {
						if got := pocketMP3Level(frame[:n], channels, samples); got != 0 {
							t.Fatalf("accepted truncated side information at %d", n)
						}
					}
				}
			}
		})
	}
}

func TestPocketAudioMP3ConstantBitrateWaveform(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "constant-*.mp3")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	out := bufio.NewWriter(file)
	// Same 128 kbps header throughout. Every non-silent segment has the
	// same highest gain but a different sustained level underneath it.
	for i := range 48 {
		for j := range 4 {
			var frame [417]byte
			copy(frame[:], []byte{0xff, 0xfb, 0x90, 0x64})
			if i > 0 {
				gain := 120 + i
				if j == 0 {
					gain = 200
				}
				pocketSetMP3Field(frame[4:], 20, 12, 64)
				pocketSetMP3Field(frame[4:], 41, 8, gain)
			}
			out.Write(frame[:])
		}
	}
	if err := out.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var tr pocketAudioTrack
	if err := tr.load(file, bufio.NewReader(file)); err != nil {
		t.Fatal(err)
	}
	if tr.peaks[0] != 0 || tr.peaks[47]-tr.peaks[1] < .5 {
		t.Fatal("silent intro or sustained dynamics lost", tr.peaks)
	}
	for i := 1; i < len(tr.peaks); i++ {
		if !(tr.peaks[i] > tr.peaks[i-1] && tr.peaks[i] <= 1) {
			t.Fatalf("unexpected level at %d: %v", i, tr.peaks)
		}
	}
	if tr.frames != 192 || tr.duration != 192*1152*1000/44100 {
		t.Fatal("changed timing")
	}
	if off, err := tr.offset(2500); err != nil || off != 2500*44100/1000/1152*417 {
		t.Fatalf("changed seek offset: %d (%v)", off, err)
	}
}
