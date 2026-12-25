package app

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"dsh-mygo/internal/features/conversation/secretmask"
	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

// A tool preview and the full-output inspector have different disclosure
// boundaries. Mask before cropping, including credentials crossing the cut.
// Shape only the bounded prefix and only when the mounted card changes.
type shelfToolText string

type shelfToolPreviewCache struct {
	raw     string
	safe    string
	visible shelfToolText
	font    ui.Font
	width   float32
	lines   int
}

func (a *desktop) shelfToolCache(body ui.Element, raw string) *shelfToolPreviewCache {
	if !a.shelfEnabled() {
		return nil
	}
	cache := ui.Local(body, "shelf-tool-preview", func() shelfToolPreviewCache { return shelfToolPreviewCache{} })
	if cache.raw != raw {
		*cache = shelfToolPreviewCache{raw: raw}
		if utf8.ValidString(raw) && !strings.ContainsRune(raw, 0) {
			cache.safe = secretmask.Mask(raw)
		}
	}
	return cache
}

func (a *desktop) shelfToolMasked(body ui.Element, raw string) shelfToolText {
	if cache := a.shelfToolCache(body, raw); cache != nil {
		return shelfToolText(cache.safe)
	}
	return ""
}

// Fold only after masking. In particular, the BEGIN marker of a private
// key can be inside the hidden middle and its body in the visible tail.
func (a *desktop) shelfReadToolAction(c *ui.Context, root ui.Element, tool *toolRecord, raw string, total, head, tail int) {
	cache := a.shelfToolCache(root, raw)
	if cache == nil || cache.safe == "" {
		return
	}
	shown := shelfToolText(cache.safe)
	if head < tail {
		if cache.lines != total {
			cache.lines, cache.visible = total, ""
			parts := strings.Split(cache.safe, "\n")
			if len(parts) == total && head >= 0 && tail <= total {
				cache.visible = shelfToolText(strings.Join(parts[:head], "\n") + "\n…\n" + strings.Join(parts[tail:], "\n"))
			}
		}
		shown = cache.visible
	}
	a.shelfToolAction(c, tool, shown)
}

func (a *desktop) shelfToolPreview(c *ui.Context, body ui.Element, raw string, fonts chatFontPreferences, lines int) shelfToolText {
	cache := a.shelfToolCache(body, raw)
	if cache == nil || cache.safe == "" {
		return ""
	}
	width := body.LayoutBounds().W
	font := ui.Font{Family: fonts.codeFamily, Size: fonts.codeSize}
	if cache.font != font || cache.width != width || cache.lines != lines {
		cache.font, cache.width, cache.lines = font, width, lines
		cache.visible = ""
		if width > 0 {
			cache.visible = shelfToolText(shelfToolPrefix(raw, cache.safe, font, width, lines))
		} else {
			c.Invalidate() // wait for the first layout, never fall back to raw
		}
	}
	return cache.visible
}

func shelfToolLines(s string, limit int) string {
	for i := range s {
		if s[i] == '\n' {
			limit--
			if limit == 0 {
				return strings.TrimSuffix(s[:i], "\r") + "…"
			}
		}
	}
	return s
}

func shelfToolPrefix(raw, safe string, font ui.Font, width float32, limit int) string {
	if limit <= 0 || width <= 0 {
		return ""
	}
	raw, safe = shelfToolLines(raw, limit), shelfToolLines(safe, limit)
	if utf8.RuneCountInString(raw) != utf8.RuneCountInString(safe) {
		return ""
	}
	if len(raw) < limit {
		return safe
	}
	// A single minified line can be megabytes long. Expand the shaped
	// prefix only until we have a full row beyond the visible preview.
	end := min(len(raw), shelfLongLine)
	for end < len(raw) && !utf8.RuneStart(raw[end]) {
		end++
	}
	lines := ui.ShapeText(raw[:end], font, width).Lines()
	for end < len(raw) && len(lines) <= limit {
		end = min(len(raw), end*2)
		for end < len(raw) && !utf8.RuneStart(raw[end]) {
			end++
		}
		lines = ui.ShapeText(raw[:end], font, width).Lines()
	}
	if len(lines) <= limit {
		return safe
	}
	// MaxLines can elide part of the last wrapped row. Keep complete rows
	// only. The shaper's offsets are UTF-16, credential masks preserve runes.
	stop := lines[limit-1].Start
	count, units := 0, 0
	for _, r := range raw {
		if units >= stop {
			break
		}
		units += utf16.RuneLen(r)
		count++
	}
	for i := range safe {
		if count == 0 {
			return strings.TrimRight(safe[:i], "\r\n") + "…"
		}
		count--
	}
	return ""
}

// The handle owns both gestures. The body stays selectable and command,
// file and inspector buttons keep their original click and drag behavior.
func (a *desktop) shelfToolAction(c *ui.Context, tool *toolRecord, shown shelfToolText) {
	if !a.shelfEnabled() || tool == nil || strings.TrimSpace(string(shown)) == "" {
		return
	}
	switch tool.Status {
	case "running", "preparing", "pending":
		return
	}
	m := transcriptMessage{Role: "tool", Tool: tool}
	if tool.CallID != "" {
		m.ID = toolRowID(tool.CallID)
	}
	b := shelfIcon(c, "layers-outline-regular", localizedText(c, "暂存工具输出", "Collect tool output"), false).
		Size(24, 24).TabStop(false).KeepFocus().
		Tooltip(localizedText(c, "点击暂存或拖走已显示的输出", "Click to collect or drag the displayed output"))
	a.shelfContentButton(c, b, shelf.Item{Kind: shelf.Text, Text: string(shown), Origin: a.shelfMessageOrigin(m)})
}
