//go:build !windows

package app

import (
	"context"
	"os"
)

func (*workspaceFileTable) seedLocal(context.Context, *os.Root) bool { return false }
func indexedHidden(os.FileInfo) bool                                 { return false }
func indexedEntryHidden(os.DirEntry) bool                            { return false }
