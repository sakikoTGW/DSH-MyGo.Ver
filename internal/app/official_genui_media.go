package app

import (
	"net/url"
	"path/filepath"
	"strings"
)

// The native DSH host runs on this desktop. Its authenticated /api/file URLs
// name the same local files, so native image/media decoders read those paths
// directly instead of making an unauthenticated HTTP request to that route.
func resolveGenuiMedia(project, source string) string {
	source = strings.TrimSpace(source)
	if source == "" {
		return ""
	}
	if filepath.VolumeName(source) != "" && filepath.IsAbs(source) {
		return filepath.Clean(source)
	}
	parsed, err := url.Parse(source)
	if err != nil {
		return source
	}
	switch {
	case parsed.Path == "/api/file" && parsed.Query().Get("path") != "":
		source = parsed.Query().Get("path")
	case strings.EqualFold(parsed.Scheme, "file"):
		source = parsed.Path
		if parsed.Host != "" && !strings.EqualFold(parsed.Host, "localhost") {
			source = "//" + parsed.Host + source
		}
		if len(source) >= 3 && source[0] == '/' && source[2] == ':' {
			source = source[1:]
		}
	case parsed.Scheme != "" || parsed.Host != "":
		return source
	default:
		source = parsed.Path
	}
	if source == "" {
		return ""
	}
	if filepath.IsAbs(source) || project == "" {
		return filepath.Clean(filepath.FromSlash(source))
	}
	return filepath.Join(project, filepath.FromSlash(source))
}
