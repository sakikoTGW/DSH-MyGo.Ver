package genui

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type basicsFileTarget struct {
	path string
	line int64
}

var basicsFileScheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z\d+.-]*:`)
var basicsFileDrive = regexp.MustCompile(`^[a-zA-Z]:[\\/]`)
var basicsFileLine = regexp.MustCompile(`^L([1-9]\d*)(?:-L([1-9]\d*))?$`)
var basicsMailto = regexp.MustCompile(`(?i)^mailto:[^@\s]+@[^@\s]+$`)

// JavaScript String.length counts UTF-16 code units, including both units of
// an astral code point. Avoid allocating an encoded copy for the 2048 limit.
func basicsLinkTooLong(source string) bool {
	units := 0
	for _, r := range source {
		units++
		if r > 0xffff {
			units++
		}
		if units > 2048 {
			return true
		}
	}
	return false
}

func basicsInlineExternal(href string) bool {
	if basicsLinkTooLong(href) {
		return false
	}
	lower := strings.ToLower(href)
	return strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || basicsMailto.MatchString(href)
}

// Match the upstream file-link decoder, including relative paths and #L ranges.
// int64 preserves every JavaScript safe integer on both native and wasm32.
func basicsParseFileLink(href string) (basicsFileTarget, bool) {
	href = strings.TrimSpace(href)
	if basicsLinkTooLong(href) {
		return basicsFileTarget{}, false
	}
	dest, fragment, hasHash := strings.Cut(href, "#")
	if strings.Contains(dest, "?") {
		return basicsFileTarget{}, false
	}
	path, err := url.PathUnescape(dest)
	if err != nil || !utf8.ValidString(path) || path == "" {
		return basicsFileTarget{}, false
	}
	for _, r := range path {
		if r < 32 || r == 127 {
			return basicsFileTarget{}, false
		}
	}
	if len(path) >= 2 && (path[0] == '/' || path[0] == '\\') && (path[1] == '/' || path[1] == '\\') {
		return basicsFileTarget{}, false
	}
	if basicsFileScheme.MatchString(path) && !basicsFileDrive.MatchString(path) {
		return basicsFileTarget{}, false
	}
	target := basicsFileTarget{path: path}
	if !hasHash {
		return target, true
	}
	m := basicsFileLine.FindStringSubmatch(fragment)
	if m == nil {
		return basicsFileTarget{}, false
	}
	line, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || line > 9007199254740991 {
		return basicsFileTarget{}, false
	}
	if m[2] != "" {
		end, e := strconv.ParseInt(m[2], 10, 64)
		if e != nil || end < line || end > 9007199254740991 {
			return basicsFileTarget{}, false
		}
	}
	target.line = line
	return target, true
}
func basicsInlineFile(href string) bool { _, ok := basicsParseFileLink(href); return ok }
