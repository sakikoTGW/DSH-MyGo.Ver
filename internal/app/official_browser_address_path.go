package app

import (
	"net/url"
	"strings"
)

// browserPanelHTTPSeparators follows WHATWG special-URL authority and path
// separators. Query and fragment bytes remain outside this transformation.
func browserPanelHTTPSeparators(value string) string {
	colon := strings.IndexByte(value, ':')
	if colon < 0 {
		return value
	}
	scheme := strings.ToLower(value[:colon])
	if scheme != "http" && scheme != "https" {
		return value
	}
	end := len(value)
	if suffix := strings.IndexAny(value[colon+1:], "?#"); suffix >= 0 {
		end = colon + 1 + suffix
	}
	body := strings.ReplaceAll(value[colon+1:end], `\`, "/")
	return scheme + "://" + strings.TrimLeft(body, "/") + value[end:]
}

// browserPanelNormalizePath removes only complete dot segments in the escaped
// HTTP(S) path. Empty segments and other escapes retain their original spelling.
func browserPanelNormalizePath(target *url.URL) bool {
	if target.Scheme != "http" && target.Scheme != "https" {
		return true
	}
	path := target.EscapedPath()
	if path == "" {
		return true
	}
	segments := strings.Split(path, "/")
	kept := make([]string, 1, len(segments))
	for i, segment := range segments[1:] {
		last := i == len(segments)-2
		switch strings.ToLower(segment) {
		case ".", "%2e":
			if last {
				kept = append(kept, "")
			}
		case "..", ".%2e", "%2e.", "%2e%2e":
			if len(kept) > 1 {
				kept = kept[:len(kept)-1]
			}
			if last {
				kept = append(kept, "")
			}
		default:
			kept = append(kept, segment)
		}
	}
	normalized := strings.Join(kept, "/")
	if normalized == path {
		return true
	}
	decoded, err := url.PathUnescape(normalized)
	if err != nil {
		return false
	}
	target.Path, target.RawPath = decoded, normalized
	return true
}
