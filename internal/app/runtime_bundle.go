package app

import (
	"bytes"
	"context"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// The shell and the DSH runtime ship as separate artifacts. A shell-only
// install finds no runtime next to the executable and no DSH on the machine, so
// it reads runtime.json beside latest.json, downloads the kernel this channel
// publishes, unpacks it under <state>/runtimes and restarts with it. The next
// launch reuses that copy; a newer shell never re-downloads an already
// installed kernel.

const (
	runtimeIndexName      = "runtime.json"
	maxRuntimeArchiveSize = int64(4 << 30)
)

// runtimeIndex is the channel's kernel catalog. Entries are ordered by the
// publisher but selected by version, so a hand-edited order cannot downgrade a
// user.
type runtimeIndex struct {
	Product  string              `json:"product"`
	Format   string              `json:"format"`
	Target   string              `json:"target"`
	Versions []runtimeIndexEntry `json:"versions"`
}

type runtimeIndexEntry struct {
	Kernel string `json:"kernel"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	MinApp string `json:"minApp"`
}

// runtimeIndexURL derives the kernel catalog from the application feed, so a
// channel publishes latest.json and runtime.json as neighbouring assets.
func (a *desktop) runtimeIndexURL() string {
	endpoint := a.appUpdateURL()
	if endpoint == "" {
		return ""
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" {
		return ""
	}
	trimmed := strings.TrimSuffix(parsed.Path, "/")
	if name := pathBase(trimmed); name != "" {
		trimmed = strings.TrimSuffix(trimmed, "/"+name)
	}
	parsed.Path = strings.TrimSuffix(trimmed, "/") + "/" + runtimeIndexName
	parsed.RawQuery, parsed.Fragment = "", ""
	return parsed.String()
}

func pathBase(value string) string {
	if index := strings.LastIndexByte(value, '/'); index >= 0 {
		return value[index+1:]
	}
	return value
}

func fetchRuntimeIndex(ctx context.Context, endpoint string) (runtimeIndex, error) {
	// The catalog is small. An unreachable feed must return to the retry action
	// without waiting for the much longer archive-download deadline.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return runtimeIndex{}, errors.New("Invalid runtime feed URL")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return runtimeIndex{}, err
	}
	request.Header.Set("Accept", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return runtimeIndex{}, errors.New("Runtime feed network request failed.")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return runtimeIndex{}, fmt.Errorf("Runtime feed request failed.")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	if err != nil || len(body) > 1<<20 {
		return runtimeIndex{}, errors.New("runtime feed exceeds its size limit")
	}
	var index runtimeIndex
	if err := json.Unmarshal(bytes.TrimPrefix(body, []byte{0xef, 0xbb, 0xbf}), &index); err != nil {
		return runtimeIndex{}, errors.New("runtime feed returned an invalid catalog")
	}
	if index.Product != desktopProductName || index.Format != "runtime-index" {
		return runtimeIndex{}, errors.New("runtime feed does not identify a DSH-MyGo kernel catalog")
	}
	return index, nil
}

// selectRuntimeEntry picks the newest kernel this application release may run.
func selectRuntimeEntry(index runtimeIndex, target, appVersion string) (runtimeIndexEntry, error) {
	if index.Target != target {
		return runtimeIndexEntry{}, fmt.Errorf("runtime feed targets %q, not %q", index.Target, target)
	}
	var best runtimeIndexEntry
	found := false
	for _, entry := range index.Versions {
		if !validAppUpdateVersion(entry.Kernel) || entry.URL == "" || len(entry.SHA256) != 64 || entry.Size <= 0 || entry.Size > maxRuntimeArchiveSize {
			continue
		}
		if _, err := hex.DecodeString(entry.SHA256); err != nil {
			continue
		}
		download, err := url.Parse(entry.URL)
		if err != nil || (download.Scheme != "http" && download.Scheme != "https") || download.Host == "" {
			continue
		}
		if entry.MinApp != "" && compareAppVersions(entry.MinApp, appVersion) > 0 {
			continue
		}
		if !found || compareAppVersions(entry.Kernel, best.Kernel) > 0 {
			best, found = entry, true
		}
	}
	if !found {
		return runtimeIndexEntry{}, errors.New("runtime feed publishes no kernel for this application")
	}
	return best, nil
}

type runtimeMetadata struct {
	Product        string
	Target         string
	RuntimeVersion string
	MinApp         string `json:"minApp,omitempty"`
}

func readRuntimeMetadata(dir string) (runtimeMetadata, error) {
	var metadata runtimeMetadata
	data, err := os.ReadFile(filepath.Join(dir, "mygo-runtime.json"))
	if err != nil {
		return metadata, err
	}
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &metadata); err != nil {
		return metadata, err
	}
	return metadata, nil
}

// validateRuntimeDir accepts only a complete packager runtime for this target.
func validateRuntimeDir(dir, target, kernel string) error {
	metadata, err := readRuntimeMetadata(dir)
	if err != nil {
		return err
	}
	if metadata.Product != desktopProductName || metadata.Target != target || metadata.RuntimeVersion == "" {
		return errors.New("runtime metadata does not match this application")
	}
	if kernel != "" && metadata.RuntimeVersion != kernel {
		return fmt.Errorf("runtime is %s, expected %s", metadata.RuntimeVersion, kernel)
	}
	// Development builds carry no released shell version. Published shells
	// must continue to respect the catalog requirement when reusing a slot.
	if appVersion != "" && appVersion != "dev" && metadata.MinApp != "" && compareAppVersions(metadata.MinApp, appVersion) > 0 {
		return fmt.Errorf("runtime requires DSH-MyGo %s or newer", metadata.MinApp)
	}
	for _, path := range []string{
		filepath.Join(dir, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js"),
		filepath.Join(dir, "package.json"),
	} {
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("runtime file is missing: %s", path)
		}
	}
	node := filepath.Join(dir, "node", "bin", "node")
	if strings.HasPrefix(target, "windows") {
		node += ".exe"
	}
	if info, err := os.Stat(node); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("runtime Node is missing: %s", node)
	}
	if strings.HasPrefix(target, "windows-") {
		var expected uint16
		switch strings.TrimPrefix(target, "windows-") {
		case "amd64":
			expected = pe.IMAGE_FILE_MACHINE_AMD64
		case "arm64":
			expected = pe.IMAGE_FILE_MACHINE_ARM64
		case "386":
			expected = pe.IMAGE_FILE_MACHINE_I386
		default:
			return fmt.Errorf("unsupported Windows runtime target %q", target)
		}
		binary, err := pe.Open(node)
		if err != nil {
			return fmt.Errorf("invalid runtime Node PE: %w", err)
		}
		defer binary.Close()
		if binary.Machine != expected {
			return fmt.Errorf("runtime Node architecture does not match %s", target)
		}
	}
	return nil
}

// recordRuntimeMinApp retains the catalog's compatibility requirement for a
// future offline launch, preserving the packager's other metadata fields.
func recordRuntimeMinApp(dir, minimum string) error {
	if minimum == "" {
		return nil
	}
	path := filepath.Join(dir, "mygo-runtime.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &fields); err != nil {
		return err
	}
	if fields == nil {
		return errors.New("runtime metadata is not an object")
	}
	var existing string
	if err := json.Unmarshal(fields["minApp"], &existing); err == nil && compareAppVersions(existing, minimum) > 0 {
		return nil
	}
	fields["minApp"], _ = json.Marshal(minimum)
	data, err = json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// runtimeSlotName keeps a kernel version usable as a directory name.
func runtimeSlotName(kernel string) string {
	var name strings.Builder
	for _, r := range kernel {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '.', r == '-', r == '+':
			name.WriteRune(r)
		}
	}
	if name.Len() == 0 {
		return "runtime"
	}
	return name.String()
}

func installedRuntimeDir(stateDir, kernel string) string {
	return filepath.Join(stateDir, "runtimes", runtimeSlotName(kernel))
}

// newestInstalledRuntimeSlot reports the highest kernel this installation has
// already unpacked, so an updated shell reuses it instead of downloading.
func newestInstalledRuntimeSlot(stateDir, target string) string {
	entries, err := os.ReadDir(filepath.Join(stateDir, "runtimes"))
	if err != nil {
		return ""
	}
	best, bestVersion := "", ""
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(stateDir, "runtimes", entry.Name())
		metadata, err := readRuntimeMetadata(dir)
		if err != nil || metadata.Target != target || metadata.RuntimeVersion == "" {
			continue
		}
		if err := validateRuntimeDir(dir, target, metadata.RuntimeVersion); err != nil {
			continue
		}
		if best == "" || compareAppVersions(metadata.RuntimeVersion, bestVersion) > 0 {
			best, bestVersion = dir, metadata.RuntimeVersion
		}
	}
	return best
}

// installRuntimeEntry downloads, verifies and unpacks one kernel. An already
// installed copy is reused without touching the network.
func (a *desktop) installRuntimeEntry(ctx context.Context, entry runtimeIndexEntry, progress func(int64)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !validAppUpdateVersion(entry.Kernel) {
		return "", errors.New("runtime feed entry has an invalid kernel version")
	}
	if entry.Size <= 0 || entry.Size > maxRuntimeArchiveSize {
		return "", errors.New("runtime feed entry has an invalid archive size")
	}
	target := runtimeTarget()
	final := installedRuntimeDir(a.stateDir, entry.Kernel)
	if err := validateRuntimeDir(final, target, entry.Kernel); err == nil {
		return final, nil
	}
	archive := filepath.Join(a.stateDir, "updates", "runtime", runtimeSlotName(entry.Kernel)+".zip")
	if err := downloadAppUpdateWithExpectedSize(ctx, entry.URL, archive, entry.SHA256, entry.Size, progress); err != nil {
		return "", err
	}
	defer os.Remove(archive)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	parent := filepath.Join(a.stateDir, "runtimes")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}
	temp, err := os.MkdirTemp(parent, ".install-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	if err := extractAppBundleContext(ctx, archive, temp); err != nil {
		return "", err
	}
	if err := recordRuntimeMinApp(temp, entry.MinApp); err != nil {
		return "", err
	}
	if err := validateRuntimeDir(temp, target, entry.Kernel); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Only an incomplete slot reaches this point; it stays inside runtimes/.
	if filepath.Dir(final) != parent {
		return "", errors.New("runtime slot leaves the runtime directory")
	}
	if err := os.RemoveAll(final); err != nil {
		return "", err
	}
	if err := os.Rename(temp, final); err != nil {
		return "", err
	}
	return final, nil
}

// startRuntimeProvisioning begins the first-run kernel download once. It
// reports whether a download is now in charge of the missing runtime.
func (a *desktop) startRuntimeProvisioning() bool {
	a.loadClientPreferences()
	if a.runtimeProvisioning {
		if a.notice == "" {
			a.notice = nativeDesktopText(a.nativeLocale(), "runtimePreparing")
		}
		return true
	}
	if a.runtimeDir != "" || a.appContext().Err() != nil || a.hostsAreClosing() {
		return false
	}
	endpoint := a.runtimeIndexURL()
	if endpoint == "" {
		return false
	}
	a.runtimeProvisioning = true
	a.startupHelp = nil
	locale := a.nativeLocale()
	a.notice = nativeDesktopText(locale, "runtimePreparing")
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 45*time.Minute)
		defer cancel()
		fail := func(err error) {
			a.updateRuntimeUI(func() {
				a.runtimeProvisioning = false
				if a.appContext().Err() == nil && !a.hostsAreClosing() {
					a.notice = nativeDesktopText(locale, "runtimePrepareFailed") + err.Error()
					a.startupHelp = &startupRecovery{kind: startupDownloadFailed, notice: a.notice}
				}
			})
		}
		index, err := fetchRuntimeIndex(ctx, endpoint)
		if err != nil {
			fail(err)
			return
		}
		entry, err := selectRuntimeEntry(index, runtimeTarget(), appVersion)
		if err != nil {
			fail(err)
			return
		}
		var lastUpdate time.Time
		dir, err := a.installRuntimeEntry(ctx, entry, func(written int64) {
			if ctx.Err() != nil || time.Since(lastUpdate) < 2*time.Second {
				return
			}
			lastUpdate = time.Now()
			percent := ""
			if entry.Size > 0 {
				percent = fmt.Sprintf(" %.0f%%", min(float64(written)*100/float64(entry.Size), 100))
			}
			a.updateRuntimeUI(func() {
				if a.runtimeProvisioning && ctx.Err() == nil {
					a.notice = nativeDesktopText(locale, "runtimePreparing") + percent
				}
			})
		})
		if err != nil {
			fail(err)
			return
		}
		a.updateRuntimeUI(func() {
			a.runtimeProvisioning = false
			if ctx.Err() != nil || a.hostsAreClosing() {
				return
			}
			a.runtimeDir = dir
			a.saveRuntimePreference(dir)
			a.notice = ""
			a.relaunchWithRuntime(dir)
		})
	}()
	return true
}

func runtimeTarget() string { return runtime.GOOS + "-" + runtime.GOARCH }

// usableRuntimeDir accepts a packager runtime and an npm-installed one, which
// the legacy runtime updater still writes without packager metadata. Either way
// the packages the kernel's own code imports have to be there: a copy whose
// node_modules lost its transitive dependencies looks installed and dies in the
// plugin phase, so it is not usable.
func usableRuntimeDir(dir, target string) bool {
	if dir == "" {
		return false
	}
	// A staged runtime must pass all of its platform and completeness checks.
	// Broken metadata must never turn it into an apparently valid npm install.
	if _, err := os.Lstat(filepath.Join(dir, "mygo-runtime.json")); !errors.Is(err, os.ErrNotExist) {
		return validateRuntimeDir(dir, target, "") == nil && runtimeDependenciesSatisfied(dir)
	}
	info, err := os.Stat(filepath.Join(dir, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js"))
	return err == nil && info.Mode().IsRegular() && runtimeDependenciesSatisfied(dir)
}

// runtimeDependencyVerdict caches one copy's dependency check: the same
// directory is asked about by the startup picker and by the updater.
var runtimeDependencyVerdict sync.Map

// runtimeDependenciesSatisfied reports whether every package the runtime's own
// modules declare is present in its node_modules. The kernel boots by importing
// its plugin packages, and a package whose own dependency was never installed
// fails at import time with a message about that dependency, not about the copy
// being incomplete — so the copy is checked before it is chosen.
func runtimeDependenciesSatisfied(dir string) bool {
	if verdict, ok := runtimeDependencyVerdict.Load(dir); ok {
		return verdict.(bool)
	}
	satisfied := checkRuntimeDependencies(dir)
	runtimeDependencyVerdict.Store(dir, satisfied)
	return satisfied
}

func checkRuntimeDependencies(dir string) bool {
	modules := filepath.Join(dir, "node_modules")
	scope := filepath.Join(modules, "@deepseek-ai")
	entries, err := os.ReadDir(scope)
	if err != nil {
		return false
	}
	// Only the runtime's own packages are checked: they are the ones this
	// application boots, and their manifests name what they import.
	owners := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			owners = append(owners, filepath.Join(scope, entry.Name()))
		}
	}
	// Opening each newly installed manifest can take several milliseconds
	// on Windows, before the shell has even created its first window. Only
	// overlap the reads and decoding. Keep validation in directory order,
	// with one hoisted lookup per dependency and a fallback for each owner.
	const maxReads = 8
	width := 1
	if runtime.GOOS == "windows" && len(owners) >= maxReads && !strings.HasPrefix(filepath.ToSlash(dir), "//") {
		width = maxReads
	}
	hoisted := make(map[string]bool)
	var pending [maxReads]map[string]string
	for batch := range slices.Chunk(owners, width) {
		var reads sync.WaitGroup
		for i := 1; i < len(batch); i++ {
			reads.Go(func() { pending[i] = readRuntimeDependencies(batch[i]) })
		}
		pending[0] = readRuntimeDependencies(batch[0])
		reads.Wait()
		for i, owner := range batch {
			for name := range pending[i] {
				found, checked := hoisted[name]
				if !checked {
					found = resolvedPackage(modules, name)
					hoisted[name] = found
				}
				if !found && !resolvedPackage(filepath.Join(owner, "node_modules"), name) {
					return false
				}
			}
		}
	}
	return true
}

func readRuntimeDependencies(owner string) map[string]string {
	data, err := os.ReadFile(filepath.Join(owner, "package.json"))
	if err != nil {
		return nil
	}
	var document struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &document) != nil {
		return nil
	}
	return document.Dependencies
}

// resolvedPackage reports whether name is installed directly under modules.
func resolvedPackage(modules, name string) bool {
	info, err := os.Stat(filepath.Join(modules, filepath.FromSlash(name), "package.json"))
	return err == nil && info.Mode().IsRegular()
}

// runtimeRelaunchArgs replaces only the runtime and, when necessary, a stale
// Node selection. It follows the same flag/value/terminator rules as the Go
// FlagSet used by Main, so a value that happens to look like a flag is retained.
func runtimeRelaunchArgs(previous []string, dir, replacementNode string) []string {
	set := flag.NewFlagSet("DSH-MyGo relaunch", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	registerAppFlags(set)

	args := make([]string, 0, len(previous)+4)
	stop := len(previous)
	for i := 0; i < len(previous); {
		arg := previous[i]
		if arg == "--" || arg == "-" || len(arg) < 2 || arg[0] != '-' {
			stop = i
			break
		}
		name := arg[1:]
		if name[0] == '-' {
			name = name[1:]
		}
		if name == "" || name[0] == '-' || name[0] == '=' {
			stop = i
			break
		}
		name, _, hasValue := strings.Cut(name, "=")
		registered := set.Lookup(name)
		if registered == nil {
			// Main's FlagSet rejects an unknown option too. Preserve it and the
			// remaining tail rather than guessing which later token is a value.
			stop = i
			break
		}
		remove := name == "runtime" || replacementNode != "" && name == "node"
		if !remove {
			args = append(args, arg)
		}
		i++
		if !hasValue {
			isBool := false
			if value, ok := registered.Value.(interface{ IsBoolFlag() bool }); ok {
				isBool = value.IsBoolFlag()
			}
			if !isBool {
				if i >= len(previous) {
					continue
				}
				if !remove {
					args = append(args, previous[i])
				}
				i++
			}
		}
	}

	args = append(args, "-runtime", dir)
	if replacementNode != "" {
		args = append(args, "-node", replacementNode)
	}
	return append(args, previous[stop:]...)
}

func runtimeReplacementNode(selected, dir string) string {
	if _, err := exec.LookPath(selected); err == nil {
		return ""
	}
	return runtimeNodeFor(dir)
}

// relaunchWithRuntime restarts the shell pointed at the unpacked kernel.
func (a *desktop) relaunchWithRuntime(dir string) {
	replacementNode := runtimeReplacementNode(a.node, dir)
	if replacementNode != "" {
		a.node = replacementNode
	}
	args := runtimeRelaunchArgs(os.Args[1:], dir, replacementNode)
	a.requestQuitWithAction(func() { mygo.App.Relaunch(args...) })
}
