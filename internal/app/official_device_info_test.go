package app

import (
	"net/url"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFeedbackDeviceInfoContract(t *testing.T) {
	got := formatFeedbackDeviceInfo(feedbackDeviceDescription{platform: "win32", os: "10.0.26100", arch: "x64", cpu: "Fixture CPU", physicalMemoryBytes: 17179869184})
	want := "platform=win32; os=10.0.26100; app_arch=x64; cpu=Fixture CPU; memory_gib=16.0"
	if got != want {
		t.Fatalf("device description = %q, want %q", got, want)
	}
	if got := formatFeedbackDeviceInfo(feedbackDeviceDescription{platform: "win32", arch: "arm64"}); got != "platform=win32; app_arch=arm64" {
		t.Fatalf("unavailable optional fields were not omitted: %q", got)
	}
	description := readFeedbackDeviceInfo()
	if !strings.Contains(description, "platform=") || !strings.Contains(description, "app_arch=") {
		t.Fatalf("native description lacks known fields: %q", description)
	}
	allowed := map[string]bool{"platform": true, "os": true, "app_arch": true, "cpu": true, "memory_gib": true}
	for _, field := range strings.Split(description, "; ") {
		name, value, ok := strings.Cut(field, "=")
		if !ok || !allowed[name] || value == "" {
			t.Fatalf("unexpected or empty native field: %q", field)
		}
	}
	if runtime.GOOS == "windows" && !strings.HasPrefix(description, "platform=win32; ") {
		t.Fatal("Windows did not use the official platform name")
	}
}

func TestFeedbackMenuCarriesNativeDeviceDescription(t *testing.T) {
	opened := externalOpenSpy(t, nil)
	a := accountTestDesktop()
	a.account.loaded = true
	a.account.view = &accountView{Status: "signed-out"}
	a.account.menuOpen = true
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Width(180).Children(func() { a.accountFooter(c, true) })
	}, 640, 480)
	view.Frame()
	saveAccountNoticeFrame(t, view, "feedback-menu-device-info")
	if err := view.Click("意见反馈"); err != nil {
		t.Fatal(err)
	}
	if len(*opened) != 1 {
		t.Fatalf("feedback clicked %d destinations", len(*opened))
	}
	u, err := url.Parse((*opened)[0])
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme != "https" || u.Host != "trtgsjkv6r.feishu.cn" || q.Get("hide_device_info") != "1" || q.Get("prefill_device_info") != readFeedbackDeviceInfo() {
		t.Fatalf("actual feedback URL did not carry the native description: %s", u.Redacted())
	}
	for _, sensitive := range []string{"username", "hostname", "serial", "key"} {
		if q.Has(sensitive) || q.Has("prefill_"+sensitive) {
			t.Fatalf("feedback included forbidden field %s", sensitive)
		}
	}
	if a.account.menuOpen {
		t.Fatal("feedback click did not close account menu")
	}
}
