package app

import (
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"dsh-mygo/internal/ui/artwork"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// Resolve the destination, never the visible label. This runs while laying
// out text, so existence checks belong to the file menu and open action.
func markdownFilePath(dest string) (string, bool) {
	path, _, ok := markdownFileLocation(dest)
	return path, ok
}

func markdownFileLocation(dest string) (string, int, bool) {
	path, line, code := parseCodeFileLink(dest)
	if !code {
		// Keep a Windows drive letter out of the URL scheme. URL.Path
		// decodes escapes once and leaves out queries and fragments.
		if filepath.IsAbs(dest) && strings.HasSuffix(filepath.VolumeName(dest), ":") && !strings.Contains(dest, "://") {
			dest = "/" + dest
		}
		u, err := url.Parse(dest)
		if err != nil || u.User != nil || (u.Scheme != "" && u.Scheme != "file") {
			return "", 0, false
		}
		if fragment, found := strings.CutPrefix(u.Fragment, "L"); found {
			if n, err := strconv.Atoi(fragment); err == nil && n > 0 {
				line = n
			}
		}
		path = u.Path
		if u.Opaque != "" {
			path, err = url.PathUnescape(u.Opaque)
			if err != nil {
				return "", 0, false
			}
		}
		if u.Host != "" {
			switch {
			case u.Scheme != "file":
				return "", 0, false
			case strings.EqualFold(u.Host, "localhost"):
			case len(u.Host) == 2 && u.Host[1] == ':':
				path = u.Host + path
			default:
				return "", 0, false
			}
		}
		if strings.HasPrefix(path, "/") && strings.HasSuffix(filepath.VolumeName(path[1:]), ":") {
			path = path[1:]
		}
	}
	path = filepath.FromSlash(path)
	volume := filepath.VolumeName(path)
	// Do not turn network, device, drive-relative or empty targets into
	// workspace files. Check after decoding, including for dsh-file: links.
	if path == "" || (volume != "" && (len(volume) != 2 || volume[1] != ':')) ||
		strings.ContainsAny(path[len(volume):], ":\x00\r\n") ||
		(!filepath.IsAbs(path) && !filepath.IsLocal(path)) {
		return "", 0, false
	}
	return filepath.Clean(path), line, true
}

func markdownFileIcon(dest string, size float32) (markdown.InlineObject, bool) {
	path, ok := markdownFilePath(dest)
	if !ok {
		return markdown.InlineObject{}, false
	}
	icon := artwork.FileTypeSVG(path)
	if icon == nil {
		return markdown.InlineObject{}, false
	}
	return markdown.InlineObject{
		Width: size * 1.25, Height: size * .85, Depth: size * .15,
		Draw: func(p *ui.Painter, r ui.Rect) {
			r.W = r.H
			p.SVG(icon, r, 0, ui.Color{})
		},
	}, true
}

func (a *desktop) markdownLinkTarget(c *ui.Context, link ui.Element, dest string) {
	if path, ok := markdownFilePath(dest); ok {
		a.mountFileActionMenu(c, link, fileActionSource{Path: path})
	}
}

func (a *desktop) openMarkdownLink(dest string) {
	if path, line, ok := markdownFileLocation(dest); ok {
		abs := a.resolveToolPath(path)
		if a.openRightbarFileNoContext(abs) {
			a.documentPreviewRevealLine(abs, line)
		} else {
			a.openFilePreview(abs)
		}
		return
	}
	if u, err := url.Parse(dest); err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "mailto") {
		if err := openExternalURL(dest); err != nil {
			a.notice = err.Error()
		}
	}
}
