package primitives

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/egoist/mygo/ui"
)

// artworkFile is the official artwork the extractor reads.
const artworkFile = "../../../../.research/upstream/dsh-full/packages/client/ui-primitives/src/icons/artwork.ts"

// assetDir is the exported icon directory, relative to this package.
func assetDir() string { return "assets/official" }

// officialIconSet opens the exported artwork through an fs.FS rooted at the
// repository, the way package main hands its embed in.
func officialIconSet(t *testing.T) *IconSet {
	t.Helper()
	return NewIconSet(os.DirFS("../../../.."), assetDir())
}

// artworkGlyphs reads the glyph keys out of ICON_ARTWORK, so the test never
// carries a second copy of the list that could drift.
func artworkGlyphs(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.FromSlash(artworkFile))
	if err != nil {
		t.Fatalf("read official artwork: %v", err)
	}
	re := regexp.MustCompile(`(?m)^  '([a-z0-9-]+)': \{`)
	matches := re.FindAllStringSubmatch(string(data), -1)
	if len(matches) < 50 {
		t.Fatalf("artwork.ts has %d glyph entries, want the full ICON_ARTWORK set", len(matches))
	}
	glyphs := make([]string, 0, len(matches))
	for _, m := range matches {
		glyphs = append(glyphs, m[1])
	}
	return glyphs
}

// TestEveryOfficialGlyphHasBothWeights is the icon coverage gate: every
// ICON_ARTWORK key resolves at the regular and medium weight, and the file it
// resolves to parses.
func TestEveryOfficialGlyphHasBothWeights(t *testing.T) {
	set := officialIconSet(t)
	glyphs := artworkGlyphs(t)
	regular, medium := 0, 0
	for _, glyph := range glyphs {
		for _, weight := range []IconWeight{IconRegular, IconMedium} {
			svg, err := set.SVG(glyph, weight)
			if err != nil {
				t.Errorf("SVG(%q, %q): %v", glyph, weight, err)
				continue
			}
			w, h := svg.Size()
			if w <= 0 || h <= 0 {
				t.Errorf("%s-%s has no size: %v×%v", glyph, weight, w, h)
			}
			if weight == IconRegular {
				regular++
			} else {
				medium++
			}
		}
	}
	if regular != len(glyphs) || medium != len(glyphs) {
		t.Errorf("resolved %d regular and %d medium of %d glyphs", regular, medium, len(glyphs))
	}
	t.Logf("resolved %d glyphs at both weights (%d files)", len(glyphs), regular+medium)
}

// TestEveryExportedAssetParses guards the host's startup: package main embeds
// assets/official and parses every file, panicking on the first bad one, so an
// extraction mistake would take the application down rather than one icon. It
// reads the files directly, not through IconSet, because the directory also
// holds hand-picked release assets that are not glyph-weight pairs.
func TestEveryExportedAssetParses(t *testing.T) {
	dir := filepath.Join("../../../..", filepath.FromSlash(assetDir()))
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	parsed := 0
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != IconFileSuffix {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Errorf("%s: %v", entry.Name(), err)
			continue
		}
		svg, err := ui.ParseSVG(data)
		if err != nil {
			t.Errorf("%s does not parse: %v", entry.Name(), err)
			continue
		}
		if w, h := svg.Size(); w <= 0 || h <= 0 {
			t.Errorf("%s has no size: %v×%v", entry.Name(), w, h)
		}
		parsed++
	}
	if parsed < 260 {
		t.Fatalf("parsed %d icon files, want the exported artwork set", parsed)
	}
	t.Logf("parsed %d exported icon files", parsed)
}

// TestEveryArtworkSymbolResolvesFromUse checks the form an IR svgUse node
// carries: the sprite symbol id, with or without its `#`, and with either
// prefix.
func TestEveryArtworkSymbolResolvesFromUse(t *testing.T) {
	set := officialIconSet(t)
	for _, glyph := range artworkGlyphs(t) {
		for _, weight := range []IconWeight{IconRegular, IconMedium} {
			for _, use := range []string{
				"#" + symbolID(glyph, weight),
				symbolID(glyph, weight),
				"#dsh-icon-" + glyph + "-" + string(weight),
				"url(#" + symbolID(glyph, weight) + ")",
			} {
				if _, err := set.Resolve(use); err != nil {
					t.Errorf("Resolve(%q): %v", use, err)
				}
			}
		}
	}
}

// TestUnknownIconIsAnError is the negative case: a name with no artwork fails
// with ErrUnknownIcon instead of rendering nothing.
func TestUnknownIconIsAnError(t *testing.T) {
	set := officialIconSet(t)
	if _, err := set.Resolve("#dsh-icon-no-such-glyph-regular"); !errors.Is(err, ErrUnknownIcon) {
		t.Errorf("unknown glyph: %v, want ErrUnknownIcon", err)
	}
	if _, err := set.SVG("no-such-glyph", IconMedium); !errors.Is(err, ErrUnknownIcon) {
		t.Errorf("unknown glyph weight: %v, want ErrUnknownIcon", err)
	}
}

// TestBadIconNameIsRejected keeps a hostile IR node inside the icon directory.
func TestBadIconNameIsRejected(t *testing.T) {
	set := officialIconSet(t)
	for _, name := range []string{"", "../secret", "a/b", "Plus-Outline", "plus outline", "-plus"} {
		if _, err := set.SVG(name, IconRegular); !errors.Is(err, ErrBadIconName) {
			t.Errorf("SVG(%q): %v, want ErrBadIconName", name, err)
		}
		if _, err := set.Resolve(name); err == nil {
			t.Errorf("Resolve(%q) succeeded", name)
		}
	}
	if _, err := set.SVG("plus-outline", IconWeight("heavy")); !errors.Is(err, ErrBadIconName) {
		t.Errorf("unknown weight: %v, want ErrBadIconName", err)
	}
}

// TestSplitSymbolID pins the accepted spellings of a use target.
func TestSplitSymbolID(t *testing.T) {
	cases := []struct {
		use    string
		glyph  string
		weight IconWeight
		ok     bool
	}{
		{"#dsw-icon-plus-outline-regular", "plus-outline", IconRegular, true},
		{"dsh-icon-plus-outline-medium", "plus-outline", IconMedium, true},
		{"url(#dsw-icon-check-outline-regular)", "check-outline", IconRegular, true},
		{"check-outline", "check-outline", IconRegular, true},
		{"pin-fill", "pin-fill", IconRegular, true},
		{"", "", "", false},
		{"#", "", "", false},
		{"Plus-Outline", "", "", false},
		{"dsw-icon-plus_outline-medium", "", "", false},
	}
	for _, c := range cases {
		glyph, weight, ok := SplitSymbolID(c.use)
		if ok != c.ok || glyph != c.glyph || weight != c.weight {
			t.Errorf("SplitSymbolID(%q) = %q, %q, %v; want %q, %q, %v",
				c.use, glyph, weight, ok, c.glyph, c.weight, c.ok)
		}
	}
}

// TestIconSetCachesParses keeps the per-frame cost to a map lookup.
func TestIconSetCachesParses(t *testing.T) {
	set := officialIconSet(t)
	first, err := set.SVG("plus-outline", IconRegular)
	if err != nil {
		t.Fatal(err)
	}
	second, err := set.SVG("plus-outline", IconRegular)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Error("second lookup parsed the file again")
	}
}

// TestIconRendersParsedArtwork checks the Icon primitive returns an element
// showing the glyph, and that a missing one fails rather than rendering blank.
func TestIconRendersParsedArtwork(t *testing.T) {
	set := officialIconSet(t)
	pal := DarkPalette()
	view := ui.NewTester(func(c *ui.Context) {
		el, err := Icon(c, set, IconProps{Glyph: "plus-outline", Size: 16, Label: "Add"})
		if err != nil {
			t.Fatalf("Icon: %v", err)
		}
		_ = el
		if _, err := Icon(c, set, IconProps{Glyph: "no-such-glyph"}); !errors.Is(err, ErrUnknownIcon) {
			t.Errorf("unknown Icon glyph: %v, want ErrUnknownIcon", err)
		}
		IconPlaceholder(c, pal, 16)
	}, 120, 60)
	if _, ok := view.Access("Add"); !ok {
		t.Error("the icon with a Label is not named for assistive technology")
	}
}
