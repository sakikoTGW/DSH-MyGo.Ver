//go:build !windows

package app

import (
	"errors"
	"image"
	"io"
	"os"
)

func pocketLocalFile(path string) (*os.File, error) { return os.Open(path) }

type pocketAudio struct{ pocketAudioEvents }
type pocketPrepared struct{}

func preparePocketAudio(string) *pocketPrepared                { return nil }
func (*pocketAudio) openAt(string, int, *pocketPrepared) error { return errors.ErrUnsupported }

func (*pocketAudio) Open(string) error                     { return errors.ErrUnsupported }
func (*pocketAudio) Toggle() error                         { return errPocketNoAudio }
func (*pocketAudio) Close()                                {}
func (*pocketAudio) Status() (bool, int, int)              { return false, 0, 0 }
func (*pocketAudio) Seek(int) error                        { return errPocketNoAudio }
func (*pocketAudio) Peaks() [48]float32                    { return [48]float32{} }
func (*pocketAudio) Rhythm() pocketRhythm                  { return pocketRhythm{} }
func pocketLargeCover(io.ReadSeeker, int, int) image.Image { return nil }
