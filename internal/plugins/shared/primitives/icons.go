package primitives

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// IconWeight is the stroke weight of an official product icon.
//
// The official artwork publishes each glyph at two weights, `regular`
// (strokeWidth 1) and `medium` (strokeWidth 1.3), which ops/extract-icons.ps1
// exports as separate files.
type IconWeight string

// The two weights of ICON_ARTWORK.
const (
	IconRegular IconWeight = "regular"
	IconMedium  IconWeight = "medium"
)

// IconFileSuffix is the file extension the extractor writes.
const IconFileSuffix = ".svg"

// Errors an IconSet returns.
var (
	// ErrUnknownIcon reports a glyph name with no exported artwork.
	ErrUnknownIcon = errors.New("primitives: unknown icon")
	// ErrBadIconName reports a name that is not a glyph (empty, or carrying
	// path separators, so a hostile IR node cannot read outside the icon
	// directory).
	ErrBadIconName = errors.New("primitives: invalid icon name")
)

// symbolID returns the sprite symbol id of one glyph weight, as
// artwork.ts's iconSymbolId does: `dsw-icon-<glyph>-<weight>`.
func symbolID(glyph string, weight IconWeight) string {
	return "dsw-icon-" + glyph + "-" + string(weight)
}

// The sprite id prefixes an IR `<use href>` may carry. The official sheet
// publishes `dsw-icon-`; IR fixtures and this project's own assets use
// `dsh-icon-`. Both resolve to the same file.
var symbolPrefixes = []string{"dsw-icon-", "dsh-icon-"}

// iconNamePattern is the shape of an ICON_ARTWORK key: lowercase letters,
// digits and hyphens, starting with a letter or digit.
var iconNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// IconSet resolves official product-icon names to parsed SVGs, reading the
// exported files through an fs.FS the caller owns.
//
// The native plugin runtime embeds `assets/official` itself (package
// main holds that embed) and hands the filesystem in here, because a Go embed
// directive cannot reach outside its own package directory. The zero value is
// not usable; call NewIconSet.
type IconSet struct {
	fsys fs.FS
	dir  string

	mu    sync.Mutex
	cache map[string]*ui.SVG
	names []string
}

// NewIconSet returns an IconSet reading `<dir>/*.svg` from fsys. A directory of
// "official" with an os.DirFS of the assets directory is the layout the
// extractor writes.
func NewIconSet(fsys fs.FS, dir string) *IconSet {
	return &IconSet{fsys: fsys, dir: strings.TrimSuffix(dir, "/"), cache: map[string]*ui.SVG{}}
}

// Valid reports whether s can be an IconSet (a filesystem was given).
func (s *IconSet) Valid() bool { return s != nil && s.fsys != nil }

// SplitSymbolID splits a `<use href>` target into its glyph and weight.
//
// It accepts the full sprite ids `#dsw-icon-plus-outline-regular` and
// `#dsh-icon-plus-outline-medium`, a bare symbol id without the `#`, and a
// plain glyph name (`plus-outline`), which defaults to the regular weight. ok is
// false when the string names no glyph weight this package can read.
func SplitSymbolID(use string) (glyph string, weight IconWeight, ok bool) {
	glyph, weight, _, ok = splitSymbolID(use)
	return glyph, weight, ok
}

// splitSymbolID is SplitSymbolID, also reporting whether the target named its
// weight, so a caller-supplied weight can fill in one that did not.
func splitSymbolID(use string) (glyph string, weight IconWeight, hasWeight, ok bool) {
	s := strings.TrimSpace(use)
	s = strings.TrimPrefix(s, "#")
	s = strings.TrimPrefix(s, "url(#")
	s = strings.TrimSuffix(s, ")")
	for _, prefix := range symbolPrefixes {
		s = strings.TrimPrefix(s, prefix)
	}
	if s == "" {
		return "", "", false, false
	}
	for _, w := range []IconWeight{IconRegular, IconMedium} {
		suffix := "-" + string(w)
		if rest, found := strings.CutSuffix(s, suffix); found && iconNamePattern.MatchString(rest) {
			return rest, w, true, true
		}
	}
	if iconNamePattern.MatchString(s) {
		return s, IconRegular, false, true
	}
	return "", "", false, false
}

// SVG returns the artwork of one glyph weight, parsing it on first use.
//
// An unknown glyph is ErrUnknownIcon wrapped with the name it looked for; a
// name that is not a glyph at all is ErrBadIconName.
func (s *IconSet) SVG(glyph string, weight IconWeight) (*ui.SVG, error) {
	if !s.Valid() {
		return nil, errors.New("primitives: icon set has no filesystem")
	}
	if !iconNamePattern.MatchString(glyph) {
		return nil, fmt.Errorf("%w: %q", ErrBadIconName, glyph)
	}
	if weight != IconRegular && weight != IconMedium {
		return nil, fmt.Errorf("%w: weight %q", ErrBadIconName, weight)
	}
	name := glyph + "-" + string(weight) + IconFileSuffix
	s.mu.Lock()
	defer s.mu.Unlock()
	if svg, ok := s.cache[name]; ok {
		return svg, nil
	}
	path := name
	if s.dir != "" {
		path = s.dir + "/" + name
	}
	data, err := fs.ReadFile(s.fsys, path)
	if err != nil {
		return nil, fmt.Errorf("%w: %s (%v)", ErrUnknownIcon, symbolID(glyph, weight), err)
	}
	svg, err := ui.ParseSVG(data)
	if err != nil {
		return nil, fmt.Errorf("primitives: parse %s: %w", path, err)
	}
	s.cache[name] = svg
	return svg, nil
}

// Resolve returns the artwork a `<use href>` names, as an IR svgUse node
// carries it.
func (s *IconSet) Resolve(use string) (*ui.SVG, error) {
	glyph, weight, ok := SplitSymbolID(use)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrBadIconName, use)
	}
	return s.SVG(glyph, weight)
}

// Names lists the glyphs and weights this set holds, as `<glyph>-<weight>`
// keys, sorted. It reads the directory, so it is meant for tests and reports
// rather than for rendering a frame.
func (s *IconSet) Names() ([]string, error) {
	if !s.Valid() {
		return nil, errors.New("primitives: icon set has no filesystem")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.names != nil {
		return append([]string(nil), s.names...), nil
	}
	entries, err := fs.ReadDir(s.fsys, s.dir)
	if err != nil {
		return nil, fmt.Errorf("primitives: read icon directory %q: %w", s.dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name, ok := strings.CutSuffix(entry.Name(), IconFileSuffix)
		if !ok {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	s.names = names
	return append([]string(nil), names...), nil
}
