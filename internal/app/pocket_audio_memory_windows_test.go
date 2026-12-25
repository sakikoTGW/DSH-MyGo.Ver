//go:build windows

package app

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// PROCESS_MEMORY_COUNTERS_EX2 records both committed private bytes and
// resident pages. WorkingSetSize also counts shared system DLL pages.
type pocketMemoryCounters struct {
	size, pageFaults                                                 uint32
	peakResident, resident, peakPaged, paged, peakNonPaged, nonPaged uintptr
	pagefile, peakPagefile, private, privateResident                 uintptr
	shared                                                           uint64
}

var pocketMemoryInfo = pocketKernel.NewProc("K32GetProcessMemoryInfo")

func pocketMemorySample() pocketMemoryCounters {
	var m pocketMemoryCounters
	m.size = uint32(unsafe.Sizeof(m))
	proc, _ := syscall.GetCurrentProcess()
	ok, _, err := pocketMemoryInfo.Call(uintptr(proc), uintptr(unsafe.Pointer(&m)), uintptr(m.size))
	if ok == 0 {
		panic(err)
	}
	return m
}

func pocketLongSilence(t *testing.T, ext string) string {
	t.Helper()
	path := pocketSilentTrack(t, ext)
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if ext == ".wav" {
		const n = 180 * 44100 * 4
		var header [44]byte
		if _, err := f.ReadAt(header[:], 0); err != nil {
			t.Fatal(err)
		}
		for index, value := range map[int]uint32{4: n + 36, 24: 44100, 28: 44100 * 4, 40: n} {
			binary.LittleEndian.PutUint32(header[index:], value)
		}
		header[22], header[32] = 2, 4
		if _, err := f.WriteAt(header[:], 0); err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(44 + n); err != nil {
			t.Fatal(err)
		}
	} else {
		var buf [417 * 160]byte
		if _, err := f.ReadAt(buf[:], 0); err != nil {
			t.Fatal(err)
		}
		for i := 1; i < 44; i++ {
			if _, err := f.WriteAt(buf[:], int64(i*len(buf))); err != nil {
				t.Fatal(err)
			}
		}
	}
	return path
}

// Run separately with -run ^TestPocketAudioMemory$ -count=1 in a fresh
// process for each first-playback format. Includes system audio allocations
// in this process. The existing desktop and the UI renderer are measured
// separately, never approximated here from Go heap statistics.
func TestPocketAudioMemory(t *testing.T) {
	first := os.Getenv("MYGO_POCKET_AUDIO_PROBE")
	if first != "wav" && first != "mp3" {
		t.Skip("Set MYGO_POCKET_AUDIO_PROBE=wav or mp3 to measure process memory")
	}
	wav, mp3 := pocketLongSilence(t, ".wav"), pocketLongSilence(t, ".mp3")
	paths := []string{wav, mp3, wav}
	if first == "mp3" {
		paths = []string{mp3, wav, mp3}
	}
	var p pocketAudio
	defer p.Close()
	base := pocketMemorySample()
	t.Logf("baseline B: private=%d private-resident=%d resident=%d peak-commit=%d", base.private, base.privateResident, base.resident, base.peakPagefile)
	log := func(stage string, m pocketMemoryCounters) {
		t.Logf("%s B: private=%+d private-resident=%+d resident=%+d process-peak-commit-vs-base=%+d", stage, int64(m.private)-int64(base.private), int64(m.privateResident)-int64(base.privateResident), int64(m.resident)-int64(base.resident), int64(m.peakPagefile)-int64(base.pagefile))
		const limit = 5_000_000
		if m.private > base.private+limit || m.peakPagefile > max(base.peakPagefile, base.pagefile+limit) {
			t.Errorf("audio private commit exceeded %d added bytes during %s", limit, stage)
		}
	}
	for _, path := range paths {
		if err := p.Open(path); err != nil {
			t.Fatal(err)
		}
		log("open "+filepath.Ext(path), pocketMemorySample())
		time.Sleep(650 * time.Millisecond)
		playing, pos, ms := p.Status()
		if !playing || ms < 175000 || pos < 500 {
			t.Fatalf("unexpected playing=%t position=%d duration=%d", playing, pos, ms)
		}
		if err := p.Seek(90000); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		log("playing "+filepath.Ext(path), pocketMemorySample())
		if err := p.Toggle(); err != nil {
			t.Fatal(err)
		}
		log("pause "+filepath.Ext(path), pocketMemorySample())
	}
	p.Close()
	log("closed", pocketMemorySample())
}
