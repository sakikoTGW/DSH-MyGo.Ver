//go:build windows

package app

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

var (
	pocketKernel    = syscall.NewLazyDLL("kernel32.dll")
	pocketDriveType = pocketKernel.NewProc("GetDriveTypeW")
	pocketNewEvent  = pocketKernel.NewProc("CreateEventW")
	pocketSetEvent  = pocketKernel.NewProc("SetEvent")
)

// No URLs, UNC paths, device namespaces, alternate streams or redirected
// directories. Check components from the volume down before opening the file.
func pocketLocalAudio(path string) (*os.File, error) {
	if !pocketAudioFile(path) {
		return nil, errPocketPath
	}
	return pocketLocalFile(path)
}

// Use the same local drive and reparse-point checks for artwork and lyrics.
func pocketLocalFile(path string) (*os.File, error) {
	if len(path) < 4 || !utf8.ValidString(path) || !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 ||
		!filepath.IsLocal(path[3:]) || filepath.Clean(path) != path || strings.ContainsAny(path[3:], ":*?\"<>|") ||
		strings.IndexFunc(path, func(r rune) bool { return r < 32 }) >= 0 {
		return nil, errPocketPath
	}
	root, _ := syscall.UTF16PtrFromString(path[:3])
	kind, _, _ := pocketDriveType.Call(uintptr(unsafe.Pointer(root)))
	if kind != 2 && kind != 3 && kind != 5 && kind != 6 { // removable, fixed, CD, RAM disk
		return nil, errPocketPath
	}
	current := path[:3]
	for part := range strings.SplitSeq(path[3:], "\\") {
		if strings.HasSuffix(part, " ") || strings.HasSuffix(part, ".") {
			return nil, errPocketPath
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return nil, err
		}
		attr, ok := info.Sys().(*syscall.Win32FileAttributeData)
		if !ok || attr.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
			(current == path && !info.Mode().IsRegular()) {
			return nil, errPocketPath
		}
	}
	return os.Open(path)
}

// Let the Windows wave mapper stream both PCM and MPEG Layer III through
// its audio codec. The MPEGVideo MCI player also loads video/graph services.
type pocketWaveAPI struct {
	open, prepare, write, unprepare, pause, restart, position, reset, close *syscall.Proc
}

var pocketWave = sync.OnceValues(func() (*pocketWaveAPI, error) {
	var system [syscall.MAX_PATH]uint16
	n, _, _ := pocketKernel.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&system[0])), uintptr(len(system)))
	if n == 0 || n >= uintptr(len(system)) {
		return nil, errors.ErrUnsupported
	}
	lib, err := syscall.LoadDLL(filepath.Join(syscall.UTF16ToString(system[:n]), "winmm.dll"))
	if err != nil {
		return nil, err
	}
	var api pocketWaveAPI
	for name, dst := range map[string]**syscall.Proc{
		"Open": &api.open, "PrepareHeader": &api.prepare, "Write": &api.write,
		"UnprepareHeader": &api.unprepare, "Pause": &api.pause, "Restart": &api.restart,
		"GetPosition": &api.position, "Reset": &api.reset, "Close": &api.close,
	} {
		if *dst, err = lib.FindProc("waveOut" + name); err != nil {
			lib.Release()
			return nil, err
		}
	}
	return &api, nil
})

// WAVEHDR in mmeapi.h. The mapper retains these pointers until unprepare.
type pocketWaveHeader struct {
	data             *byte
	length, recorded uint32
	user             uintptr
	flags, loops     uint32
	next, reserved   uintptr
}

type pocketWaveBuffers struct {
	headers [3]pocketWaveHeader
	data    [3][16384]byte
}

type pocketAudio struct {
	pocketAudioEvents
	// A pending track can be indexed while the current one is playing.
	// Reuse its parser and the retired index on the next change.
	loading sync.Mutex
	spare   *pocketAudioTrack
	reader  *bufio.Reader

	mu       sync.Mutex
	requests chan func() error
	results  chan error
	event    syscall.Handle

	api                   *pocketWaveAPI
	device                uintptr
	buffers               *pocketWaveBuffers
	pin                   runtime.Pinner
	track                 *pocketAudioTrack
	cursor                int64
	first, queued, baseMS int
	playing               bool
	streamErr             error
}

// Use a single auto-reset event for buffer completion and serialized UI
// requests. A paused player waits indefinitely without a polling timer.
func (p *pocketAudio) command(open bool, f func() error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.requests == nil {
		if !open {
			return errPocketNoAudio
		}
		api, err := pocketWave()
		if err != nil {
			return err
		}
		event, _, err := pocketNewEvent.Call(0, 0, 0, 0)
		if event == 0 {
			return err
		}
		p.api, p.event = api, syscall.Handle(event)
		p.requests, p.results = make(chan func() error, 1), make(chan error)
		go p.run()
	}
	p.requests <- f
	pocketSetEvent.Call(uintptr(p.event))
	err := <-p.results
	if p.device == 0 {
		syscall.CloseHandle(p.event)
		p.requests, p.results, p.event = nil, nil, 0
	}
	return err
}

func (p *pocketAudio) run() {
	for {
		syscall.WaitForSingleObject(p.event, syscall.INFINITE)
		select {
		case call := <-p.requests:
			err := call()
			closed := p.device == 0
			p.results <- err
			if closed {
				return
			}
		default:
		}
		if p.playing {
			if err := p.refill(); err != nil {
				p.stop()
				p.streamErr = err
				p.signalStreamError()
			}
		}
	}
}

func (p *pocketAudio) control(proc *syscall.Proc) error {
	code, _, _ := proc.Call(p.device)
	if code != 0 {
		return fmt.Errorf("pocket: %s failed (%d)", proc.Name, code)
	}
	return nil
}

func (p *pocketAudio) block(proc *syscall.Proc, h *pocketWaveHeader) error {
	code, _, _ := proc.Call(p.device, uintptr(unsafe.Pointer(h)), unsafe.Sizeof(*h))
	if code != 0 {
		return fmt.Errorf("pocket: %s failed (%d)", proc.Name, code)
	}
	return nil
}

// No handles or audio devices are retained by the background indexer.
// Reopen and compare file identity before using the prepared seek table.
type pocketPrepared struct {
	info  os.FileInfo
	track pocketAudioTrack
}

func preparePocketAudio(path string) *pocketPrepared {
	f, err := pocketLocalAudio(filepath.FromSlash(path))
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	a := &pocketPrepared{info: info}
	if a.track.load(f, bufio.NewReaderSize(nil, 32768)) != nil {
		return nil
	}
	a.track.file = nil
	return a
}

func (p *pocketAudio) Open(path string) error { return p.openAt(path, 0, nil) }

func (p *pocketAudio) openAt(path string, start int, prepared *pocketPrepared) error {
	p.loading.Lock()
	defer p.loading.Unlock()
	path = filepath.FromSlash(path)
	f, err := pocketLocalAudio(path)
	if err != nil {
		return err
	}
	if p.spare == nil {
		p.spare = new(pocketAudioTrack)
	}
	track := p.spare
	if prepared != nil {
		info, e := f.Stat()
		if e != nil || info.Size() != prepared.info.Size() || !info.ModTime().Equal(prepared.info.ModTime()) || !os.SameFile(info, prepared.info) {
			prepared = nil
		}
	}
	if prepared != nil {
		*track = prepared.track
		track.file = f
	} else {
		if p.reader == nil {
			p.reader = bufio.NewReaderSize(nil, 32768)
		}
		if err := track.load(f, p.reader); err != nil {
			f.Close()
			return err
		}
	}
	if start < 0 || start >= track.duration {
		start = 0
	}
	offset := track.start
	if start > 0 {
		offset, err = track.offset(start)
		if err != nil {
			f.Close()
			return err
		}
	}
	err = p.command(true, func() error {
		// Reuse the mapper on same-format changes. Query support before
		// releasing an existing device when a track changes format.
		const waveMapper, query, callbackEvent = 0xffffffff, 1, 0x50000
		replace := p.device != 0 && p.track.format != track.format
		if replace {
			if code, _, _ := p.api.open.Call(0, waveMapper, uintptr(unsafe.Pointer(&track.format)), 0, 0, query); code != 0 {
				return errPocketPath
			}
		}
		p.spare = p.track
		if replace {
			p.closeStream()
		}
		if p.device == 0 {
			var handle uintptr
			code, _, _ := p.api.open.Call(uintptr(unsafe.Pointer(&handle)), waveMapper, uintptr(unsafe.Pointer(&track.format)), uintptr(p.event), 0, callbackEvent)
			if code != 0 {
				return fmt.Errorf("pocket: waveOutOpen failed (%d)", code)
			}
			p.device = handle
			if p.buffers == nil {
				p.buffers = new(pocketWaveBuffers)
			}
			p.pin.Pin(p.buffers)
		} else {
			p.stop()
			p.track.file.Close()
		}
		p.track = track
		p.baseMS, p.cursor, p.playing, p.streamErr = start, offset, true, nil
		p.streamFailed.Store(false)
		if err := p.refill(); err != nil {
			p.closeStream()
			return err
		}
		return nil
	})
	if err != nil {
		f.Close()
	}
	return err
}

func (p *pocketAudio) refill() error {
	const done = 1 // WHDR_DONE
	h := &p.buffers.headers
	for p.queued > 0 && h[p.first].flags&done != 0 {
		if err := p.block(p.api.unprepare, &h[p.first]); err != nil {
			return err
		}
		p.first = (p.first + 1) % len(h)
		p.queued--
	}
	for p.queued < len(h) && p.cursor < p.track.end {
		i := (p.first + p.queued) % len(h)
		data := p.buffers.data[i][:]
		n, err := p.track.read(p.cursor, data)
		if err != nil {
			return err
		}
		h[i] = pocketWaveHeader{data: &data[0], length: uint32(n)}
		if err = p.block(p.api.prepare, &h[i]); err != nil {
			return err
		}
		if err = p.block(p.api.write, &h[i]); err != nil {
			p.block(p.api.unprepare, &h[i])
			return err
		}
		p.cursor += int64(n)
		p.queued++
	}
	if p.queued == 0 {
		p.baseMS, p.playing = p.track.duration, false
	}
	return nil
}

func (p *pocketAudio) stop() {
	p.control(p.api.reset)
	for p.queued > 0 {
		p.block(p.api.unprepare, &p.buffers.headers[p.first])
		p.first = (p.first + 1) % len(p.buffers.headers)
		p.queued--
	}
	p.playing = false
}

func (p *pocketAudio) closeStream() {
	p.stop()
	p.control(p.api.close)
	p.pin.Unpin()
	p.track.file.Close()
	p.track, p.device = nil, 0
}

func (p *pocketAudio) Toggle() error {
	return p.command(false, func() error {
		if p.streamErr != nil {
			return p.streamErr
		}
		if p.playing {
			if err := p.control(p.api.pause); err != nil {
				return err
			}
			p.playing = false
			return nil
		}
		if p.baseMS >= p.track.duration {
			return p.seek(0, true)
		}
		if err := p.control(p.api.restart); err != nil {
			return err
		}
		p.playing = true
		return nil
	})
}

func (p *pocketAudio) Status() (playing bool, positionMS int, durationMS int) {
	p.command(false, func() error {
		if p.streamErr != nil {
			return p.streamErr
		}
		playing, durationMS, positionMS = p.playing, p.track.duration, p.baseMS
		if p.queued == 0 {
			return nil
		}
		// The mapper often returns TIME_BYTES even if TIME_MS was requested.
		position := [3]uint32{1}
		if code, _, _ := p.api.position.Call(p.device, uintptr(unsafe.Pointer(&position[0])), unsafe.Sizeof(position)); code != 0 {
			return nil
		}
		elapsed := int64(position[1])
		switch position[0] {
		case 1:
		case 2:
			elapsed = elapsed * 1000 / int64(p.track.format.rate)
		case 4:
			elapsed = elapsed * 1000 / int64(p.track.format.avg)
		default:
			return nil
		}
		positionMS = min(durationMS, positionMS+int(elapsed))
		return nil
	})
	return
}

func (p *pocketAudio) Peaks() (peaks [48]float32) {
	p.command(false, func() error { peaks = p.track.peaks; return nil })
	return
}

func (p *pocketAudio) Rhythm() (rhythm pocketRhythm) {
	p.command(false, func() error { rhythm = p.track.rhythm; return nil })
	return
}

func (p *pocketAudio) Seek(ms int) error {
	return p.command(false, func() error { return p.seek(min(max(ms, 0), p.track.duration), p.playing) })
}

func (p *pocketAudio) seek(ms int, play bool) error {
	offset, err := p.track.offset(ms)
	if err != nil {
		return err
	}
	p.stop()
	p.baseMS, p.cursor, p.streamErr = ms, offset, nil
	p.streamFailed.Store(false)
	if ms == p.track.duration {
		return nil
	}
	if !play {
		if err = p.control(p.api.pause); err != nil {
			return err
		}
	}
	if err = p.refill(); err != nil {
		p.stop()
		p.streamErr = err
		return err
	}
	p.playing = play
	return nil
}

func (p *pocketAudio) Close() {
	p.command(false, func() error {
		p.closeStream()
		p.buffers = nil
		return nil
	})
	if p.loading.TryLock() {
		p.spare, p.reader = nil, nil
		p.loading.Unlock()
	}
}
