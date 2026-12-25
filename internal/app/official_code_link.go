package app

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// codeFilePathPattern is a code span that names a file: a path with a slash, or
// a file with an explicit line. A bare identifier or a command never matches.
var codeFilePathPattern = regexp.MustCompile(`^([^\s:]+\.[a-zA-Z0-9]{1,8})(?::(\d+))?$`)

// codeFilePath reads the file and line a code span names, for the chat's code
// links (`src/app.go:12`), the official CodeLink (markdown/view.go:79-85).
func codeFilePath(code string) (path string, line int, ok bool) {
	match := codeFilePathPattern.FindStringSubmatch(strings.TrimSpace(code))
	if match == nil {
		return "", 0, false
	}
	path = match[1]
	withLine := match[2] != ""
	if !withLine && !strings.ContainsAny(path, `/\`) {
		return "", 0, false
	}
	if match[2] != "" {
		line, _ = strconv.Atoi(match[2])
	}
	return path, line, true
}

// codeFileLink is the destination a code span's link carries; the markdown
// callback decodes it back into a path.
func codeFileLink(path string, line int) string {
	return "dsh-file:" + url.PathEscape(path) + "#" + strconv.Itoa(line)
}

// parseCodeFileLink decodes a code span's destination.
func parseCodeFileLink(dest string) (path string, line int, ok bool) {
	rest, found := strings.CutPrefix(dest, "dsh-file:")
	if !found {
		return "", 0, false
	}
	escaped, linePart, _ := strings.Cut(rest, "#")
	decoded, err := url.PathUnescape(escaped)
	if err != nil {
		return "", 0, false
	}
	if linePart != "" {
		line, _ = strconv.Atoi(linePart)
	}
	return decoded, line, true
}
