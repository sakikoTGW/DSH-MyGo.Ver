package app

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"dsh-mygo/internal/features/shelf"
)

const pocketDockLimit = 4

type pocketLayout struct {
	Apps     []string           `json:"apps"`
	Dock     []string           `json:"dock"`
	Folded   bool               `json:"folded"`
	Detached bool               `json:"detached,omitempty"`
	Position *pocketBarPosition `json:"position,omitempty"`
}

// Coordinates are screen DIPs. A missing position follows the main window.
type pocketBarPosition struct{ X, Y int }

func defaultPocketLayout() pocketLayout {
	return pocketLayout{
		Apps: []string{"shelf", "favorites", "prompts", "music"},
		Dock: []string{"shelf", "prompts", "music"},
	}
}

func validPocketDockKey(key string) bool {
	id, item := strings.CutPrefix(key, "item:")
	if !item {
		return slices.Contains(defaultPocketLayout().Apps, key)
	}
	// Only the opaque shelf ID is persisted, never the item's text or path.
	return id != "" && len(id) <= 80 && utf8.ValidString(id) && !strings.ContainsAny(id, "\x00\r\n/\\")
}

func (l pocketLayout) valid() bool {
	if p := l.Position; p != nil && (p.X < -1<<20 || p.X > 1<<20 || p.Y < -1<<20 || p.Y > 1<<20) {
		return false
	}
	apps := defaultPocketLayout().Apps
	if len(l.Apps) != len(apps) || len(l.Dock) > pocketDockLimit {
		return false
	}
	for _, key := range apps {
		if !slices.Contains(l.Apps, key) {
			return false
		}
	}
	for i, key := range l.Dock {
		if !validPocketDockKey(key) || slices.Contains(l.Dock[:i], key) {
			return false
		}
	}
	return true
}

// A hover preview must not reorder the original layout. A stale drop target
// is rejected, while dropping a key onto itself is a successful no-op.
func movePocketKey(order []string, key, before string) ([]string, bool) {
	next := slices.Clone(order)
	if key == before {
		return order, slices.Contains(order, key)
	}
	if i := slices.Index(next, key); i >= 0 {
		next = slices.Delete(next, i, i+1)
	}
	if before == "" {
		return append(next, key), true
	}
	index := slices.Index(next, before)
	if index < 0 {
		return order, false
	}
	return slices.Insert(next, index, key), true
}

func (l pocketLayout) moveApp(key, before string) pocketLayout {
	if slices.Contains(l.Apps, key) {
		l.Apps, _ = movePocketKey(l.Apps, key, before)
	}
	return l
}

func (l pocketLayout) moveDock(key, before string) (pocketLayout, bool) {
	if !validPocketDockKey(key) || len(l.Dock) >= pocketDockLimit && !slices.Contains(l.Dock, key) {
		return l, false
	}
	var ok bool
	l.Dock, ok = movePocketKey(l.Dock, key, before)
	return l, ok
}

func (l pocketLayout) removeDock(key string) pocketLayout {
	if i := slices.Index(l.Dock, key); i >= 0 {
		l.Dock = slices.Delete(slices.Clone(l.Dock), i, i+1)
	}
	return l
}

func (f *shelfFiles) pocketLayoutPath() (string, error) {
	if f.dir == "" {
		return "", nil // In-memory profile.
	}
	if !f.safeLayout() {
		return "", shelf.ErrStorage
	}
	path := filepath.Join(f.dir, "pocket.json")
	info, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err == nil && !info.Mode().IsRegular() {
		return "", shelf.ErrStorage
	}
	return path, nil
}

func (f *shelfFiles) loadPocketLayout() (pocketLayout, error) {
	path, err := f.pocketLayoutPath()
	if err != nil || path == "" {
		return defaultPocketLayout(), err
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return defaultPocketLayout(), nil
	}
	if err != nil {
		return defaultPocketLayout(), err
	}
	defer file.Close()
	// Four IDs fit in 4 KiB even if every byte needs a JSON escape.
	src := &io.LimitedReader{R: file, N: 4096 + 1}
	d := json.NewDecoder(src)
	d.DisallowUnknownFields()
	var l pocketLayout
	if d.Decode(&l) != nil || d.Decode(new(any)) != io.EOF || src.N == 0 || !l.valid() {
		return defaultPocketLayout(), shelf.ErrStorage
	}
	return l, nil
}

func (f *shelfFiles) savePocketLayout(l pocketLayout) error {
	if !l.valid() {
		return shelf.ErrStorage
	}
	path, err := f.pocketLayoutPath()
	if err != nil || path == "" {
		return err
	}
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return writeStateFile(path, data, 0600)
}
