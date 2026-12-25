package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestReleaseShellValidationAcceptsBuiltCommandPackage(t *testing.T) {
	for _, path := range []string{"dsh-mygo", "dsh-mygo/cmd/dsh-mygo"} {
		if !validAppShellBuildPath(path) {
			t.Fatalf("built shell path %q was rejected", path)
		}
	}
	for _, path := range []string{"", "other", "dsh-mygo/cmd/other", "evil/dsh-mygo/cmd/dsh-mygo"} {
		if validAppShellBuildPath(path) {
			t.Fatalf("foreign shell path %q was accepted", path)
		}
	}
}

func TestReleaseManifestAcceptsGitHubReleaseAssetContentType(t *testing.T) {
	body := []byte(`{"product":"DSH-MyGo","version":"1.2.3","format":"bundle","target":"` + runtime.GOOS + "-" + runtime.GOARCH + `","url":"https://example.invalid/DSH-MyGo.zip","sha256":"` + strings.Repeat("a", 64) + `"}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(body)
	}))
	defer server.Close()
	manifest, err := fetchAppUpdateManifest(context.Background(), server.URL)
	if err != nil || manifest.Version != "1.2.3" {
		t.Fatalf("GitHub asset content type rejected: %+v / %v", manifest, err)
	}
}

func TestReleaseManifestAcceptsPowerShellUTF8BOM(t *testing.T) {
	body := []byte("\xef\xbb\xbf" + `{"product":"DSH-MyGo","version":"1.2.3","format":"bundle","target":"` + runtime.GOOS + "-" + runtime.GOARCH + `","url":"https://example.invalid/DSH-MyGo.zip","sha256":"` + strings.Repeat("a", 64) + `"}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer server.Close()
	manifest, err := fetchAppUpdateManifest(context.Background(), server.URL)
	if err != nil || manifest.Version != "1.2.3" || manifest.Format != "bundle" {
		t.Fatalf("Windows PowerShell UTF-8 feed rejected: %+v / %v", manifest, err)
	}
}

func TestReleaseBuiltBundleAndManifestAreConsumable(t *testing.T) {
	root := os.Getenv("DSH_MYGO_TEST_PACKAGED_BUNDLE")
	manifestPath := os.Getenv("DSH_MYGO_TEST_PACKAGED_MANIFEST")
	if root == "" || manifestPath == "" {
		t.Skip("set packaged bundle and manifest paths to validate builder output")
	}
	if err := validateAppBundle(root, runtime.GOOS, runtime.GOARCH); err != nil {
		t.Fatalf("actual release builder output cannot be installed: %v", err)
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	// Publishing supplies the download URL; preserve the builder bytes, including any BOM.
	end := strings.LastIndexByte(string(data), '}')
	if end < 0 {
		t.Fatal("builder output is not a JSON object")
	}
	data = append(data[:end], []byte(",\"url\":\"https://example.invalid/DSH-MyGo.zip\"}")...)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	defer server.Close()
	manifest, err := fetchAppUpdateManifest(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("actual release builder manifest cannot be consumed by updater: %v", err)
	}
	if manifest.Product != desktopProductName || manifest.Target != runtime.GOOS+"-"+runtime.GOARCH || manifest.Format != "bundle" {
		t.Fatalf("builder output identifies the wrong product or target: %+v", manifest)
	}
}
