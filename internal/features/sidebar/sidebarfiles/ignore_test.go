package sidebarfiles

import (
	"os"
	"path/filepath"
	"testing"
)

// ignoreOf applies a file's rules to one path the way a walk does: the last
// matching rule decides.
func ignoreOf(file IgnoreFile, path string, isDir bool) bool {
	ignored := false
	for _, rule := range file.Rules {
		if rule.matches(file.Base, path, isDir) {
			ignored = !rule.Negate
		}
	}
	return ignored
}

func TestParseIgnoreFileReadsTheCommonLines(t *testing.T) {
	cases := []struct {
		name string
		data string
		want []IgnoreRule
	}{
		{
			// A file of comments and blank lines yields no rule at all.
			name: "only comments",
			data: "# a comment\n\n   \n# another\r\n",
			want: nil,
		},
		{
			name: "plain names, directory rules and anchors",
			data: "*.log\nbuild/\n/root.txt\ndocs/*.md\n",
			want: []IgnoreRule{
				{Pattern: "*.log"},
				{Pattern: "build", DirOnly: true},
				{Pattern: "root.txt", Anchored: true},
				{Pattern: "docs/*.md", Anchored: true},
			},
		},
		{
			name: "negation",
			data: "!keep.log\n",
			want: []IgnoreRule{{Pattern: "keep.log", Negate: true}},
		},
		{
			name: "double stars",
			data: "**/temp\ncache/**\nsub/**/deep.txt\n",
			want: []IgnoreRule{
				{Pattern: "**/temp", Anchored: true},
				{Pattern: "cache/**", Anchored: true},
				{Pattern: "sub/**/deep.txt", Anchored: true},
			},
		},
		{
			name: "escaped marks are patterns",
			data: `\#hash.txt` + "\n" + `\!bang.txt` + "\n",
			want: []IgnoreRule{{Pattern: "#hash.txt"}, {Pattern: "!bang.txt"}},
		},
		{
			name: "a byte order mark and a trailing space",
			data: "\ufeffname.txt   \nescaped\\ \n",
			want: []IgnoreRule{{Pattern: "name.txt"}, {Pattern: `escaped\ `}},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := ParseIgnoreFile("", []byte(test.data)).Rules
			if len(got) != len(test.want) {
				t.Fatalf("rules = %+v, want %+v", got, test.want)
			}
			for i := range got {
				if got[i] != test.want[i] {
					t.Errorf("rule %d = %+v, want %+v", i, got[i], test.want[i])
				}
			}
		})
	}
}

func TestIgnoreRulesMatchTheOfficialSemantics(t *testing.T) {
	file := ParseIgnoreFile("", []byte(""+
		"*.log\n"+
		"!keep.log\n"+
		"build/\n"+
		"/root-only.txt\n"+
		"docs/*.md\n"+
		"**/temp\n"+
		"cache/**\n"+
		"sub/**/deep.txt\n"))
	cases := []struct {
		path  string
		isDir bool
		want  bool
	}{
		{"debug.log", false, true},
		{"sub/other.log", false, true},
		// A negation after the wildcard re-includes the name at any depth.
		{"keep.log", false, false},
		{"sub/keep.log", false, false},
		// A trailing `/` matches directories only.
		{"build", true, true},
		{"build", false, false},
		{"out/build", true, true},
		// A name rule without a slash reaches every depth.
		{"a/temp", true, true},
		{"temp", true, true},
		// A leading `/` anchors to the ignore file's own directory.
		{"root-only.txt", false, true},
		{"a/root-only.txt", false, false},
		// An inner `/` anchors the pattern too.
		{"docs/readme.md", false, true},
		{"a/docs/readme.md", false, false},
		// A trailing `/**` takes everything inside the directory, not it.
		{"cache/a/b.bin", false, true},
		{"cache", true, false},
		// `/**/` spans no directory as well as several.
		{"sub/deep.txt", false, true},
		{"sub/a/b/deep.txt", false, true},
		{"other/deep.txt", false, false},
		{"unrelated.txt", false, false},
	}
	for _, test := range cases {
		if got := ignoreOf(file, test.path, test.isDir); got != test.want {
			t.Errorf("%s (dir %v) ignored = %v, want %v", test.path, test.isDir, got, test.want)
		}
	}
}

// TestIgnoreGlobsMatchLikeWildmatch pins the wildcard forms a rule can use.
func TestIgnoreGlobsMatchLikeWildmatch(t *testing.T) {
	cases := []struct {
		pattern string
		name    string
		want    bool
	}{
		{"*.log", "a.log", true},
		{"*.log", "a.log.txt", false},
		// `*` stops at a separator; `**` does not.
		{"*", "a/b", false},
		{"**", "a/b", true},
		{"a/*/c", "a/b/c", true},
		{"a/*/c", "a/b/d/c", false},
		{"a/**/c", "a/c", true},
		{"a/**/c", "a/b/d/c", true},
		{"a/**", "a/b/c", true},
		{"a/**", "a", false},
		{"?.txt", "a.txt", true},
		{"?.txt", "ab.txt", false},
		{"[abc].txt", "b.txt", true},
		{"[!abc].txt", "d.txt", true},
		{"[!abc].txt", "a.txt", false},
		{"[a-c].txt", "c.txt", true},
		// A backslash makes the wildcard after it literal.
		{`\*.txt`, "*.txt", true},
		{`\*.txt`, "a.txt", false},
		// A multi-byte name counts one character per `?`.
		{"?.txt", "文.txt", true},
		// A class without its closing bracket is a literal `[`.
		{"[ab", "[ab", true},
		{"[a-", "[a-", true},
	}
	for _, test := range cases {
		if got := matchIgnoreGlob(test.pattern, test.name); got != test.want {
			t.Errorf("match %q against %q = %v, want %v", test.pattern, test.name, got, test.want)
		}
	}
}

// TestIgnoreMatcherReadsTheWorkspaceFiles covers the official ignore-file
// expectations of api/workspace-files/tests/search.spec.ts:113-143 with the
// local walk: nested files govern their own subtree, the root exclude file
// applies, and an ignored directory is never entered.
func TestIgnoreMatcherReadsTheWorkspaceFiles(t *testing.T) {
	root := t.TempDir()
	writeIgnoreFile(t, root, ".gitignore", "*.log\n!keep.log\nbuild/\n")
	writeIgnoreFile(t, root, ".git/info/exclude", "excluded.txt\n")
	writeIgnoreFile(t, root, "sub/.gitignore", "secret.txt\n!sub-keep.log\n")
	matcher := NewIgnoreMatcher(root)
	cases := []struct {
		path  string
		isDir bool
		want  bool
	}{
		{"debug.log", false, true},
		{"keep.log", false, false},
		{"secret.txt", false, false},
		{"excluded.txt", false, true},
		// The nested file governs its own subtree, negation included.
		{"sub/secret.txt", false, true},
		{"sub/sub-keep.log", false, false},
		{"sub/other.log", false, true},
		{"other/secret.txt", false, false},
		// `build/` is a directory rule: a file named build stays.
		{"tools/build", false, false},
		{"out/build", true, true},
		// A negation below an ignored directory re-includes nothing, because
		// the walk never enters it (gitignore(5)).
		{"out/build/target.txt", false, true},
	}
	for _, test := range cases {
		if got := matcher.Ignored(test.path, test.isDir); got != test.want {
			t.Errorf("%s (dir %v) ignored = %v, want %v", test.path, test.isDir, got, test.want)
		}
	}
	if matcher.Ignored("", true) || matcher.Ignored(".", true) {
		t.Error("the workspace root is ignored")
	}
}

// One search keeps the rules it has read; a new search sees edited ignore files.
func TestIgnoreMatcherReadsEachFileOnce(t *testing.T) {
	root := t.TempDir()
	writeIgnoreFile(t, root, ".gitignore", "*.log\n")
	writeIgnoreFile(t, root, "sub/.gitignore", "secret.txt\n")
	matcher := NewIgnoreMatcher(root)
	paths := []string{"a.log", "sub/secret.txt"}
	for _, path := range paths {
		if !matcher.Ignored(path, false) {
			t.Fatalf("initial matcher did not read the rule for %q", path)
		}
	}
	writeIgnoreFile(t, root, ".gitignore", "!*.log\n")
	writeIgnoreFile(t, root, "sub/.gitignore", "!secret.txt\n")
	for _, path := range paths {
		if !matcher.Ignored(path, false) {
			t.Errorf("same matcher did not retain the previously read rule for %q", path)
		}
	}
	fresh := NewIgnoreMatcher(root)
	for _, path := range paths {
		if fresh.Ignored(path, false) {
			t.Errorf("new matcher did not read the edited rule for %q", path)
		}
	}
}

// TestIgnoreMatcherWithoutFiles ignores nothing: an empty workspace has no
// rules, not a default exclusion list.
func TestIgnoreMatcherWithoutFiles(t *testing.T) {
	matcher := NewIgnoreMatcher(t.TempDir())
	for _, path := range []string{"a.log", "node_modules/x.js", "build/out.bin"} {
		if matcher.Ignored(path, false) {
			t.Errorf("%s is ignored without an ignore file", path)
		}
	}
}

// writeIgnoreFile writes one ignore file under root, creating its directories.
func writeIgnoreFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("creating %s: %v", name, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", name, err)
	}
}
