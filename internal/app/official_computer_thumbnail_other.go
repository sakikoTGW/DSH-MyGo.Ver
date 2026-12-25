//go:build !windows

package app

const computerPreviewSupported = false

func newComputerThumbnail(uint32) computerThumbnail { return nil }
