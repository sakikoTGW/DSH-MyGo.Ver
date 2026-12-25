//go:build !windows

package app

import "os"

func replaceOfficialShortcutFile(source, destination string) error {
	return os.Rename(source, destination)
}

func preserveExportDestinationDACL(temporaryPath, destination string) error { return nil }
