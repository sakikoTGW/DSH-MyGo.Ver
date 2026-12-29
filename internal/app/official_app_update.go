package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/macho"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The application self-updater follows the desktop release flow rather than the
// runtime package updater in official_runtime_updater.go: a release manifest
// names the new shell binary, its SHA-256 and an optional mandatory minimum.
// Downloads stream to a staging file; installation swaps the running executable
// and relaunches. Without a configured manifest URL the old runtime updater is
// untouched.

// appUpdateManifest is the release feed for the shell binary.
type appUpdateManifest struct {
	Product   string `json:"product"`
	Format    string `json:"format,omitempty"`
	Target    string `json:"target,omitempty"`
	Version   string `json:"version"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	Notes     string `json:"notes"`
	Mandatory *struct {
		MinVersion string `json:"minVersion"`
		Message    string `json:"message"`
	} `json:"mandatory"`
}

type appUpdateState struct {
	checking         bool
	downloading      bool
	ready            bool
	show             bool
	mandatory        bool
	version          string
	notes            string
	message          string
	error            string
	staged           string
	downloaded       int64
	installing       bool
	timer            *time.Timer
	polling          appUpdateScheduleConfig
	pollingDelay     time.Duration
	nextCheck        time.Time
	lifecycleStarted bool
	checkGeneration  uint64
	manualCheck      bool
}

// appUpdateURL reads the deployment-controlled release feed. Tests set it
// through the environment as well.
var defaultAppUpdateURL string // injected by the Go release builder; never the Electron feed

func (a *desktop) appUpdateURL() string {
	if a.updateChannel() == "" {
		return ""
	}
	endpoint := strings.TrimSpace(os.Getenv("DSH_MYGO_APP_UPDATE_URL"))
	if endpoint == "" {
		endpoint = defaultAppUpdateURL
	}
	return strings.NewReplacer("{channel}", a.updateChannel(), "{os}", runtime.GOOS, "{arch}", runtime.GOARCH).Replace(endpoint)
}

func compareAppVersions(left, right string) int {
	split := func(value string) ([]string, string) {
		value = strings.TrimPrefix(strings.TrimSpace(value), "v")
		if value == "" || value == "dev" {
			value = "0"
		}
		value, _, _ = strings.Cut(value, "+")
		core, prerelease, _ := strings.Cut(value, "-")
		return strings.Split(core, "."), prerelease
	}
	compareNumber := func(x, y string) int {
		x, y = strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
		if len(x) < len(y) {
			return -1
		}
		if len(x) > len(y) {
			return 1
		}
		return strings.Compare(x, y)
	}
	a, ap := split(left)
	b, bp := split(right)
	for i := 0; i < max(len(a), len(b)); i++ {
		x, y := "0", "0"
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if n := compareNumber(x, y); n != 0 {
			return n
		}
	}
	if ap == bp {
		return 0
	}
	if ap == "" {
		return 1
	}
	if bp == "" {
		return -1
	}
	ai, bi := strings.Split(ap, "."), strings.Split(bp, ".")
	numeric := func(s string) bool {
		if s == "" {
			return false
		}
		for _, r := range s {
			if r < '0' || r > '9' {
				return false
			}
		}
		return true
	}
	for i := 0; i < min(len(ai), len(bi)); i++ {
		x, y := ai[i], bi[i]
		xn, yn := numeric(x), numeric(y)
		if xn && yn {
			if n := compareNumber(x, y); n != 0 {
				return n
			}
		} else if xn != yn {
			if xn {
				return -1
			}
			return 1
		} else if n := strings.Compare(x, y); n != 0 {
			return n
		}
	}
	if len(ai) < len(bi) {
		return -1
	}
	if len(ai) > len(bi) {
		return 1
	}
	return 0
}

func fetchAppUpdateManifest(ctx context.Context, endpoint string) (appUpdateManifest, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return appUpdateManifest{}, errors.New("Invalid update feed URL")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return appUpdateManifest{}, err
	}
	request.Header.Set("Accept", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return appUpdateManifest{}, fmt.Errorf("update check network request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return appUpdateManifest{}, fmt.Errorf("Update feed request failed.")
	}
	if raw := response.Header.Get("Content-Type"); raw != "" {
		mediaType, _, err := mime.ParseMediaType(raw)
		// GitHub release assets are often served as octet-stream even for a
		// .json asset; the body still has to parse as this product's manifest.
		if err != nil || (mediaType != "application/json" && mediaType != "application/octet-stream" && mediaType != "binary/octet-stream" && mediaType != "text/plain") {
			return appUpdateManifest{}, errors.New("Update feed returned an invalid content type")
		}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	if err != nil || len(body) > 1<<20 {
		return appUpdateManifest{}, errors.New("Update feed manifest exceeds its size limit")
	}
	var manifest appUpdateManifest
	if err := json.Unmarshal(bytes.TrimPrefix(body, []byte{0xef, 0xbb, 0xbf}), &manifest); err != nil {
		return appUpdateManifest{}, errors.New("Update feed returned an invalid manifest")
	}
	if manifest.Product != desktopProductName {
		return appUpdateManifest{}, errors.New("update feed does not identify a DSH-MyGo release")
	}
	if manifest.Format != "" && manifest.Format != "shell" && manifest.Format != "app" && manifest.Format != "bundle" {
		return appUpdateManifest{}, errors.New("unsupported update artifact format")
	}
	if manifest.Format != "shell" && manifest.Format != "" && manifest.Target != runtime.GOOS+"-"+runtime.GOARCH {
		return appUpdateManifest{}, errors.New("update bundle target does not match this application")
	}
	if !validAppUpdateVersion(manifest.Version) {
		return appUpdateManifest{}, errors.New("update manifest has an invalid version")
	}
	if manifest.Version == "" || manifest.URL == "" {
		return appUpdateManifest{}, errors.New("Update manifest has no version or download URL")
	}
	if download, err := url.Parse(manifest.URL); err != nil || (download.Scheme != "http" && download.Scheme != "https") || download.Host == "" {
		return appUpdateManifest{}, errors.New("Update manifest has an invalid download URL")
	}
	if len(manifest.SHA256) != 64 {
		return appUpdateManifest{}, errors.New("Update manifest has no valid SHA-256")
	}
	if _, err := hex.DecodeString(manifest.SHA256); err != nil {
		return appUpdateManifest{}, errors.New("Update manifest has an invalid SHA-256")
	}
	return manifest, nil
}

// downloadAppUpdate streams the release binary to dest and verifies its hash.
// A failed verification removes the staged file.
var errAppUpdateDownloadIdle = errors.New("download received no data for too long; check your connection and retry")

func downloadAppUpdate(ctx context.Context, endpoint, dest, wantSHA string, progress func(int64)) error {
	return downloadAppUpdateWithIdleTimeoutAndSize(ctx, endpoint, dest, wantSHA, progress, 90*time.Second, 0)
}

func downloadAppUpdateWithExpectedSize(ctx context.Context, endpoint, dest, wantSHA string, expectedSize int64, progress func(int64)) error {
	if expectedSize <= 0 {
		return errors.New("runtime feed entry has an invalid archive size")
	}
	return downloadAppUpdateWithIdleTimeoutAndSize(ctx, endpoint, dest, wantSHA, progress, 90*time.Second, expectedSize)
}

func downloadAppUpdateWithIdleTimeout(ctx context.Context, endpoint, dest, wantSHA string, progress func(int64), idle time.Duration) error {
	return downloadAppUpdateWithIdleTimeoutAndSize(ctx, endpoint, dest, wantSHA, progress, idle, 0)
}

func downloadAppUpdateWithIdleTimeoutAndSize(ctx context.Context, endpoint, dest, wantSHA string, progress func(int64), idle time.Duration, expectedSize int64) error {
	return downloadAppUpdateWithProgress(ctx, endpoint, dest, wantSHA, func(written, total int64, verifying bool) {
		if !verifying && progress != nil {
			progress(written)
		}
	}, idle, expectedSize)
}

// The native presentation receives actual Content-Length and the verification
// transition; absent length remains indeterminate instead of inventing percent.
func downloadAppUpdateWithProgress(ctx context.Context, endpoint, dest, wantSHA string, progress func(int64, int64, bool), idle time.Duration, expectedSize int64) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(idle, func() { cancel(errAppUpdateDownloadIdle) })
	defer timer.Stop()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("update download request failed: %w", errors.Join(err, context.Cause(ctx)))
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("update server returned HTTP %d", response.StatusCode)
	}
	if expectedSize > 0 && response.ContentLength >= 0 && response.ContentLength != expectedSize {
		return fmt.Errorf("update artifact size mismatch: expected %d bytes, received %d", expectedSize, response.ContentLength)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	file, err := os.Create(dest)
	if err != nil {
		return err
	}
	hash := sha256.New()
	var written int64
	buffer := make([]byte, 256<<10)
	for {
		read, readErr := response.Body.Read(buffer)
		if read > 0 {
			if expectedSize > 0 && written+int64(read) > expectedSize {
				_ = file.Close()
				_ = os.Remove(dest)
				return fmt.Errorf("update artifact exceeds expected size of %d bytes", expectedSize)
			}
			timer.Reset(idle)
			if _, err := file.Write(buffer[:read]); err != nil {
				_ = file.Close()
				_ = os.Remove(dest)
				return err
			}
			_, _ = hash.Write(buffer[:read])
			written += int64(read)
			if progress != nil && written%(1<<20) < int64(read) {
				progress(written, response.ContentLength, false)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = file.Close()
			_ = os.Remove(dest)
			return fmt.Errorf("update download failed: %w", errors.Join(readErr, context.Cause(ctx)))
		}
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(dest)
		return err
	}
	if expectedSize > 0 && written != expectedSize {
		_ = os.Remove(dest)
		return fmt.Errorf("update artifact size mismatch: expected %d bytes, received %d", expectedSize, written)
	}
	if progress != nil {
		progress(written, response.ContentLength, false)
		progress(written, response.ContentLength, true)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); !strings.EqualFold(got, wantSHA) {
		_ = os.Remove(dest)
		return errors.New("Update artifact SHA-256 verification failed")
	}
	return nil
}

// prepareAppShellPayload unpacks a shell release beside the staged download and
// validates the binary it ships, before any Host is stopped.
func prepareAppShellPayload(staged, stateDir, version string) (string, error) {
	dir := filepath.Join(stateDir, "updates", version, "payload")
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := extractAppBundle(staged, dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	if err := validateAppShellPayload(dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

// installAppShellPayload replaces the desktop files a shell release ships and
// keeps everything else in the installation: the runtime folder, portable data
// and the installer's uninstaller. Each file is renamed aside first, which
// Windows allows even for the running image; a failure restores what moved.
func installAppShellPayload(payload, targetDir string) error {
	_, err := replaceAppShellFiles(payload, targetDir, "")
	return err
}

// installAppUpdate replaces target with staged. The running binary is renamed
// first, which Windows allows; a failed copy restores it.
func installAppUpdate(staged, target string) error {
	file, err := os.CreateTemp(filepath.Dir(target), ".dsh-mygo-update-*")
	if err != nil {
		return err
	}
	prepared := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(prepared)
		return err
	}
	defer os.Remove(prepared)
	if err := copyFileContents(staged, prepared); err != nil {
		return fmt.Errorf("cannot prepare update: %w", err)
	}
	backup := target + ".old"
	if err := os.Remove(backup); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot remove previous update backup: %w", err)
	}
	if err := os.Rename(target, backup); err != nil {
		return fmt.Errorf("cannot back up current application: %w", err)
	}
	if err := os.Rename(prepared, target); err != nil {
		restore := os.Rename(backup, target)
		return errors.Join(fmt.Errorf("cannot install application update: %w", err), restore)
	}
	return nil
}

func copyFileContents(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if err := out.Chmod(0755); err != nil {
		_ = out.Close()
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// checkAppUpdate reads the release feed and opens the update dialog when the
// published version is newer than this build.
func (a *desktop) checkAppUpdate(manual bool) {
	if a.updateChannel() == "" {
		a.failDesktopUpdate("configuration", errors.New("更新渠道配置无效"))
		return
	}
	if manual || !a.updateContract.policyLoaded {
		a.refreshMandatoryUpdatePolicy("desktop")
	}
	endpoint := a.appUpdateURL()
	if endpoint == "" {
		if manual {
			a.notice = nativeDesktopText(a.nativeLocale(), "updateConfigurationFailed")
		}
		return
	}
	state := &a.appUpdate
	if state.checking {
		state.manualCheck = state.manualCheck || manual
		return
	}
	if shellWindow.quitting() || state.downloading || state.installing {
		return
	}
	if state.ready {
		if manual {
			state.show = true
		}
		return
	}
	if state.timer != nil {
		state.timer.Stop()
	}
	state.manualCheck = manual
	a.updatePhase("checking")
	state.checking, state.error = true, ""
	state.checkGeneration++
	generation := state.checkGeneration
	a.settings.updateStatus, a.settings.updateError = "checking", ""
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 20*time.Second)
		defer cancel()
		manifest, err := fetchAppUpdateManifest(ctx, endpoint)
		if a.window == nil {
			return
		}
		a.window.Update(func() {
			if state.checkGeneration != generation || shellWindow.quitting() || a.appContext().Err() != nil {
				return
			}
			manual := state.manualCheck
			state.manualCheck = false
			state.checking = false
			a.scheduleAppUpdateCheck(err != nil)
			if err != nil {
				a.failDesktopUpdate("check", err)
				state.error = appUpdateFailureText(a.nativeLocale(), "updateCheckFailed", err)
				a.settings.updateStatus, a.settings.updateError = "failed", state.error
				if manual {
					a.notice = state.error
				}
				return
			}
			if compareAppVersions(manifest.Version, appVersion) <= 0 {
				a.updatePhase("idle")
				a.settings.updateStatus = "current"
				if manual {
					a.notice = nativeDesktopText(a.nativeLocale(), "updateCurrent")
				}
				return
			}
			state.version, state.notes = manifest.Version, manifest.Notes
			a.updatePhase("available")
			a.settings.updateStatus, a.settings.updateLatest = "available", manifest.Version
			state.mandatory, state.message = false, ""
			if manifest.Mandatory != nil && compareAppVersions(manifest.Mandatory.MinVersion, appVersion) > 0 {
				state.mandatory = true
				state.message = manifest.Mandatory.Message
			}
			state.show = true
			a.pendingAppUpdate = &manifest
		})
	}()
}

// startAppUpdateDownload streams the advertised release into the update
// staging directory.
func (a *desktop) startAppUpdateDownload() {
	state, manifest := &a.appUpdate, a.pendingAppUpdate
	if state.downloading || state.ready || manifest == nil {
		return
	}
	name := "DSH-MyGo"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	// Both artifacts ship as archives: a bundle replaces the whole installation,
	// a shell release replaces only the desktop files inside it.
	if manifest.Format == "bundle" || manifest.Format == "app" {
		name = "DSH-MyGo.zip"
	}
	target := filepath.Join(a.stateDir, "updates", manifest.Version, name)
	state.downloading, state.error, state.downloaded = true, "", 0
	a.updatePhase("downloading")
	a.settings.updateStatus = "downloading"
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 30*time.Minute)
		defer cancel()
		err := downloadAppUpdateWithProgress(ctx, manifest.URL, target, manifest.SHA256, func(written, total int64, verifying bool) {
			if a.window != nil {
				a.window.Update(func() { a.updateDownloadProgress(written, total, verifying); state.downloaded = written })
			}
		}, 90*time.Second, 0)
		if a.window == nil {
			return
		}
		a.window.Update(func() {
			state.downloading = false
			if err != nil {
				a.failDesktopUpdate("download", err)
				state.error = appUpdateFailureText(a.nativeLocale(), "updateDownloadFailed", err)
				a.settings.updateStatus, a.settings.updateError = "failed", state.error
				return
			}
			state.ready = true
			a.updatePhase("ready")
			a.settings.updateStatus = "ready"
			state.staged = target
		})
	}()
}

// installAppUpdateAndRestart inspects twice and stops every Host before swapping.
func (a *desktop) installAppUpdateAndRestart() {
	state := &a.appUpdate
	if state.staged == "" || state.installing {
		return
	}
	if !a.flushDraft() {
		return
	}
	current, err := os.Executable()
	if err != nil {
		state.error = err.Error()
		return
	}
	hosts, localActive, locale, staged := a.quitHosts(), a.activeTasksNow(), a.nativeLocale(), state.staged
	manifest := a.pendingAppUpdate
	if manifest == nil {
		return
	}
	release := *manifest
	epoch := shellWindow.beginExclusiveQuit()
	state.installing, state.error = true, ""
	a.updatePhase("installing")
	a.settings.updateStatus = "installing"
	go func() {
		var plan *appBundleUpdatePlan
		shutdownAttempted := false
		var err error
		switch release.Format {
		case "bundle":
			plan, err = prepareAppBundleUpdate(staged, current, release)
		case "app":
			plan, err = prepareAppShellUpdate(staged, current, release)
		default:
			err = validateAppShell(staged, runtime.GOOS, runtime.GOARCH)
		}
		if err == nil {
			err = inspectUpdateTasks(hosts, localActive, locale)
		}
		if err == nil {
			cliManagementOperation.Lock()
			cliManagementOperation.stopping = true
			cliManagementOperation.Unlock()
			a.waitCLIManagement()
			shutdownAttempted = true
			err = a.shutdownHostsForRestart()
			if err != nil {
				err = updatePreparationError("stop-failed", err)
			}
			if err == nil {
				if plan != nil {
					err = startAppBundleUpdateHelper(current, staged, plan)

				} else {
					err = installAppUpdate(staged, current)
				}

			}
		}
		if err != nil {
			if shutdownAttempted {
				a.restoreHostsAfterRestartFailure()
			}
			if plan != nil {
				_ = os.RemoveAll(plan.Prepared)
			}
			shellWindow.releaseExclusiveQuit(epoch)
			cliManagementOperation.Lock()
			cliManagementOperation.stopping = false
			cliManagementOperation.Unlock()
			if a.window != nil {
				a.window.Update(func() {
					state.installing = false
					a.settings.updateStatus = "ready"
					a.updatePhase("ready")
					if !errors.Is(err, errAppUpdateCancelled) {
						a.failDesktopUpdate("install", err)
						state.error = appUpdateFailureText(locale, "updateInstallFailed", err)
					}
				})
			}
			return
		}
		mygo.RunOnMain(func() {
			if plan != nil {
				finishDesktopShutdown(mygo.App.Quit)
			} else {
				finishDesktopShutdown(func() { mygo.App.Relaunch(os.Args[1:]...) })
			}
		})
	}()
}

var errAppUpdateCancelled = errors.New("update cancelled")

// This double inspection detects newly active work but is not an atomic Host lock.
func inspectUpdateTasks(hosts []quitHost, localActive bool, locale string) error {
	first, err := inspectQuitHosts(hosts, quitInspectionDeadline)
	if err != nil {
		return updatePreparationError("tasks-unavailable", fmt.Errorf("%s: %w", nativeDesktopText(locale, "updateTasksUnavailable"), err))
	}
	acceptedActive := first.ActiveTasks || localActive
	if acceptedActive {
		result, err := mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageWarning, Title: desktopProductName, Message: nativeDesktopText(locale, "updateActiveTasks"), Detail: nativeDesktopText(locale, "updateActiveTasksDetail"), Buttons: []string{nativeDesktopText(locale, "updateStopTasks"), nativeDesktopText(locale, "cancel")}, DefaultButton: 1, CancelButton: 1})
		if err != nil {
			return err
		}
		if result.Button != 0 {
			return errAppUpdateCancelled
		}
	}
	second, err := inspectQuitHosts(hosts, quitInspectionDeadline)
	if err != nil {
		return updatePreparationError("tasks-unavailable", fmt.Errorf("%s: %w", nativeDesktopText(locale, "updateTasksUnavailable"), err))
	}
	if second.ActiveTasks && !acceptedActive {
		return updatePreparationError("tasks-changed", errors.New(nativeDesktopText(locale, "updateTasksChanged")))
	}
	return nil
}

func appUpdateFailureText(locale, key string, _ error) string {
	return nativeDesktopText(locale, key)
}

// appUpdateDialog is the shell-owned update prompt. A mandatory update has no
// dismiss path; an ordinary one can be postponed.
func (a *desktop) appUpdateDialog(c *ui.Context) {
	state := &a.appUpdate
	mandatory := state.mandatory || a.updateContract.policy.Blocking
	if !state.show && !mandatory {
		return
	}
	open := true
	ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .55))
		w, h := c.Size()
		width := float32(420)
		if mandatory && a.updateContract.policy.Page != "" {
			width = 480
		}
		panel.Column().Width(min(width, w-32)).MaxHeight(h-32).Padding(20).Gap(12).Radius(16).
			Background(c.Theme().Surface).Border(.5, c.Theme().Border)
		locale := a.settings.locale
		if officialLanguageID(locale) == "" {
			locale = c.Locale()
		}
		text := func(key string) string { return nativeDesktopText(locale, key) }
		title := text("updateTitle")
		if mandatory {
			title = text("mandatoryTitle")
		}
		panel.Children(func() {
			appText(c, title).FontSize(18).FontWeight(600).Shrink(0)
			small(c, strings.ReplaceAll(text("updateAvailable"), "{version}", state.version)).FontSize(13).Shrink(0)
			// Long policy text and release notes must not push the update or
			// restart decisions beyond the window. Keep their full text readable.
			if a.updateContract.policy.Title != "" || a.updateContract.policy.Detail != "" ||
				a.updateContract.policyConfigError != "" || a.updateContract.policy.Error != "" ||
				state.message != "" || state.notes != "" || state.error != "" {
				// A new failure must be visible even after scrolling to the
				// last release note. Preserve the offset on ordinary repaints.
				ui.Scroll(c.Key("update-details:" + state.error)).FillWidth().MinHeight(0).KeepScrollbars(true).Focusable().Label(title).Children(func() {
					ui.Column(c).FillWidth().Padding(0, 8, 0, 0).Gap(12).Children(func() {
						if state.error != "" {
							appText(c, state.error).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Danger)
						}
						if a.updateContract.policy.Title != "" {
							appText(c, a.updateContract.policy.Title).FontSize(14).FontWeight(600)
						}
						if a.updateContract.policy.Detail != "" {
							appText(c, a.updateContract.policy.Detail).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted)
						}
						if a.updateContract.policyConfigError != "" {
							appText(c, "强制更新策略配置无效："+a.updateContract.policyConfigError).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Danger)
						}
						if a.updateContract.policy.Error != "" {
							appText(c, "强制更新策略暂不可用").FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Danger)
						}
						if state.message != "" {
							appText(c, state.message).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted)
						}
						if state.notes != "" {
							appText(c, state.notes).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted)
						}
					})
				})
			}
			switch {
			case state.installing:
				small(c, text("updateInstalling")).FontSize(12)
			case state.downloading:
				small(c, fmt.Sprintf("%s · %d KB", text("updateDownloadInProgress"), state.downloaded/1024)).FontSize(12)
			case state.ready:
				small(c, text("updateDownloadedDetail")).FontSize(12)
			}
			ui.Row(c).FillWidth().Shrink(0).Wrap().Gap(8).Justify(ui.End).Children(func() {
				if mandatory {
					if ui.Button(c, "刷新").Clicked() {
						if err := a.mandatoryUpdateAction("refresh", "", 0); err != nil {
							state.error = err.Error()
						}
					}
					if a.updateContract.policy.Page != "" {
						if ui.Button(c, "打开说明").Clicked() {
							if err := a.mandatoryUpdateAction("page", "", 0); err != nil {
								state.error = err.Error()
							}
						}
						if ui.Button(c, "复制链接").Clicked() {
							if err := a.mandatoryUpdateAction("copy", "", 0); err != nil {
								state.error = err.Error()
							}
						}
					}
					if state.ready {
						revision := uint64(0)
						if a.updateContract.confirmation != nil {
							revision = a.updateContract.confirmation.Revision
						}
						if !state.installing && ui.Button(c, "安装并重启").Clicked() {
							if err := a.mandatoryUpdateAction("install", state.version, revision); err != nil {
								state.error = err.Error()
							}
						}
					} else if !state.downloading && !state.installing {
						if ui.Button(c, text("updateDownload")).Clicked() {
							if err := a.mandatoryUpdateAction("download", state.version, 0); err != nil {
								state.error = err.Error()
							}
						}
					}
					if a.updateContract.confirmation != nil && a.updateContract.confirmation.Active && !state.installing && ui.Button(c, "稍后").Clicked() {
						if err := a.mandatoryUpdateAction("later", state.version, a.updateContract.confirmation.Revision); err != nil {
							state.error = err.Error()
						}
					}
				} else {
					if !state.mandatory && !state.downloading && !state.installing {
						if ui.Button(c, text("later")).Clicked() {
							state.show = false
						}
					}
					switch {
					case state.ready:
						if !state.installing && ui.Button(c, text("installAndRestart")).Clicked() {
							a.installAppUpdateAndRestart()
						}
					case !state.downloading:
						if ui.Button(c, text("updateDownload")).Clicked() {
							a.startAppUpdateDownload()
						}
					}
				}
			})
		})
	})
	if !open && !mandatory {
		state.show = false
	}
}

func validAppShellBuildPath(path string) bool {
	// `go build ./cmd/dsh-mygo` records the package path; older
	// single-package builds recorded only the module path.
	return path == "dsh-mygo" || path == "dsh-mygo/cmd/dsh-mygo"
}

func validateAppShell(path, platform, arch string) error {
	info, err := buildinfo.ReadFile(path)
	if err != nil || !validAppShellBuildPath(info.Path) {
		return errors.New("update is not a DSH-MyGo application binary; installers are not shell updates")
	}
	settings := make(map[string]string)
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}
	if settings["GOOS"] != platform || settings["GOARCH"] != arch {
		return errors.New("application binary target does not match this installation")
	}
	return nil
}

func appBundlePaths(platform string) (string, string) {
	if platform == "darwin" {
		return filepath.Join("Contents", "MacOS", "DSH-MyGo"), filepath.Join("Contents", "Resources", "runtime")
	}
	return "DSH-MyGo.exe", "runtime"
}

func validateAppBundle(root, platform, arch string) error {
	executable, runtimePath := appBundlePaths(platform)
	if err := validateAppShell(filepath.Join(root, executable), platform, arch); err != nil {
		return err
	}
	runtimePath = filepath.Join(root, runtimePath)
	var metadata struct {
		Product        string
		Target         string
		RuntimeVersion string
	}
	data, err := os.ReadFile(filepath.Join(runtimePath, "mygo-runtime.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &metadata); err != nil {
		return err
	}
	if metadata.Product != desktopProductName || metadata.Target != platform+"-"+arch || metadata.RuntimeVersion == "" {
		return errors.New("bundle runtime metadata does not match the application target")
	}
	for _, path := range []string{filepath.Join(runtimePath, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js"), filepath.Join(runtimePath, "package.json")} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("bundle runtime file is missing: %s", path)
		}
	}
	node := filepath.Join(runtimePath, "node", "bin", "node")
	if platform == "windows" {
		binary, err := pe.Open(node + ".exe")
		if err != nil {
			return fmt.Errorf("invalid bundled Node: %w", err)
		}
		defer binary.Close()
		if binary.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || arch != "amd64" {
			return errors.New("bundled Windows Node architecture mismatch")
		}
	} else if platform == "darwin" {
		binary, err := macho.Open(node)
		if err != nil {
			return fmt.Errorf("invalid bundled Node: %w", err)
		}
		defer binary.Close()
		expected := macho.CpuAmd64
		if arch == "arm64" {
			expected = macho.CpuArm64
		}
		if binary.Cpu != expected {
			return errors.New("bundled macOS Node architecture mismatch")
		}
		if _, err := os.Stat(filepath.Join(root, "Contents", "Info.plist")); err != nil {
			return err
		}
	} else {
		return errors.New("unsupported bundle update platform")
	}
	return nil
}

type appUpdateContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r appUpdateContextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

func extractAppBundle(archivePath, destination string) error {
	return extractAppBundleContext(context.Background(), archivePath, destination)
}

func extractAppBundleContext(ctx context.Context, archivePath, destination string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer archive.Close()
	if len(archive.File) > 200000 {
		return errors.New("update bundle has too many entries")
	}
	var total uint64
	seen := make(map[string]bool)
	for _, file := range archive.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := strings.TrimSuffix(file.Name, "/")
		if name == "" || strings.ContainsAny(name, "\\:") || !filepath.IsLocal(filepath.FromSlash(name)) {
			return fmt.Errorf("unsafe bundle path: %s", file.Name)
		}
		key := strings.ToLower(filepath.Clean(name))
		if seen[key] {
			return fmt.Errorf("duplicate bundle path: %s", file.Name)
		}
		seen[key] = true
		total += file.UncompressedSize64
		if file.UncompressedSize64 > 1<<30 || total > 8<<30 {
			return errors.New("update bundle exceeds its extraction size limit")
		}
		path := filepath.Join(destination, filepath.FromSlash(name))
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0755); err != nil {
				return err
			}
			continue
		}
		if !file.Mode().IsRegular() {
			return fmt.Errorf("bundle contains a link or special file: %s", file.Name)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		input, err := file.Open()
		if err != nil {
			return err
		}
		mode := file.Mode().Perm()&0755 | 0600
		output, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			input.Close()
			return err
		}
		_, copyErr := io.Copy(output, io.LimitReader(appUpdateContextReader{ctx: ctx, reader: input}, int64(file.UncompressedSize64)+1))
		inputErr, syncErr, closeErr := input.Close(), output.Sync(), output.Close()
		if err := errors.Join(copyErr, inputErr, syncErr, closeErr); err != nil {
			return err
		}
	}
	return nil
}

type appBundleUpdatePlan struct {
	Format           string                 `json:",omitempty"`
	RequireReady     bool                   `json:",omitempty"`
	ShellFiles       []appShellReplacedFile `json:",omitempty"`
	Product          string
	Target           string
	Version          string
	ParentPID        int
	Root             string
	Stage            string
	Prepared         string
	Backup           string
	Args             []string
	WorkingDirectory string
	ResultPath       string
	Recovery         string `json:"-"`
	// Carried names the old root's top-level entries the bundle does not ship
	// (portable data, an installer's uninstaller, user files); the helper sets
	// it when it moves them into the new root, so a rollback can return them.
	Carried []string `json:",omitempty"`
}

func prepareAppBundleUpdate(staged, current string, manifest appUpdateManifest) (_ *appBundleUpdatePlan, failure error) {
	if manifest.Target != runtime.GOOS+"-"+runtime.GOARCH {
		return nil, errors.New("update bundle target mismatch")
	}
	root := filepath.Dir(current)
	if runtime.GOOS == "darwin" {
		root = filepath.Clean(filepath.Join(root, "..", ".."))
		if !strings.HasSuffix(root, ".app") {
			return nil, errors.New("bundle updates require an installed .app")
		}
	} else if !strings.EqualFold(filepath.Base(current), "DSH-MyGo.exe") {
		return nil, errors.New("bundle updates require an installed DSH-MyGo.exe")
	}
	if err := validateAppBundle(root, runtime.GOOS, runtime.GOARCH); err != nil {
		return nil, fmt.Errorf("current installation is not a complete desktop bundle: %w", err)
	}
	stage, err := os.MkdirTemp(filepath.Dir(root), ".DSH-MyGo-update-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if failure != nil {
			_ = os.RemoveAll(stage)
		}
	}()
	if err := extractAppBundle(staged, stage); err != nil {
		return nil, err
	}
	prepared := stage
	if runtime.GOOS == "darwin" {
		prepared = filepath.Join(stage, "DSH-MyGo.app")
	}
	if err := validateAppBundle(prepared, runtime.GOOS, runtime.GOARCH); err != nil {
		return nil, err
	}
	cwd, _ := os.Getwd()
	plan := &appBundleUpdatePlan{Product: desktopProductName, Target: manifest.Target, Version: manifest.Version, ParentPID: os.Getpid(), Root: root, Stage: stage, Prepared: prepared, Backup: root + ".previous-" + filepath.Base(stage), Args: append([]string(nil), os.Args[1:]...), WorkingDirectory: cwd, RequireReady: true}
	return plan, nil
}

func validateAppBundlePlan(plan *appBundleUpdatePlan) error {
	if plan.Product != desktopProductName || plan.Target != runtime.GOOS+"-"+runtime.GOARCH || !validAppUpdateVersion(plan.Version) || plan.ParentPID < 1 {
		return errors.New("invalid bundle update plan")
	}
	root, stage, prepared := filepath.Clean(plan.Root), filepath.Clean(plan.Stage), filepath.Clean(plan.Prepared)
	if !filepath.IsAbs(root) || !filepath.IsAbs(stage) || root == filepath.Dir(root) || filepath.Dir(stage) != filepath.Dir(root) || !strings.HasPrefix(filepath.Base(stage), ".DSH-MyGo-update-") {
		return errors.New("bundle replacement must stay in the installation parent directory")
	}
	expected := stage
	if runtime.GOOS == "darwin" {
		expected = filepath.Join(stage, "DSH-MyGo.app")
	}
	if prepared != expected || plan.Backup != root+".previous-"+filepath.Base(stage) {
		return errors.New("invalid prepared bundle or backup path")
	}
	if _, err := os.Lstat(plan.Backup); !errors.Is(err, os.ErrNotExist) {
		return errors.New("bundle backup path already exists")
	}
	if plan.Format == "app" {
		return validateAppShellPayload(prepared)
	}
	if plan.Format != "" && plan.Format != "bundle" {
		return errors.New("unsupported update plan format")
	}
	return validateAppBundle(prepared, runtime.GOOS, runtime.GOARCH)
}

func applyAppBundleUpdate(plan *appBundleUpdatePlan) error {
	if err := validateAppBundlePlan(plan); err != nil {
		return err
	}
	if plan.Format == "app" {
		var err error
		plan.ShellFiles, err = replaceAppShellFiles(plan.Prepared, plan.Root, plan.Backup)
		return err
	}
	if err := os.Rename(plan.Root, plan.Backup); err != nil {
		return fmt.Errorf("cannot back up installed bundle: %w", err)
	}
	if err := os.Rename(plan.Prepared, plan.Root); err != nil {
		return errors.Join(fmt.Errorf("cannot activate update bundle: %w", err), os.Rename(plan.Backup, plan.Root))
	}
	// The backup is deleted after a successful launch, so everything the bundle
	// does not ship moves into the new root first: DSH-MyGo-data of a portable
	// install, the installer's Uninstall.exe, files the user put there.
	carried, err := installEntriesMissingFrom(plan.Backup, plan.Root)
	if err == nil {
		err = moveInstallEntries(plan.Backup, plan.Root, carried)
	}
	if err != nil {
		return errors.Join(fmt.Errorf("cannot keep installation files: %w", err), os.Rename(plan.Root, plan.Prepared), os.Rename(plan.Backup, plan.Root))
	}
	plan.Carried = carried
	return nil
}

func rollbackAppBundleUpdate(plan *appBundleUpdatePlan) error {
	if plan.Format == "app" {
		return restoreAppShellFiles(plan.Root, plan.Backup, plan.ShellFiles)
	}
	if err := moveInstallEntries(plan.Root, plan.Backup, plan.Carried); err != nil {
		return err
	}
	if err := os.Rename(plan.Root, plan.Prepared); err != nil {
		return err
	}
	return os.Rename(plan.Backup, plan.Root)
}

// installEntriesMissingFrom lists the top-level entries of from that to does
// not have.
func installEntriesMissingFrom(from, to string) ([]string, error) {
	entries, err := os.ReadDir(from)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, entry := range entries {
		if _, err := os.Lstat(filepath.Join(to, entry.Name())); errors.Is(err, os.ErrNotExist) {
			missing = append(missing, entry.Name())
		} else if err != nil {
			return nil, err
		}
	}
	return missing, nil
}

// moveInstallEntries moves the named entries and, when one cannot move, puts
// the ones already moved back.
func moveInstallEntries(from, to string, names []string) error {
	for i, name := range names {
		if err := os.Rename(filepath.Join(from, name), filepath.Join(to, name)); err != nil {
			for _, moved := range names[:i] {
				err = errors.Join(err, os.Rename(filepath.Join(to, moved), filepath.Join(from, moved)))
			}
			return err
		}
	}
	return nil
}

// Keep the helper outside both the installation and its update-download cache:
// the replacement prunes that cache during startup, before acknowledging health.
func updateHelperDir(staged, root string) (string, error) {
	return os.MkdirTemp("", "DSH-MyGo-update-")
}

// pruneAppUpdateDownloads removes staged downloads for versions this build has
// already reached; each holds a whole bundle and a copy of the helper.
func pruneAppUpdateDownloads(stateDir, current string) {
	if current == "" || current == "dev" {
		return
	}
	dir := filepath.Join(stateDir, "updates")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() && validAppUpdateVersion(entry.Name()) && compareAppVersions(entry.Name(), current) <= 0 {
			_ = os.RemoveAll(filepath.Join(dir, entry.Name()))
		}
	}
}

func launchAppBundle(plan *appBundleUpdatePlan) error {
	executable, _ := appBundlePaths(runtime.GOOS)
	command := exec.Command(filepath.Join(plan.Root, executable), plan.Args...)
	if runtime.GOOS == "darwin" {
		command = exec.Command("/usr/bin/open", append([]string{"-n", plan.Root, "--args"}, plan.Args...)...)
	}
	if info, err := os.Stat(plan.WorkingDirectory); err == nil && info.IsDir() {
		command.Dir = plan.WorkingDirectory
	} else {
		command.Dir = filepath.Dir(plan.Root)
	}
	command.SysProcAttr = hiddenCommandAttr()
	command.Env = appUpdateChildEnv("", "", plan.Recovery)
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

func startAppBundleUpdateHelper(current, staged string, plan *appBundleUpdatePlan) error {
	if err := validateAppBundlePlan(plan); err != nil {
		return err
	}
	helperDir, err := updateHelperDir(staged, plan.Root)
	if err != nil {
		return err
	}
	helper, err := os.CreateTemp(helperDir, "DSH-MyGo-update-helper-*.exe")
	if err != nil {
		return err
	}
	helperPath := helper.Name()
	if err := helper.Close(); err != nil {
		return err
	}
	if err := copyFileContents(current, helperPath); err != nil {
		return err
	}
	planPath := helperPath + ".plan.json"
	plan.ResultPath = helperPath + ".result.json"
	data, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	if err := os.WriteFile(planPath, data, 0600); err != nil {
		return err
	}
	command := exec.Command(helperPath, "--dsh-mygo-update-helper", planPath)
	command.Dir = helperDir
	command.SysProcAttr = hiddenCommandAttr()
	if err := command.Start(); err != nil {
		return err
	}
	defer command.Process.Release()
	readyPath := planPath + ".ready"
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Stat(readyPath); err == nil {
			return nil
		}
		if data, err := os.ReadFile(plan.ResultPath); err == nil {
			return fmt.Errorf("bundle update helper failed: %s", data)
		}
		select {
		case <-deadline.C:
			_ = command.Process.Kill()
			_, _ = command.Process.Wait()
			return errors.New("bundle update helper did not become ready")
		case <-tick.C:
		}
	}
}

// The helper starts before normal application flags and never opens a window.
func runAppBundleUpdateHelper(args []string) (bool, error) {
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintln(os.Stdout, appVersion)
		return true, nil
	}
	if len(args) == 0 || args[0] != "--dsh-mygo-update-helper" {
		return false, nil
	}
	if len(args) != 2 {
		return true, errors.New("update helper requires its plan")
	}
	data, err := os.ReadFile(args[1])
	if err != nil {
		return true, err
	}
	if len(data) > 1<<20 {
		return true, errors.New("update plan is too large")
	}
	var plan appBundleUpdatePlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return true, err
	}
	if plan.ParentPID == os.Getpid() || !filepath.IsAbs(plan.ResultPath) || filepath.Dir(plan.ResultPath) != filepath.Dir(args[1]) {
		return true, errors.New("invalid update helper parent or result path")
	}
	writeResult := func(failure error) {
		result := map[string]any{"version": plan.Version, "installed": failure == nil, "time": time.Now().UTC().Format(time.RFC3339)}
		if failure != nil {
			result["error"] = failure.Error()
		}
		if result, err := json.Marshal(result); err == nil {
			_ = os.WriteFile(plan.ResultPath, result, 0600)
		}
	}
	if err := validateAppBundlePlan(&plan); err != nil {
		writeResult(err)
		return true, err
	}
	if err := os.WriteFile(args[1]+".ready", []byte("ready"), 0600); err != nil {
		writeResult(err)
		return true, err
	}
	if err := waitForAppUpdateParent(plan.ParentPID, 2*time.Minute); err != nil {
		writeResult(err)
		return true, err
	}
	if err := applyAppBundleUpdate(&plan); err != nil {
		plan.Recovery = err.Error()
		writeResult(err)
		_ = launchAppBundle(&plan)
		return true, err
	}
	if err := launchUpdatedAppAndWait(&plan, time.Minute); err != nil {
		rollbackErr := rollbackAppBundleUpdate(&plan)
		failure := errors.Join(err, rollbackErr)
		plan.Recovery = failure.Error()
		writeResult(failure)
		if rollbackErr == nil {
			_ = launchAppBundle(&plan)
		} else {
			reportStartupError(fmt.Errorf("application update could not be restored; previous files are in %s: %w", plan.Backup, failure))
		}
		return true, failure
	}
	writeResult(nil)
	_ = os.RemoveAll(plan.Backup)
	_ = os.RemoveAll(plan.Stage)
	_ = os.Remove(args[1])
	_ = os.Remove(args[1] + ".ready")
	return true, nil
}
