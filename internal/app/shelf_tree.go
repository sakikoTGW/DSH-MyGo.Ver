package app

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The navigator supplies absolute keys, the compact tree supplies relative
// ones. Keep this check lexical: a painted row must never probe a network path
// or stat every entry on each frame. The regular menu checks availability.
func shelfTreePath(root, path string) string {
	if !filepath.IsAbs(root) || path == "" {
		return ""
	}
	for _, raw := range []string{root, path} {
		volume := filepath.VolumeName(raw)
		if volume != "" && (len(volume) != 2 || volume[1] != ':') {
			return "" // UNC share or device namespace
		}
		slash := strings.ReplaceAll(raw, `\`, "/")
		if strings.Contains(slash, "//") || strings.ContainsAny(raw[len(volume):], ":\x00\r\n") {
			return ""
		}
		if strings.Contains(slash, "..") && strings.Contains("/"+slash+"/", "/../") {
			return ""
		}
	}
	path = filepath.FromSlash(path)
	if !filepath.IsAbs(path) {
		if !filepath.IsLocal(path) {
			return ""
		}
		return filepath.Join(root, path)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.Clean(path)
}

func (a *desktop) mountShelfTreeEntry(c *ui.Context, target ui.Element, session, path string, directory bool) {
	root := a.project.Path
	if local := shelfTreePath(root, path); local != "" {
		a.mountFileActionMenu(c, target, fileActionSource{
			Path: local, DirectoryTarget: directory, SessionID: session, ProjectPath: root,
		})
	}
}
