package sidebarfiles

// Ignore files, as the Host's search reads them.
//
// The official search runs ripgrep with its native ignore rules and passes
// `--no-ignore` only when the pane's `respectGitignore` preference is off
// (.research/upstream/dsh-full/packages/api/workspace-files/src/search.ts:77-88,
// types.ts:144-150): nested and parent `.gitignore` files, the root
// `.git/info/exclude`, global Git excludes, and `.ignore`, with case-sensitive
// matching because the service does not read `core.ignorecase` (types.ts:148).
// The Client only sends the preference and draws the matches
// (ui-sidebar-files/src/client/face.ts:520,532, search-workspace.ts:1-7).
//
// This file is the local equivalent for the patterns the walk can read itself:
// a `.gitignore` file's comments, blank lines, `!` negations, trailing `/`
// directory rules, leading `/` anchoring, `*`/`?`/`[...]`/`**` wildcards, the
// root `.git/info/exclude`, and the higher-priority `.ignore` chain. Remaining
// limits are stated in `localWorkspaceSearch` (official_files_page.go).

import (
	"os"
	"path/filepath"
	"strings"
)

// IgnoreRule is one pattern line of an ignore file (gitignore(5), "PATTERN
// FORMAT").
type IgnoreRule struct {
	// Pattern is the line without its `!` negation mark, its trailing `/`
	// directory mark, and its leading `/` anchor.
	Pattern string
	// Negate says the line starts with `!`: a matching path is not ignored by
	// this rule, overriding the rules before it.
	Negate bool
	// DirOnly says the line ends with `/`: only a directory matches.
	DirOnly bool
	// Anchored says the pattern carries a `/` at its start or inside it, so it
	// matches from the ignore file's own directory rather than at any depth.
	Anchored bool
}

// IgnoreFile is one ignore file's rules and the directory they apply under.
type IgnoreFile struct {
	// Base is the workspace-relative `/`-joined directory holding the file; the
	// empty string is the workspace root.
	Base string
	// Rules are the file's rules in file order, the last match deciding.
	Rules []IgnoreRule
}

// ParseIgnoreFile parses one ignore file's text as the rules of the directory
// base, which is workspace-relative and `/`-joined (gitignore(5)).
//
// A line starting with `#` is a comment, and `\#` starts a pattern with a hash;
// blank lines are skipped; trailing spaces are dropped unless a backslash
// escapes them; `!` negates; a trailing `/` makes the rule directory-only; a
// leading or inner `/` anchors it to base.
func ParseIgnoreFile(base string, data []byte) IgnoreFile {
	file := IgnoreFile{Base: base}
	text := strings.TrimPrefix(string(data), "\ufeff")
	for _, line := range strings.Split(text, "\n") {
		if rule, ok := parseIgnoreLine(line); ok {
			file.Rules = append(file.Rules, rule)
		}
	}
	return file
}

// parseIgnoreLine parses one ignore file line, reporting false for a comment,
// a blank line, or a line whose pattern is empty.
func parseIgnoreLine(line string) (IgnoreRule, bool) {
	line = strings.TrimSuffix(line, "\r")
	if line == "" || line[0] == '#' {
		return IgnoreRule{}, false
	}
	rule := IgnoreRule{}
	switch {
	case line[0] == '!':
		rule.Negate = true
		line = line[1:]
	case strings.HasPrefix(line, `\!`), strings.HasPrefix(line, `\#`):
		// An escaped mark is the pattern's first character, not a comment or a
		// negation.
		line = line[1:]
	}
	line = trimIgnoreSpaces(line)
	if line == "" {
		return IgnoreRule{}, false
	}
	if trimmed, ok := strings.CutSuffix(line, "/"); ok {
		rule.DirOnly = true
		line = trimmed
	}
	if trimmed, ok := strings.CutPrefix(line, "/"); ok {
		rule.Anchored = true
		line = trimmed
	} else if strings.Contains(line, "/") {
		rule.Anchored = true
	}
	if line == "" {
		return IgnoreRule{}, false
	}
	rule.Pattern = line
	return rule, true
}

// trimIgnoreSpaces drops a line's trailing spaces unless a backslash escapes
// them, which makes the space part of the pattern (gitignore(5)).
func trimIgnoreSpaces(line string) string {
	for len(line) > 0 && line[len(line)-1] == ' ' {
		escaped := 0
		for i := len(line) - 2; i >= 0 && line[i] == '\\'; i-- {
			escaped++
		}
		if escaped%2 == 1 {
			return line
		}
		line = line[:len(line)-1]
	}
	return line
}

// matches reports whether the rule, declared in base, matches the
// workspace-relative `/`-joined path.
func (r IgnoreRule) matches(base, path string, isDir bool) bool {
	relative := path
	if base != "" {
		trimmed, ok := strings.CutPrefix(path, base+"/")
		if !ok {
			return false
		}
		relative = trimmed
	}
	if relative == "" {
		return false
	}
	if r.DirOnly && !isDir {
		return false
	}
	if r.Anchored {
		return matchIgnoreGlob(r.Pattern, relative)
	}
	// A pattern without a `/` matches an entry's own name at any depth below
	// the ignore file's directory (gitignore(5)).
	return matchIgnoreGlob(r.Pattern, relative[strings.LastIndexByte(relative, '/')+1:])
}

// matchIgnoreGlob reports whether a `/`-joined name matches a `/`-joined
// pattern, where `**` spans directory separators and other wildcards do not.
func matchIgnoreGlob(pattern, name string) bool {
	// Most repository rules are literal paths or simple extension globs.
	// Neither needs segment slices or rune conversion.
	if !strings.ContainsAny(pattern, "*?[\\") {
		return pattern == name
	}
	if strings.HasPrefix(pattern, "*") && !strings.ContainsAny(pattern[1:], "*?[\\/") {
		return !strings.Contains(name, "/") && strings.HasSuffix(name, pattern[1:])
	}
	return matchIgnorePath(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

// matchIgnorePath matches path segments against pattern segments.
func matchIgnorePath(pattern, name []string) bool {
	for len(pattern) > 0 {
		if pattern[0] == "**" {
			if len(pattern) == 1 {
				// A trailing `/**` matches everything inside the directory, not
				// the directory itself (gitignore(5)).
				return len(name) > 0
			}
			for i := 0; i <= len(name); i++ {
				if matchIgnorePath(pattern[1:], name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 || !matchIgnoreSegment(pattern[0], name[0]) {
			return false
		}
		pattern, name = pattern[1:], name[1:]
	}
	return len(name) == 0
}

// matchIgnoreSegment matches one path segment against one pattern segment:
// `*` takes any run, `?` one character, `[...]` a character class, and a
// backslash makes the character after it literal (gitignore(5), wildmatch).
func matchIgnoreSegment(pattern, name string) bool {
	return matchSegmentRunes([]rune(pattern), []rune(name))
}

// matchSegmentRunes matches runes so a multi-byte name counts one character
// per `?` and per class membership.
func matchSegmentRunes(pattern, name []rune) bool {
	for len(pattern) > 0 {
		switch pattern[0] {
		case '*':
			for len(pattern) > 1 && pattern[1] == '*' {
				pattern = pattern[1:]
			}
			if len(pattern) == 1 {
				return true
			}
			for i := 0; i <= len(name); i++ {
				if matchSegmentRunes(pattern[1:], name[i:]) {
					return true
				}
			}
			return false
		case '?':
			if len(name) == 0 {
				return false
			}
			pattern, name = pattern[1:], name[1:]
		case '[':
			if len(name) == 0 {
				return false
			}
			end, closed, matched := matchRuneClass(pattern, name[0])
			if !closed {
				// A class without its closing bracket is a literal `[`.
				if name[0] != '[' {
					return false
				}
				pattern, name = pattern[1:], name[1:]
				continue
			}
			if !matched {
				return false
			}
			pattern, name = pattern[end:], name[1:]
		case '\\':
			if len(pattern) > 1 {
				if len(name) == 0 || name[0] != pattern[1] {
					return false
				}
				pattern, name = pattern[2:], name[1:]
				continue
			}
			if len(name) == 0 || name[0] != '\\' {
				return false
			}
			pattern, name = pattern[1:], name[1:]
		default:
			if len(name) == 0 || name[0] != pattern[0] {
				return false
			}
			pattern, name = pattern[1:], name[1:]
		}
	}
	return len(name) == 0
}

// matchRuneClass matches one rune against the `[...]` class starting at
// pattern[0], returning the class's length, whether it closes, and whether it
// matches. `!` or `^` right after the bracket negates it, a `-` between two
// characters spans them, and a backslash makes the next character literal.
func matchRuneClass(pattern []rune, r rune) (end int, closed, matched bool) {
	i := 1
	negate := false
	if i < len(pattern) && (pattern[i] == '!' || pattern[i] == '^') {
		negate = true
		i++
	}
	// An unescaped `]` in the class's first place is a literal one.
	if i < len(pattern) && pattern[i] == ']' {
		if r == ']' {
			matched = true
		}
		i++
	}
	for i < len(pattern) {
		if pattern[i] == ']' {
			if negate {
				matched = !matched
			}
			return i + 1, true, matched
		}
		low, width := pattern[i], 1
		if low == '\\' && i+1 < len(pattern) {
			low, width = pattern[i+1], 2
		}
		i += width
		if i+1 < len(pattern) && pattern[i] == '-' && pattern[i+1] != ']' {
			high, highWidth := pattern[i+1], 1
			if high == '\\' && i+2 < len(pattern) {
				high, highWidth = pattern[i+2], 2
			}
			if r >= low && r <= high {
				matched = true
			}
			i += 1 + highWidth
			continue
		}
		if r == low {
			matched = true
		}
	}
	return 0, false, false
}

// IgnoreMatch records whether a path has no matching rule, an exclusion, or
// an explicit whitelist. A whitelist can override a lower-priority source.
type IgnoreMatch uint8

const (
	IgnoreMatchNone IgnoreMatch = iota
	IgnoreMatchIgnored
	IgnoreMatchWhitelisted
)

type ignoreSources uint8

const (
	ignoreGit ignoreSources = 1 << iota
	ignoreDot
	ignoreGlobal
)

type parentDotIgnore struct {
	prefix string
	file   IgnoreFile
}

// IgnoreMatcher reports which workspace paths the workspace's ignore files
// leave out. It reads each ignore file once, so one matcher serves one walk;
// a new walk takes a new matcher and sees edited ignore files.
type IgnoreMatcher struct {
	root               string
	sources            ignoreSources
	files              map[string]IgnoreFile
	gitExclude         IgnoreFile
	global             IgnoreFile
	parentDot          []parentDotIgnore
	prepared           bool
	base               string
	gitRules, dotRules []IgnoreFile
}

// NewIgnoreMatcher returns a matcher for Git ignore files below root and the
// complete .ignore ancestor chain. The .ignore chain overrides the Git chain.
func NewIgnoreMatcher(root string) *IgnoreMatcher {
	return newIgnoreMatcher(root, ignoreGit|ignoreDot)
}

// NewGitIgnoreMatcher returns a matcher for .gitignore files and the root's
// .git/info/exclude (the common directory's exclude for linked worktrees),
// without .ignore files.
func NewGitIgnoreMatcher(root string) *IgnoreMatcher {
	return newIgnoreMatcher(root, ignoreGit)
}

// NewDotIgnoreMatcher returns a matcher for .ignore files above and below root,
// independently of Git repository boundaries. root itself is not pruned.
func NewDotIgnoreMatcher(root string) *IgnoreMatcher {
	return newIgnoreMatcher(root, ignoreDot)
}

func newIgnoreMatcher(root string, sources ignoreSources) *IgnoreMatcher {
	m := &IgnoreMatcher{root: root, sources: sources, files: make(map[string]IgnoreFile, 4)}
	if sources&ignoreGit != 0 {
		m.gitExclude = m.readGitExclude()
	}
	if sources&ignoreDot != 0 {
		m.parentDot = m.readParentDotIgnores()
	}
	return m
}

func (m *IgnoreMatcher) readParentDotIgnores() []parentDotIgnore {
	root, err := filepath.Abs(m.root)
	if err != nil {
		return nil
	}
	var parents []parentDotIgnore
	for dir := filepath.Dir(root); dir != root; {
		if data, err := os.ReadFile(filepath.Join(dir, ".ignore")); err == nil {
			if prefix, err := filepath.Rel(dir, root); err == nil {
				parents = append(parents, parentDotIgnore{prefix: filepath.ToSlash(prefix), file: ParseIgnoreFile("", data)})
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return parents
}

// readGitExclude resolves the repository-wide exclude once for this walk.
// Pinned rg 15 reads a gitfile's commondir/info/exclude; it does not fall back
// to the gitdir's private info/exclude when commondir is absent or unreadable.
// The rules remain based at the worktree root, not their physical directory
// (.research/evidence/parity55/files/commondir-oracle.json).
func (m *IgnoreMatcher) readGitExclude() IgnoreFile {
	gitDir := filepath.Join(m.root, ".git")
	marker, err := os.Stat(gitDir)
	if err != nil {
		return IgnoreFile{}
	}
	if marker.Mode().IsRegular() {
		data, err := os.ReadFile(gitDir)
		if err != nil {
			return IgnoreFile{}
		}
		target, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
		if !ok || target == "" {
			return IgnoreFile{}
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(m.root, target)
		}
		common, err := os.ReadFile(filepath.Join(target, "commondir"))
		if err != nil {
			return IgnoreFile{}
		}
		gitDir = strings.TrimSpace(string(common))
		if gitDir == "" {
			return IgnoreFile{}
		}
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(target, gitDir)
		}
	} else if !marker.IsDir() {
		return IgnoreFile{}
	}
	data, err := os.ReadFile(filepath.Join(gitDir, "info", "exclude"))
	if err != nil {
		return IgnoreFile{}
	}
	return ParseIgnoreFile("", data)
}

// Ignored reports whether path, `/`-joined and relative to root, is excluded.
// Each ancestor's sources are combined before deciding whether its subtree is
// pruned. A rule below an excluded ancestor cannot restore the path.
func (m *IgnoreMatcher) Ignored(path string, isDir bool) bool {
	path = strings.TrimPrefix(strings.TrimPrefix(path, "./"), "/")
	if path == "" || path == "." {
		return false
	}
	segments := strings.Split(path, "/")
	for i := 1; i < len(segments); i++ {
		if m.Match(strings.Join(segments[:i], "/"), true) == IgnoreMatchIgnored {
			return true
		}
	}
	return m.Match(path, isDir) == IgnoreMatchIgnored
}

// Match returns the last matching decision for path, `/`-joined and relative
// to root. It does not prune ancestors: callers combining separate source
// matchers must combine their decisions before checking ancestor exclusions.
func (m *IgnoreMatcher) Match(path string, isDir bool) IgnoreMatch {
	path = strings.TrimPrefix(strings.TrimPrefix(path, "./"), "/")
	if path == "" || path == "." {
		return IgnoreMatchNone
	}
	match := IgnoreMatchNone
	apply := func(file IgnoreFile, relative string) {
		for _, rule := range file.Rules {
			if rule.matches(file.Base, relative, isDir) {
				match = IgnoreMatchIgnored
				if rule.Negate {
					match = IgnoreMatchWhitelisted
				}
			}
		}
	}
	git, dot := m.gitRules, m.dotRules
	if m.sources == ignoreGlobal {
		apply(m.global, path)
		return match
	}
	if !m.prepared || path[:strings.LastIndexByte(path, '/')+1] != m.base {
		git = m.filesFor(path, ignoreGlobal|ignoreGit)
		dot = m.filesFor(path, ignoreDot)
	}
	for _, file := range git {
		apply(file, path)
	}
	for i := len(m.parentDot) - 1; i >= 0; i-- {
		parent := m.parentDot[i]
		apply(parent.file, parent.prefix+"/"+path)
	}
	for _, file := range dot {
		apply(file, path)
	}
	return match
}

// PrepareDirectory shares a rule chain across siblings. A complete directory
// listing already tells us which rule files are absent. Avoid opening them.
// base is relative to the matcher's root, or empty for the root itself.
func (m *IgnoreMatcher) PrepareDirectory(base string, hasGitIgnore, hasDotIgnore bool) {
	if !hasGitIgnore && m.sources&ignoreGit != 0 {
		m.files[base+"\x00.gitignore"] = IgnoreFile{}
	}
	if !hasDotIgnore && m.sources&ignoreDot != 0 {
		m.files[base+"\x00.ignore"] = IgnoreFile{}
	}
	m.base = base
	if base != "" {
		m.base += "/"
	}
	m.gitRules = m.filesFor(m.base+".", ignoreGlobal|ignoreGit)
	m.dotRules = m.filesFor(m.base+".", ignoreDot)
	m.prepared = true
}

// filesFor returns the selected source files in shallowest-to-deepest order.
func (m *IgnoreMatcher) filesFor(path string, sources ignoreSources) []IgnoreFile {
	sources &= m.sources
	if sources == 0 {
		return nil
	}
	files := make([]IgnoreFile, 0, 4)
	segments := strings.Split(path, "/")
	if sources&ignoreGlobal != 0 {
		files = append(files, m.global)
	}
	if sources&ignoreGit != 0 {
		files = append(files, m.gitExclude)
	}
	for _, source := range []struct {
		kind ignoreSources
		name string
	}{{ignoreGit, ".gitignore"}, {ignoreDot, ".ignore"}} {
		if sources&source.kind == 0 {
			continue
		}
		files = append(files, m.read("", source.name))
		base := ""
		for _, segment := range segments[:len(segments)-1] {
			if base == "" {
				base = segment
			} else {
				base += "/" + segment
			}
			files = append(files, m.read(base, source.name))
		}
	}
	return files
}

// read returns one ignore file's rules, or an empty file when it does not
// exist or cannot be read; the answer is cached for the matcher's lifetime.
func (m *IgnoreMatcher) read(base, name string) IgnoreFile {
	key := base + "\x00" + name
	if file, cached := m.files[key]; cached {
		return file
	}
	file := IgnoreFile{Base: base}
	path := filepath.Join(m.root, filepath.FromSlash(base), name)
	if data, err := os.ReadFile(path); err == nil {
		file = ParseIgnoreFile(base, data)
	}
	m.files[key] = file
	return file
}
