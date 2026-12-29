package app

import (
	"bufio"
	"cmp"
	"context"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Fall back to the Host's bundled file enumerator for unsupported volumes,
// nested repositories and rg-specific rules. Never search PATH or the project.
// The change subscription is already armed when this listing begins.
func (t *workspaceFileTable) seed(parent context.Context) bool {
	o := t.opts
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" || !filepath.IsAbs(o.runtimeDir) || o.home == "" {
		return false
	}
	exe := filepath.Join(o.runtimeDir, "node_modules", "@vscode", "ripgrep-win32-x64", "bin", "rg.exe")
	if st, err := os.Lstat(exe); err != nil || !st.Mode().IsRegular() {
		return false
	}
	args := []string{"--files", "--null", "--no-config", "--threads=4", "--path-separator=/"}
	if o.hidden {
		args = append(args, "--hidden")
	}
	if !o.ignore {
		args = append(args, "--no-ignore")
	}
	for name := range vcsMetadataNames {
		args = append(args, "--glob=!"+name)
	}
	escape := strings.NewReplacer("\\", "\\\\", "*", "\\*", "?", "\\?", "[", "\\[", "]", "\\]", "{", "\\{", "}", "\\}")
	for _, name := range o.excludes {
		literal := escape.Replace(name)
		if strings.Contains(name, "/") {
			literal = "/" + literal
		}
		args = append(args, "--glob=!"+literal)
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = o.root
	cmd.SysProcAttr = hiddenCommandAttr()
	cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot"), "HOME=" + o.home, "USERPROFILE=" + o.home, "XDG_CONFIG_HOME=" + o.config}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return false
	}
	if err := cmd.Start(); err != nil {
		return false
	}
	r := bufio.NewReaderSize(out, 64<<10)
	valid := true
	for {
		name, e := r.ReadString(0)
		if e != nil {
			valid = e == io.EOF && name == ""
			break
		}
		rel := strings.TrimSuffix(name, "\x00")
		if !validIndexPath(rel) {
			continue
		}
		if !t.seedPath(rel, false) {
			valid = false
			cancel()
			break
		}
	}
	err = cmd.Wait()
	if err != nil || !valid {
		return false
	}
	for _, d := range t.dirs {
		slices.SortFunc(d.rows, func(a, b indexedFileRow) int { return cmp.Compare(a.rel, b.rel) })
	}
	return true
}

func (t *workspaceFileTable) seedPath(rel string, dir bool) bool {
	if t.dirs[rel] != nil {
		return true
	}
	if t.dirs["."].files >= fileIndexLimit || len(t.dirs) >= fileIndexLimit || strings.Count(rel, "/") > 256 {
		return false
	}
	base := path.Dir(rel)
	if !t.seedPath(base, true) {
		return false
	}
	parent := t.dirs[base]
	row := parent.row(rel)
	if dir {
		row.child = parent.subdir(rel, parent.repo)
		t.dirs[rel] = row.child
	} else {
		parent.count(1)
	}
	parent.rows = append(parent.rows, row)
	return true
}
