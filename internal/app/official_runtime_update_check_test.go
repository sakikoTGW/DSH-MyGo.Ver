package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeUpdateChannelSwitchIgnoresPriorCheck(t *testing.T) {
	previousURL := defaultAppUpdateURL
	defaultAppUpdateURL = ""
	t.Cleanup(func() { defaultAppUpdateURL = previousURL })
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "")

	for _, tc := range []struct {
		name   string
		latest string
		err    error
	}{
		{name: "late stable release", latest: "1.2.0"},
		{name: "late network failure", err: errors.New("stable feed unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := settingsUpdatesFixture(t)
			a.settings.updateChannel = updateChannelStable
			a.settings.updateStatus = "checking"
			generation := a.appUpdate.checkGeneration

			// Complete the old request only after the user has selected another feed.
			a.setUpdateChannel(updateChannelNightly)
			a.completeRuntimeUpdateCheck(generation, tc.latest, tc.err)

			if a.updateChannel() != updateChannelNightly {
				t.Fatal("the channel selection was not retained")
			}
			if a.settings.updateStatus != "" || a.settings.updateLatest != "" || a.settings.updateError != "" {
				t.Fatalf("the previous channel changed the new channel's update state: status=%q latest=%q error=%q",
					a.settings.updateStatus, a.settings.updateLatest, a.settings.updateError)
			}
		})
	}
}

func TestRuntimeUpdateCurrentChannelCompletesCheck(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"version":"1.0.0"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, latest, want string
		err                error
	}{
		{name: "new release", latest: "1.1.0", want: "available"},
		{name: "already current", latest: "1.0.0", want: "latest"},
		{name: "network failure", err: errors.New("feed unavailable"), want: "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := settingsUpdatesFixture(t)
			a.runtimeDir = root
			a.settings.updateStatus = "checking"
			a.completeRuntimeUpdateCheck(a.appUpdate.checkGeneration, tc.latest, tc.err)
			if a.settings.updateStatus != tc.want {
				t.Fatalf("current channel status = %q, want %q", a.settings.updateStatus, tc.want)
			}
			if tc.err == nil && a.settings.updateLatest != tc.latest {
				t.Fatalf("current channel release = %q, want %q", a.settings.updateLatest, tc.latest)
			}
			if tc.err != nil && a.settings.updateError != tc.err.Error() {
				t.Fatalf("current channel failure = %q, want %q", a.settings.updateError, tc.err.Error())
			}
		})
	}
}

func TestRuntimeUpdateComparesPublishedVersionToRuntime(t *testing.T) {
	for _, tc := range []struct{ current, published, want string }{
		{"2.0.0", "1.9.0", "latest"},
		{"1.0.0-rc.10", "1.0.0-rc.5", "latest"},
		{"1.0.0-rc.5", "1.0.0-rc.10", "available"},
		{"1.0.0-rc.10", "1.0.0", "available"},
		{"1.0.0", "1.0.0-rc.10", "latest"},
		{"1.0.0+first", "1.0.0+second", "latest"},
		{"", "2.0.0", "failed"},
		{"dev", "2.0.0", "failed"},
	} {
		t.Run(tc.current+"_"+tc.published, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"version":"`+tc.current+`"}`), 0600); err != nil {
				t.Fatal(err)
			}
			a := settingsUpdatesFixture(t)
			a.runtimeDir = root
			a.completeRuntimeUpdateCheck(a.appUpdate.checkGeneration, tc.published, nil)
			if a.settings.updateStatus != tc.want {
				t.Fatalf("status = %q, want %q", a.settings.updateStatus, tc.want)
			}
		})
	}
}

func TestRuntimeUpdateRejectsInvalidPublishedVersions(t *testing.T) {
	for _, tc := range []struct{ name, version string }{
		{name: "empty", version: ""},
		{name: "dist-tag", version: "latest"},
		{name: "incomplete", version: "1.2"},
		{name: "empty identifier", version: "1.2.3-beta..3"},
		{name: "padded prerelease", version: "1.2.3-beta.01"},
		{name: "dot", version: "."},
		{name: "dot dot", version: ".."},
		{name: "unix traversal", version: "../outside"},
		{name: "windows traversal", version: `..\..\outside`},
		{name: "slash inside version", version: "1.2.3/../../outside"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validatePublishedRuntimeVersion(tc.version); err == nil {
				t.Fatalf("unsafe published version %q was accepted", tc.version)
			}

			a := settingsUpdatesFixture(t)
			a.completeRuntimeUpdateCheck(a.appUpdate.checkGeneration, tc.version, nil)
			if a.settings.updateStatus != "failed" || a.settings.updateLatest != "" || a.settings.updateError == "" {
				t.Fatalf("invalid version entered update state: status=%q latest=%q error=%q",
					a.settings.updateStatus, a.settings.updateLatest, a.settings.updateError)
			}
		})
	}

	if err := validatePublishedRuntimeVersion("1.2.3-beta.1+build.4"); err != nil {
		t.Fatalf("valid npm version rejected: %v", err)
	}
}

func TestDecodePublishedRuntimeVersionRejectsTraversal(t *testing.T) {
	for _, tc := range []struct{ name, payload string }{
		{name: "valid release", payload: `{"version":"1.2.3-beta.1+build.4"}`},
		{name: "unix traversal", payload: `{"version":"../outside"}`},
		{name: "windows traversal", payload: `{"version":"..\\..\\outside"}`},
		{name: "missing version", payload: `{}`},
		{name: "malformed json", payload: `{`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodePublishedRuntimeVersion(strings.NewReader(tc.payload))
			if tc.name == "valid release" {
				if err != nil || got != "1.2.3-beta.1+build.4" {
					t.Fatalf("valid release = %q, err=%v", got, err)
				}
				return
			}
			if err == nil || got != "" {
				t.Fatalf("unsafe payload accepted: version=%q err=%v", got, err)
			}
		})
	}
}

func TestInstallRuntimeUpdateRejectsPathLikeVersion(t *testing.T) {
	previousURL := defaultAppUpdateURL
	defaultAppUpdateURL = ""
	t.Cleanup(func() { defaultAppUpdateURL = previousURL })
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "")

	state := filepath.Join(t.TempDir(), "state")
	a := settingsUpdatesFixture(t)
	a.stateDir = state
	a.settings.updateStatus = "available"
	a.settings.updateLatest = filepath.Join("..", "..", "outside")
	unsafeTarget := a.runtimeInstallDir(a.settings.updateLatest)

	a.installRuntimeUpdate()

	if a.settings.updateStatus != "failed" || a.settings.updateLatest != "" || a.settings.updateError == "" {
		t.Fatalf("unsafe install state = status:%q latest:%q error:%q", a.settings.updateStatus, a.settings.updateLatest, a.settings.updateError)
	}
	if _, err := os.Stat(unsafeTarget); !os.IsNotExist(err) {
		t.Fatalf("unsafe runtime target was created at %q: %v", unsafeTarget, err)
	}
}

func TestInstallRuntimeUpdateRechecksVersionBeforeInstalling(t *testing.T) {
	previousURL := defaultAppUpdateURL
	defaultAppUpdateURL = ""
	t.Cleanup(func() { defaultAppUpdateURL = previousURL })
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "")
	a := settingsUpdatesFixture(t)
	a.runtimeDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(a.runtimeDir, "package.json"), []byte(`{"version":"0.2.2-rc.10"}`), 0600); err != nil {
		t.Fatal(err)
	}
	a.settings.updateStatus, a.settings.updateLatest = "available", "0.2.2-rc.5"
	a.installRuntimeUpdate()
	if a.settings.updateStatus != "latest" || a.settings.updateLatest != "" {
		t.Fatalf("stale update offered a downgrade: %q %q", a.settings.updateStatus, a.settings.updateLatest)
	}
}
