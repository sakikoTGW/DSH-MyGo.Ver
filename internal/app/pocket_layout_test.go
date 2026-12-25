package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
)

func TestPocketLayoutOrder(t *testing.T) {
	base := defaultPocketLayout()
	base.Folded = true
	moved := base.moveApp("shelf", "prompts")
	if !slices.Equal(moved.Apps, []string{"favorites", "shelf", "prompts", "music"}) || !moved.Folded {
		t.Fatal(moved)
	}
	first := moved.moveApp("music", "favorites")
	if !slices.Equal(first.Apps, []string{"music", "favorites", "shelf", "prompts"}) ||
		!reflect.DeepEqual(first.moveApp("music", ""), moved) {
		t.Fatal(first)
	}
	for _, next := range []pocketLayout{
		base.moveApp("item:x", "music"), base.moveApp("music", "missing"), base.moveApp("music", "music"),
	} {
		if !reflect.DeepEqual(next, base) {
			t.Fatal(next)
		}
	}
	full, ok := base.moveDock("item:x", "prompts")
	if !ok || !slices.Equal(full.Dock, []string{"shelf", "item:x", "prompts", "music"}) {
		t.Fatal(full)
	}
	if next, ok := full.moveDock("favorites", "music"); ok || !reflect.DeepEqual(next, full) {
		t.Fatal("fifth dock item displaced an existing item", next)
	}
	if next, ok := full.moveDock("item:x", "item:x"); !ok || !reflect.DeepEqual(next, full) {
		t.Fatal("self drop", next)
	}
	last, ok := full.moveDock("item:x", "")
	if !ok || !slices.Equal(last.Dock, []string{"shelf", "prompts", "music", "item:x"}) ||
		!reflect.DeepEqual(last.removeDock("item:x"), base) {
		t.Fatal(last)
	}
	changed, ok := full.removeDock("shelf").moveDock("favorites", "item:x")
	if !ok || !slices.Equal(changed.Dock, []string{"favorites", "item:x", "prompts", "music"}) {
		t.Fatal(changed)
	}
	if !slices.Equal(base.Apps, []string{"shelf", "favorites", "prompts", "music"}) ||
		!slices.Equal(base.Dock, []string{"shelf", "prompts", "music"}) ||
		!slices.Equal(full.Dock, []string{"shelf", "item:x", "prompts", "music"}) {
		t.Fatal("a preview modified a previous layout", base, full)
	}
}

func TestPocketLayoutInvalidDrop(t *testing.T) {
	l := defaultPocketLayout()
	for _, key := range []string{"", "other", "item:", "item:../file", "item:\n", "item:" + strings.Repeat("a", 81)} {
		if got, ok := l.moveDock(key, ""); ok || !reflect.DeepEqual(got, l) {
			t.Fatalf("accepted %q: %+v", key, got)
		}
	}
	if got, ok := l.moveDock("favorites", "item:gone"); ok || !reflect.DeepEqual(got, l) {
		t.Fatal("inserted at a stale target", got)
	}
}

func TestPocketLayoutStorage(t *testing.T) {
	var f shelfFiles
	if path, err := f.pocketLayoutPath(); err != nil || path != "" {
		t.Fatal("empty profile must not resolve to the working directory", path, err)
	}
	if got, err := f.loadPocketLayout(); err != nil || !reflect.DeepEqual(got, defaultPocketLayout()) {
		t.Fatal(got, err)
	}
	if err := f.savePocketLayout(defaultPocketLayout()); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if _, err := f.load(root); err != nil {
		t.Fatal(err)
	}
	if got, err := f.loadPocketLayout(); err != nil || !reflect.DeepEqual(got, defaultPocketLayout()) {
		t.Fatal(got, err)
	}
	want, ok := defaultPocketLayout().moveApp("music", "shelf").moveDock("item:abc", "")
	if !ok {
		t.Fatal(want)
	}
	want.Folded = true
	if err := f.savePocketLayout(want); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "shelf", "pocket.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "shelf", "library.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("layout wrote the shelf library", err)
	}
	if got, err := f.loadPocketLayout(); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	for _, key := range want.Dock {
		want = want.removeDock(key)
	}
	if err := f.savePocketLayout(want); err != nil {
		t.Fatal(err)
	}
	if got, err := f.loadPocketLayout(); err != nil || len(got.Dock) != 0 || !got.Folded {
		t.Fatal("empty dock was reset on load", got, err)
	}
}

func TestPocketLayoutRejectsInvalidStorage(t *testing.T) {
	f := shelfFiles{dir: t.TempDir()}
	path := filepath.Join(f.dir, "pocket.json")
	const header = `{"apps":["shelf","favorites","prompts","music"],"dock":`
	for _, raw := range []string{
		`{`, `{"apps":["shelf","prompts","music","music"],"dock":[]}`,
		header + `["shelf","shelf"]}`, header + `["unknown"]}`,
		header + `["shelf","prompts","music","favorites","item:x"]}`,
		header + `[]}{}`, header + `[]}` + strings.Repeat(" ", 4096),
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := f.loadPocketLayout(); !errors.Is(err, shelf.ErrStorage) || !reflect.DeepEqual(got, defaultPocketLayout()) {
			t.Fatal(got, err)
		}
		if err := f.savePocketLayout(pocketLayout{}); !errors.Is(err, shelf.ErrStorage) {
			t.Fatal("invalid save", err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != raw {
			t.Fatal("corrupt original changed", err)
		}
	}
	// An unsafe shelf layout must reject both reads and writes.
	if err := os.WriteFile(filepath.Join(f.dir, "objects"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.loadPocketLayout(); !errors.Is(err, shelf.ErrStorage) {
		t.Fatal(err)
	}
	if err := f.savePocketLayout(defaultPocketLayout()); !errors.Is(err, shelf.ErrStorage) {
		t.Fatal(err)
	}
}
