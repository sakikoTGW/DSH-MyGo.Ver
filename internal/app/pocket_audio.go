package app

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var errPocketNoAudio = errors.New("pocket: no track loaded")
var errPocketPath = errors.New("pocket: expected a local MP3 or WAV file")

// This is a cheap filter for the library. Open performs the actual local
// file, format and device checks, even for a path from a saved playlist.
func pocketAudioFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav", ".mp3":
		return true
	}
	return false
}

// WAVEFORMATEX followed by the 12-byte MPEGLAYER3WAVEFORMAT extension.
type pocketWaveFormat struct {
	tag, channels          uint16
	rate, avg              uint32
	align, bits, extra, id uint16
	flags                  uint32
	block, frames, delay   uint16
}

func (out *pocketWaveFormat) waveData(f *os.File, end int64) (int64, int64, error) {
	var b [40]byte
	le := binary.LittleEndian
	if _, err := f.ReadAt(b[:12], 0); err != nil {
		return 0, 0, err
	}
	if string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return 0, 0, errPocketPath
	}
	end = min(end, 8+int64(le.Uint32(b[4:])))
	for off := int64(12); off+8 <= end; {
		if _, err := f.ReadAt(b[:8], off); err != nil {
			return 0, 0, err
		}
		size := int64(le.Uint32(b[4:]))
		off += 8
		if off+size > end {
			return 0, 0, errPocketPath
		}
		switch string(b[:4]) {
		case "fmt ":
			if size < 16 {
				return 0, 0, errPocketPath
			}
			if _, err := f.ReadAt(b[:min(size, 40)], off); err != nil {
				return 0, 0, err
			}
			format := pocketWaveFormat{tag: le.Uint16(b[0:]), channels: le.Uint16(b[2:]), rate: le.Uint32(b[4:]), avg: le.Uint32(b[8:]), align: le.Uint16(b[12:]), bits: le.Uint16(b[14:])}
			if format.tag == 0xfffe && size >= 40 {
				format.tag = le.Uint16(b[24:])
			}
			if (format.tag != 1 && !(format.tag == 3 && format.bits == 32)) || format.bits < 8 || format.bits > 32 || format.bits%8 != 0 ||
				format.channels < 1 || format.channels > 2 || format.rate < 1000 || format.rate > 384000 ||
				format.align != format.channels*(format.bits/8) || format.avg != format.rate*uint32(format.align) {
				return 0, 0, errPocketPath
			}
			*out = format
		case "data":
			if out.avg == 0 || size%int64(out.align) != 0 {
				return 0, 0, errPocketPath
			}
			return off, off + size, nil
		}
		off += size + (size & 1)
	}
	return 0, 0, errPocketPath
}

// Layer III lengths include the padding slot. MPEG-2 and 2.5 have one
// granule per frame, half the sample count used by MPEG-1.
func pocketMP3Frame(b []byte) (length, rate, bitrate, channels, samples int) {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe6 != 0xe2 || b[1]&0x18 == 0x08 || b[2]&0x0c == 0x0c {
		return
	}
	rate = [...]int{44100, 48000, 32000}[(b[2]>>2)&3]
	samples = 1152
	index := b[2] >> 4
	bitrate = [...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}[index]
	if b[1]&0x18 != 0x18 {
		bitrate = [...]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}[index]
		samples = 576
		rate /= 2
		if b[1]&0x18 == 0 {
			rate /= 2
		}
	}
	channels = 2
	if b[3]>>6 == 3 {
		channels = 1
	}
	if bitrate > 0 {
		length = samples*125*bitrate/rate + int((b[2]>>1)&1)
	}
	return
}

func pocketMP3Start(header []byte) (int64, error) {
	if len(header) < 10 {
		return 0, errPocketPath
	}
	if string(header[:3]) != "ID3" {
		return 0, nil
	}
	skip := int64(0)
	for _, v := range header[6:10] {
		if v >= 128 {
			return 0, errPocketPath
		}
		skip = skip<<7 | int64(v)
	}
	start := 10 + skip
	if header[3] == 4 && header[5]&0x10 != 0 {
		start += 10
	}
	return start, nil
}
