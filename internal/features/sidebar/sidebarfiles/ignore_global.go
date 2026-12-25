package sidebarfiles

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// NewGlobalGitIgnoreMatcher reads the pinned rg15 global Git ignore source once,
// with anchored patterns based at the search root. home and configHome belong to
// the search process; an empty configHome defaults to home/.config. The caller
// applies this matcher only inside a Git repository and before repository rules.
func NewGlobalGitIgnoreMatcher(root, home, configHome string) *IgnoreMatcher {
	matcher := newIgnoreMatcher(root, ignoreGlobal)
	path := globalGitExcludePath(root, home, configHome)
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			matcher.global = ParseIgnoreFile("", data)
		}
	}
	return matcher
}

// globalGitExcludePath follows ignore/src/gitignore.rs at rg 3a612f88b8:
// home configuration wins, then XDG configuration, then the XDG default ignore.
// A selected path does not fall through when its ignore file cannot be read.
func globalGitExcludePath(root, home, configHome string) string {
	resolve := func(path string) string {
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		return path
	}
	if home != "" {
		home = resolve(home)
	}
	if configHome == "" && home != "" {
		configHome = filepath.Join(home, ".config")
	}
	if configHome != "" {
		configHome = resolve(configHome)
	}
	var configs []string
	if home != "" {
		configs = append(configs, filepath.Join(home, ".gitconfig"))
	}
	if configHome != "" {
		configs = append(configs, filepath.Join(configHome, "git", "config"))
	}
	for _, config := range configs {
		data, err := os.ReadFile(config)
		if err != nil {
			continue
		}
		if path := parseGlobalGitExclude(data, home); path != "" {
			return resolve(filepath.FromSlash(path))
		}
	}
	if configHome == "" {
		return ""
	}
	return filepath.Join(configHome, "git", "ignore")
}

// Pinned rg uses an ASCII, case-insensitive regex rather than Git's INI parser.
// It takes the first key regardless of section, without includes or whitespace
// inside the captured path. Explicit ASCII classes also retain vertical tabs.
var globalGitExcludeSetting = regexp.MustCompile(`(?m)^[\t\n\v\f\r ]*excludesfile[\t\n\v\f\r ]*=[\t\n\v\f\r ]*"?[\t\n\v\f\r ]*([^\t\n\v\f\r ]+?)[\t\n\v\f\r ]*"?[\t\n\v\f\r ]*$`)

func parseGlobalGitExclude(data []byte, home string) string {
	folded := append([]byte(nil), data...)
	for i, b := range folded {
		if b >= 'A' && b <= 'Z' {
			folded[i] = b + ('a' - 'A')
		}
	}
	match := globalGitExcludeSetting.FindSubmatchIndex(folded)
	if match == nil {
		return ""
	}
	path := data[match[2]:match[3]]
	if !utf8.Valid(path) {
		return ""
	}
	if home == "" {
		return string(path)
	}
	return strings.ReplaceAll(string(path), "~", home)
}
