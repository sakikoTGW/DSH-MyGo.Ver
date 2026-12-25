package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"dsh-mygo/internal/importer"
)

// Version 2 also repairs attachments left behind by the session-only migration.
const sharedHomeMarker = ".dsh-mygo-shared-home"
const sharedHomeMarkerBody = "2\n"

// ownedMarker is the file the Host requires before it accepts a non-empty state
// directory as its own (dsh.ensureIsolatedState).
const ownedMarker = ".dsh-mygo-owned"
const ownedMarkerBody = "dsh-mygo-isolated-state-v1\n"

// prepareSharedRuntimeHome folds legacy per-workspace homes into the shared
// home. Copy their durable attachments first, even when version 1 already moved
// every session. A failed pass leaves the marker eligible for a later retry.
func prepareSharedRuntimeHome(state string) {
	if state == "" {
		return
	}
	home := sharedRuntimeHome(state)
	marker := filepath.Join(home, sharedHomeMarker)
	body, err := os.ReadFile(marker)
	if err == nil && string(body) == sharedHomeMarkerBody {
		return
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return
	}
	// The Host refuses a non-empty directory that is not marked as its own, and
	// the sessions are written before the first launch would mark it.
	owned := filepath.Join(home, ownedMarker)
	if _, err := os.Lstat(owned); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(owned, []byte(ownedMarkerBody), 0o600); err != nil {
			return
		}
	} else if err != nil {
		return
	}
	legacyRoot := filepath.Join(state, "runtimes")
	legacy, err := os.ReadDir(legacyRoot)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return
	}
	// A version-1 migration may have removed sessions/ from the legacy home;
	// enumerate the known home roots, not only their remaining session paths.
	for _, entry := range legacy {
		if !entry.IsDir() {
			continue
		}
		if _, err := importer.CopyAttachmentStore(filepath.Join(legacyRoot, entry.Name()), home); err != nil {
			return
		}
	}
	for _, entry := range legacy {
		if !entry.IsDir() {
			continue
		}
		if err := mergeLegacySessions(filepath.Join(legacyRoot, entry.Name(), "sessions"), filepath.Join(home, "sessions")); err != nil {
			return
		}
	}
	_ = os.WriteFile(marker, []byte(sharedHomeMarkerBody), 0o600)
}

// mergeLegacySessions merges at session granularity: an existing workspace can
// still be missing a different session. Existing session logs are never changed.
func mergeLegacySessions(source, target string) error {
	workspaces, err := os.ReadDir(source)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, workspace := range workspaces {
		if !workspace.IsDir() {
			continue
		}
		from := filepath.Join(source, workspace.Name())
		sessions, err := os.ReadDir(from)
		if err != nil {
			return err
		}
		for _, session := range sessions {
			if !session.IsDir() {
				continue
			}
			to := filepath.Join(target, workspace.Name(), session.Name())
			if info, err := os.Lstat(to); err == nil {
				if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					return fmt.Errorf("refusing non-directory shared session: %s", to)
				}
				continue
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
				return err
			}
			if err := moveDirectory(filepath.Join(from, session.Name()), to); err != nil {
				return err
			}
		}
	}
	return nil
}

// moveDirectory renames a directory, falling back to a staged recursive copy
// across volumes. An incomplete copy never becomes a visible target session.
func moveDirectory(source, target string) error {
	if err := os.Rename(source, target); err == nil {
		return nil
	}
	staging, err := os.MkdirTemp(filepath.Dir(target), ".shared-home-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	if err := filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		destination := filepath.Join(staging, relative)
		if info.IsDir() {
			return os.MkdirAll(destination, 0o700)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing non-regular legacy session file: %s", path)
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		defer input.Close()
		output, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(output, input)
		return errors.Join(copyErr, output.Close())
	}); err != nil {
		return err
	}
	return os.Rename(staging, target)
}
