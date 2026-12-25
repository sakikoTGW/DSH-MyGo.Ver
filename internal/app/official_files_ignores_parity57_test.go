package app

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"dsh-mygo/internal/features/sidebar/sidebarfiles"
)

type filesIgnoreCaseParity57 struct {
	name         string
	files        map[string]string
	want         []string
	repository   string
	noIgnore     bool
	hidden       bool
	unsetXDG     bool
	runtimeWorld bool
}

// Expected paths come from the fixed rg15 observations in
// .research/evidence/parity57/files/ignore-oracle.json. These tests use the
// existing fallback with real filesystem fixtures; they do not emulate a resolver.
func TestFilesGlobalIgnoreFallbackParity57(t *testing.T) {
	for _, test := range []filesIgnoreCaseParity57{
		{name: "windows_profile_config_beats_HOME_and_XDG", repository: "tree/workspace", files: map[string]string{
			"home/.gitconfig": "[core]\nexcludesFile = {HOME}/ignore\n", "home/ignore": "home.txt\n",
			"profile/.gitconfig": "[core]\nexcludesFile = {PROFILE}/ignore\n", "profile/ignore": "profile.txt\n",
			"xdg/git/config": "[core]\nexcludesFile = {XDG}/configured\n", "xdg/configured": "xdg.txt\n",
			"tree/workspace/home.txt": "home", "tree/workspace/profile.txt": "profile", "tree/workspace/xdg.txt": "xdg", "tree/workspace/keep.txt": "keep",
		}, want: []string{"home.txt", "keep.txt", "xdg.txt"}},
		{name: "xdg_config_after_home_without_excludes_key", repository: "tree/workspace", files: map[string]string{
			"profile/.gitconfig": "[include]\npath = {PROFILE}/included\n", "profile/included": "[core]\nexcludesFile = {PROFILE}/decoy\n",
			"profile/env-config": "[core]\nexcludesFile = {PROFILE}/decoy\n", "profile/decoy": "decoy.txt\n",
			"xdg/git/config": "[core]\nexcludesFile = {XDG}/configured\n", "xdg/configured": "configured.txt\n", "xdg/git/ignore": "default.txt\n",
			"tree/workspace/configured.txt": "configured", "tree/workspace/default.txt": "default", "tree/workspace/decoy.txt": "decoy", "tree/workspace/keep.txt": "keep",
		}, want: []string{"decoy.txt", "default.txt", "keep.txt"}},
		{name: "global_default_only_inside_nested_repository", repository: "tree/workspace/repo", files: map[string]string{
			"xdg/git/ignore": "global.txt\n", "tree/workspace/global.txt": "no Git", "tree/workspace/repo/global.txt": "Git", "tree/workspace/repo/keep.txt": "keep",
		}, want: []string{"global.txt", "repo/keep.txt"}},
		{name: "unset_XDG_uses_profile_config_default", repository: "tree/workspace", unsetXDG: true, files: map[string]string{
			"profile/.config/git/ignore": "global.txt\n", "home/.config/git/ignore": "home.txt\n", "tree/workspace/global.txt": "global", "tree/workspace/home.txt": "home", "tree/workspace/keep.txt": "keep",
		}, want: []string{"home.txt", "keep.txt"}},
		{name: "relative_excludes_path_uses_search_cwd", repository: "tree/workspace", files: map[string]string{
			"profile/.gitconfig": "[core]\nexcludesFile = relative.ignore\n", "profile/relative.ignore": "profile.txt\n", "tree/workspace/relative.ignore": "cwd.txt\n",
			"tree/workspace/profile.txt": "profile", "tree/workspace/cwd.txt": "cwd", "tree/workspace/keep.txt": "keep",
		}, want: []string{"keep.txt", "profile.txt"}},
		{name: "tilde_excludes_path_uses_profile", repository: "tree/workspace", files: map[string]string{
			"profile/.gitconfig": "[core]\nexcludesFile = ~/ignore\n", "profile/ignore": "profile.txt\n", "home/ignore": "home.txt\n",
			"tree/workspace/home.txt": "home", "tree/workspace/profile.txt": "profile", "tree/workspace/keep.txt": "keep",
		}, want: []string{"home.txt", "keep.txt"}},
		{name: "global_anchor_is_search_cwd_inside_ancestor_repo", repository: "tree", files: map[string]string{
			"xdg/git/ignore": "/global.txt\n", "tree/workspace/global.txt": "root", "tree/workspace/sub/global.txt": "nested", "tree/workspace/keep.txt": "keep",
		}, want: []string{"keep.txt", "sub/global.txt"}},
		{name: "repository_rules_override_global_before_pruning", repository: "tree/workspace", files: map[string]string{
			"xdg/git/ignore": "blocked.txt\nrestore.txt\nprivate.txt\npruned/\n!pruned/child.txt\n", "tree/workspace/.git/info/exclude": "!private.txt\n", "tree/workspace/.gitignore": "!restore.txt\n",
			"tree/workspace/blocked.txt": "blocked", "tree/workspace/restore.txt": "restored", "tree/workspace/private.txt": "restored", "tree/workspace/pruned/.ignore": "!child.txt\n", "tree/workspace/pruned/child.txt": "pruned", "tree/workspace/keep.txt": "keep",
		}, want: []string{"keep.txt", "private.txt", "restore.txt"}},
		{name: "global_whitelist_admits_hidden_API_matches", repository: "tree/workspace", files: map[string]string{
			"xdg/git/ignore": "!.hidden.txt\n!.secret/\n", "tree/workspace/.hidden.txt": "visible API", "tree/workspace/.plain.txt": "hidden", "tree/workspace/.secret/child.txt": "visible API", "tree/workspace/keep.txt": "keep",
		}, want: []string{".hidden.txt", ".secret/child.txt", "keep.txt"}},
		{name: "fallback_uses_same_home_as_project_runtime", repository: "tree/workspace", runtimeWorld: true, files: map[string]string{
			"{PROFILE}/.gitconfig": "[core]\nexcludesFile = ~/ignore\n", "{PROFILE}/ignore": "runtime.txt\n",
			"ambient/.gitconfig": "[core]\nexcludesFile = {AMBIENT}/ignore\n", "ambient/ignore": "ambient.txt\n",
			"tree/workspace/runtime.txt": "runtime", "tree/workspace/ambient.txt": "ambient", "tree/workspace/keep.txt": "keep",
		}, want: []string{"ambient.txt", "keep.txt"}},
	} {
		t.Run(test.name, func(t *testing.T) { runFilesIgnoreCaseParity57(t, test) })
	}
}

func TestFilesAncestorIgnoreFallbackParity57(t *testing.T) {
	for _, test := range []filesIgnoreCaseParity57{
		{name: "nogit_parent_anchor_and_nearer_negation", files: map[string]string{
			"tree/.ignore": "*.txt\n!keep.txt\n/workspace/anchored.dat\n", "tree/workspace/.ignore": "!restored.txt\n",
			"tree/workspace/blocked.txt": "blocked", "tree/workspace/restored.txt": "restored", "tree/workspace/keep.txt": "keep", "tree/workspace/anchored.dat": "anchored", "tree/workspace/sub/anchored.dat": "nested",
		}, want: []string{"keep.txt", "restored.txt", "sub/anchored.dat"}},
		{name: "ancestor_dotignore_crosses_git_boundaries", repository: "tree/workspace", files: map[string]string{
			"tree/.ignore": "blocked.txt\n", "tree/workspace/.gitignore": "!blocked.txt\n", "tree/workspace/blocked.txt": "blocked",
			"tree/workspace/repo/.git/config": "", "tree/workspace/repo/blocked.txt": "blocked", "tree/workspace/repo/keep.txt": "keep",
		}, want: []string{"repo/keep.txt"}},
		{name: "pruned_child_cannot_read_own_negation", files: map[string]string{
			"tree/.ignore": "pruned/\n!pruned/child.txt\n", "tree/workspace/pruned/.ignore": "!child.txt\n", "tree/workspace/pruned/child.txt": "pruned", "tree/workspace/keep.txt": "keep",
		}, want: []string{"keep.txt"}},
		{name: "nearer_rule_restores_directory_before_pruning", files: map[string]string{
			"tree/.ignore": "pruned/\n", "tree/workspace/.ignore": "!pruned/\n", "tree/workspace/pruned/child.txt": "restored", "tree/workspace/keep.txt": "keep",
		}, want: []string{"keep.txt", "pruned/child.txt"}},
		{name: "explicit_cwd_is_not_pruned_by_parent", files: map[string]string{
			"tree/.ignore": "workspace/\n", "tree/workspace/child.txt": "child", "tree/workspace/keep.txt": "keep",
		}, want: []string{"child.txt", "keep.txt"}},
		{name: "noignore_keeps_hidden_and_explicit_exclusion_policy", repository: "tree/workspace", noIgnore: true, files: map[string]string{
			"xdg/git/ignore": "global.txt\n", "tree/.ignore": "parent.txt\n", "tree/workspace/.gitignore": "git.txt\n", "tree/workspace/global.txt": "global", "tree/workspace/parent.txt": "parent", "tree/workspace/git.txt": "git", "tree/workspace/explicit.txt": "excluded", "tree/workspace/.hidden.txt": "hidden", "tree/workspace/.git/metadata.txt": "VCS", "tree/workspace/keep.txt": "keep",
		}, want: []string{"git.txt", "global.txt", "keep.txt", "parent.txt"}},
		{name: "noignore_and_hidden_true_still_exclude_VCS", repository: "tree/workspace", noIgnore: true, hidden: true, files: map[string]string{
			"xdg/git/ignore": "global.txt\n", "tree/.ignore": "parent.txt\n", "tree/workspace/global.txt": "global", "tree/workspace/parent.txt": "parent", "tree/workspace/.hidden.txt": "hidden", "tree/workspace/.git/metadata.txt": "VCS", "tree/workspace/keep.txt": "keep",
		}, want: []string{".hidden.txt", "global.txt", "keep.txt", "parent.txt"}},
	} {
		t.Run(test.name, func(t *testing.T) { runFilesIgnoreCaseParity57(t, test) })
	}
}

func runFilesIgnoreCaseParity57(t *testing.T, test filesIgnoreCaseParity57) {
	t.Helper()
	base := filesRepositoryTempDir(t)
	workspace := filepath.Join(base, "tree", "workspace")
	home := filepath.Join(base, "home")
	profile := filepath.Join(base, "profile")
	xdg := filepath.Join(base, "xdg")
	ambient := filepath.Join(base, "ambient")
	a := &desktop{}
	if test.runtimeWorld {
		a.stateDir = filepath.Join(base, "state")
		profile = runtimeStateDir(a.stateDir, workspace)
		xdg = filepath.Join(profile, "config")
	}
	for _, directory := range []string{workspace, home, profile, xdg, ambient} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	replace := strings.NewReplacer("{HOME}", filepath.ToSlash(home), "{PROFILE}", filepath.ToSlash(profile), "{XDG}", filepath.ToSlash(xdg), "{AMBIENT}", filepath.ToSlash(ambient))
	for name, contents := range test.files {
		path := name
		if strings.HasPrefix(name, "{") {
			path = filepath.FromSlash(replace.Replace(name))
		} else {
			path = filepath.Join(base, filepath.FromSlash(name))
		}
		writeFiles(t, filepath.Dir(path), map[string]string{filepath.Base(path): replace.Replace(contents)})
	}
	if test.repository != "" {
		writeFiles(t, filepath.Join(base, filepath.FromSlash(test.repository)), map[string]string{".git/config": ""})
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", profile)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	if test.unsetXDG {
		t.Setenv("XDG_CONFIG_HOME", "")
	}
	if test.runtimeWorld {
		t.Setenv("USERPROFILE", ambient)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(ambient, "config"))
	}
	for _, name := range []string{"RIPGREP_CONFIG_PATH", "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_CONFIG_PARAMETERS"} {
		t.Setenv(name, "")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(profile, "env-config"))
	t.Setenv("GIT_CONFIG_SYSTEM", filepath.Join(profile, "env-config"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.excludesFile")
	t.Setenv("GIT_CONFIG_VALUE_0", filepath.Join(profile, "decoy"))
	answer, failure := a.localWorkspaceSearch(workspace)("files-ignores57", sidebarfiles.WorkspaceSearchRequest{
		Query: ".", RespectGitignore: !test.noIgnore, IncludeHidden: test.hidden, ExcludedPaths: []string{"explicit.txt"},
	}, nil)
	if failure != nil {
		t.Fatalf("actual Files fallback failed: %+v", failure)
	}
	if answer.Truncated || answer.Incomplete {
		t.Fatalf("small real fixture returned truncated=%v incomplete=%v", answer.Truncated, answer.Incomplete)
	}
	var got []string
	for _, match := range answer.Matches {
		if match.Kind == sidebarfiles.KindFile && (strings.HasSuffix(match.Path, ".txt") || strings.HasSuffix(match.Path, ".dat")) {
			got = append(got, match.Path)
		}
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, test.want) {
		t.Errorf("real Files fallback paths=%v, want fixed-rg paths=%v", got, test.want)
	}
}
