// Package directorywatch observes changes to local trees without keeping a
// second copy of the application's index or requiring a running UI.
package directorywatch

import (
	"context"
	"io"
)

// Watch starts a recursive watch before returning, so the initial listing can
// run without losing changes. Notifications are hints, including both sides
// of a rename, relative to root with slash separators. Queue work in notify,
// which runs serially on a background goroutine. On overflow the subscription
// ends and the caller should start a fresh watch and listing on next use.
// Canceling ctx or closing the returned subscription also stops the watch.
func Watch(ctx context.Context, root string, notify func(paths []string, overflow bool)) (io.Closer, error) {
	return watch(ctx, root, notify, nil)
}

// WatchNames is like Watch, but reports content-only changes just for files
// accepted by includeWrite (for example, ignore files affecting membership).
func WatchNames(ctx context.Context, root string, notify func([]string, bool), includeWrite func(string) bool) (io.Closer, error) {
	return watch(ctx, root, notify, includeWrite)
}
