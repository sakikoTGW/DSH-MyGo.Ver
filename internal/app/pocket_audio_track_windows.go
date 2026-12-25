//go:build windows

package app

import (
	"bufio"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
)

const pocketMP3 = 0x55

type pocketAudioTrack struct {
	file       *os.File
	format     pocketWaveFormat
	start, end int64
	duration   int
	peaks      [48]float32
	rhythm     pocketRhythm
	// One fixed-size seek table, independent of track length and bitrate.
	offsets                 [2048]int64
	stride, frames, samples int
}

func (tr *pocketAudioTrack) load(f *os.File, r *bufio.Reader) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	*tr = pocketAudioTrack{file: f, end: info.Size()}
	if strings.EqualFold(filepath.Ext(f.Name()), ".wav") {
		tr.start, tr.end, err = tr.format.waveData(f, tr.end)
		if err == nil {
			tr.duration = int((tr.end - tr.start) * 1000 / int64(tr.format.avg))
			tr.wavePeaks()
		}
	} else {
		r.Reset(f)
		err = tr.mp3(r)
		r.Reset(nil)
	}
	if err != nil {
		return err
	}
	if tr.duration <= 0 {
		return errPocketPath
	}
	return nil
}

// Keep the existing 2048-byte waveform probes. Between them take short
// PCM energy samples in file order, with bounded I/O on long recordings.
func (tr *pocketAudioTrack) wavePeaks() {
	var b [2048]byte
	step := int(tr.format.bits / 8)
	align := int64(tr.format.align)
	var meter pocketRhythmMeter
	perBar := max(1, min(96, tr.duration/(20*len(tr.peaks))))
	// For long recordings, sample the first five seconds of each bar
	// instead of spacing the observations so far apart they miss attacks.
	sparse := tr.duration > pocketRhythmWindow*len(tr.peaks)
	if sparse {
		tr.rhythm.window = (tr.duration + len(tr.peaks) - 1) / len(tr.peaks)
	}
	probes := perBar * len(tr.peaks)
	rate := int64(tr.format.rate)
	probeBytes := min(512, (tr.end-tr.start)/int64(probes)) / align * align
	for i := range probes {
		frame := (tr.end - tr.start) * int64(i) / int64(probes) / align
		bar := i / perBar
		ms := int(frame * 1000 / rate)
		if sparse {
			within := rate * pocketRhythmWindow * int64(i%perBar) / (1000 * int64(perBar))
			frame = (tr.end-tr.start)*int64(bar)/int64(len(tr.peaks))/align + within
			ms = bar*tr.rhythm.window + int(within*1000/rate)
		}
		off := tr.start + frame*align
		peak := i%perBar == 0
		size := min(int64(len(b)), tr.end-off)
		if !peak {
			size = min(size, 512)
		}
		n, _ := tr.file.ReadAt(b[:size], off)
		window := min(n, int(probeBytes))
		var energy float64
		for j := 0; j+step <= n; j += step {
			var level float32
			if tr.format.tag == 3 {
				level = math.Float32frombits(binary.LittleEndian.Uint32(b[j:]))
			} else if step == 1 {
				level = (float32(b[j]) - 128) / 128
			} else {
				level = float32(int8(b[j+step-1]))/128 + float32(b[j+step-2])/32768
			}
			if level < 0 {
				level = -level
			}
			if peak && level > tr.peaks[bar] {
				tr.peaks[bar] = min(level, 1)
			}
			if j < window && level > 0 {
				a := min(level, 1)
				energy += float64(a * a)
			}
		}
		if window >= step {
			meter.sample(&tr.rhythm, ms, float32(math.Sqrt(energy/float64(window/step))))
		}
	}
	meter.finish(&tr.rhythm)
}

func (tr *pocketAudioTrack) mp3(r *bufio.Reader) error {
	header, err := r.Peek(10)
	if err != nil {
		return errPocketPath
	}
	tr.start, err = pocketMP3Start(header)
	if err != nil {
		return err
	}
	if tr.start > 0 {
		if _, err := tr.file.Seek(tr.start, 0); err != nil {
			return err
		}
		r.Reset(tr.file)
	}
	tr.stride = 1
	off := tr.start
	// Collect gain while the seek table is built. A single maximum over
	// several seconds often picks the same transient in every column.
	var bands [len(tr.peaks)]struct {
		sum           float64
		active, total int
	}
	var meter pocketRhythmMeter
	for off+4 <= tr.end {
		b, err := r.Peek(4)
		if err != nil {
			return err
		}
		length, rate, bitrate, channels, samples := pocketMP3Frame(b)
		if length == 0 || off+int64(length) > tr.end {
			break
		}
		if tr.frames == 0 {
			tr.format = pocketWaveFormat{tag: pocketMP3, channels: uint16(channels), rate: uint32(rate), align: 1, extra: 12, id: 1, frames: 1}
			tr.samples = samples
		}
		// The mapper sizes its PCM output from this rate. Size for the
		// largest expansion, not the bitrate of a Xing header or a loud
		// opening frame, or quieter VBR blocks are truncated in playback.
		if tr.frames == 0 || int(tr.format.avg) > bitrate*125 {
			tr.format.avg = uint32(bitrate * 125)
			tr.format.block = uint16(length)
		}
		if tr.format.rate != uint32(rate) || tr.format.channels != uint16(channels) {
			return errPocketPath
		}
		if tr.frames == len(tr.offsets)*tr.stride {
			for i := 0; i < len(tr.offsets)/2; i++ {
				tr.offsets[i] = tr.offsets[2*i]
			}
			tr.stride *= 2
		}
		if tr.frames%tr.stride == 0 {
			tr.offsets[tr.frames/tr.stride] = off
		}
		b, err = r.Peek(length)
		if err != nil {
			return err
		}
		i := (off - tr.start) * int64(len(tr.peaks)) / (tr.end - tr.start)
		bands[i].total++
		level := pocketMP3Level(b, channels, samples)
		// Frame time is independent of bitrate, including in VBR tracks.
		meter.sample(&tr.rhythm, int(int64(tr.frames)*int64(samples)*1000/int64(rate)), level)
		if level > 0 {
			bands[i].sum += float64(level)
			bands[i].active++
		}
		r.Discard(length)
		off += int64(length)
		tr.frames++
	}
	if tr.frames < 2 {
		return errPocketPath
	}
	tr.end = off
	meter.finish(&tr.rhythm)
	tr.duration = int(int64(tr.frames) * int64(tr.samples) * 1000 / int64(tr.format.rate))
	// global_gain is logarithmic. Map the range of mean gains to the
	// display, keeping at least two gain steps of range to avoid magnifying
	// rounding noise. Empty frames reduce the height of partly silent bars.
	low, high := 1.0, 0.0
	for _, band := range bands {
		if band.active > 0 {
			mean := band.sum / float64(band.active)
			low, high = min(low, mean), max(high, mean)
		}
	}
	span := max(2.0/255, high-low)
	for i, band := range bands {
		if band.active > 0 {
			mean := band.sum / float64(band.active)
			level := 1 - .8*(high-mean)/span
			tr.peaks[i] = float32(level * math.Sqrt(float64(band.active)/float64(band.total)))
		}
	}
	return nil
}

// Approximate the relative envelope from the coded granules. The system
// mapper decodes MP3 privately, so no PCM samples are available here.
func pocketMP3Level(b []byte, channels, samples int) float32 {
	if len(b) < 4 || (channels != 1 && channels != 2) || (samples != 576 && samples != 1152) {
		return 0
	}
	offset := 4
	if b[1]&1 == 0 {
		offset += 2 // optional CRC precedes the side information
	}
	// MPEG-2/2.5: 8 reservoir bits, one private bit per channel.
	// MPEG-1: 9 reservoir bits, 5/3 private bits and 4 SCFSI bits
	// per channel. The first granule starts at bit 18 (mono) or 20.
	at, span, parts := 8+channels, 63, channels
	if samples == 1152 {
		at, span, parts = 16+channels*2, 59, 2*channels
	}
	if len(b) < offset+(at+parts*span)/8 {
		return 0
	}
	var level int
	for i := 0; i < parts; i++ {
		bit := at + i*span
		// Each granule/channel starts with part2_3_length (12),
		// big_values (9), then global_gain (8), most significant bit first.
		used := binary.BigEndian.Uint32(b[offset+bit/8:]) >> (20 - bit%8) & 4095
		if used != 0 {
			g := bit + 21
			gain := binary.BigEndian.Uint16(b[offset+g/8:]) >> (8 - g%8) & 255
			level = max(level, int(gain))
		}
	}
	return float32(level) / 255
}

func (tr *pocketAudioTrack) offset(ms int) (int64, error) {
	if ms >= tr.duration {
		return tr.end, nil
	}
	if tr.format.tag != pocketMP3 {
		return tr.start + int64(ms)*int64(tr.format.rate)/1000*int64(tr.format.align), nil
	}
	frame := min(tr.frames-1, int(int64(ms)*int64(tr.format.rate)/1000/int64(tr.samples)))
	off := tr.offsets[frame/tr.stride]
	var b [4]byte
	for i := 0; i < frame%tr.stride; i++ {
		if _, err := tr.file.ReadAt(b[:], off); err != nil {
			return 0, err
		}
		n, _, _, _, _ := pocketMP3Frame(b[:])
		if n == 0 {
			return 0, errPocketPath
		}
		off += int64(n)
	}
	return off, nil
}

// A block is about 160 ms. Never split a sample or MPEG frame across
// waveOutWrite calls, including VBR files and the final short buffer.
func (tr *pocketAudioTrack) read(offset int64, b []byte) (int, error) {
	f := tr.format
	n := min(int64(len(b)), tr.end-offset)
	if f.tag != pocketMP3 {
		n = min(n, int64(f.avg)/6)
		n -= n % int64(f.align)
	}
	if _, err := tr.file.ReadAt(b[:n], offset); err != nil {
		return 0, err
	}
	if f.tag != pocketMP3 {
		return int(n), nil
	}
	total := 0
	for i := 0; i < max(1, int(f.rate)/6/tr.samples); i++ {
		length, _, _, _, _ := pocketMP3Frame(b[total:n])
		if length == 0 || total+length > int(n) {
			break
		}
		total += length
	}
	if total == 0 {
		return 0, errPocketPath
	}
	return total, nil
}
