package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Expected hrefs come from the pinned alpha.2 parseBrowserAddress oracle at
// .research/evidence/parity60/browser/ipv6-oracle.json (commit 4b399c39...).
func TestBrowserSpecialIPv6AddressParity60(t *testing.T) {
	for _, test := range []struct {
		name, input, want string
	}{
		{"expanded-uppercase", "http://[2001:0DB8:0000:0000:0000:0000:0000:0001]/a", "http://[2001:db8::1]/a"},
		{"first-longest-zero-run", "http://[2001:db8:0:0:1:0:0:1]/", "http://[2001:db8::1:0:0:1]/"},
		{"mapped-dotted-hex-tail", "http://[::ffff:192.0.2.1]/", "http://[::ffff:c000:201]/"},
		{"mapped-dotted-tail", "http://[::192.0.2.1]/", "http://[::c000:201]/"},
		{"unspecified", "http://[::]/", "http://[::]/"},
		{"loopback", "http://[::1]/", "http://[::1]/"},
		{"trailing-compression", "http://[2001:db8:0:0:0:0:0:0]/", "http://[2001:db8::]/"},
		{"no-consecutive-zero", "http://[2001:db8:1:2:3:4:5:6]/", "http://[2001:db8:1:2:3:4:5:6]/"},
		{"single-zero-not-compressed", "http://[2001:db8:0:1:2:3:4:5]/", "http://[2001:db8:0:1:2:3:4:5]/"},
		{"explicit-port", "http://[FE80::ABCD]:00080/", "http://[fe80::abcd]/"},
		{"bare-host-port", "[2001:DB8::1]:8080/path", "https://[2001:db8::1]:8080/path"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, failure := browserPanelAddress(test.input)
			if failure != "" || got != test.want {
				t.Fatalf("address=%q failure=%q, want pinned IPv6 href=%q", got, failure, test.want)
			}
			if again, failure := browserPanelAddress(got); failure != "" || again != got {
				t.Fatalf("canonical IPv6 address changed on reparse: %q, %q", again, failure)
			}
		})
	}
}

func TestBrowserSpecialIPv6RefusalsParity60(t *testing.T) {
	for _, input := range []string{
		"http://[fe80::1%25eth0]/",
		"http://[fe80::1%eth0]/",
		"http://[2001:::1]/",
		"http://[2001:db8::1::1]/",
		"http://[1:2:3:4:5:6:7:8:9]/",
		"http://[::ffff:192.0.2.999]/",
		"http://[::ffff:192.0.2.1]:65536/",
	} {
		t.Run(input, func(t *testing.T) {
			if got, failure := browserPanelAddress(input); got != "" || failure != browserFailureInvalid {
				t.Fatalf("address=%q failure=%q, want pinned IPv6 invalid refusal", got, failure)
			}
		})
	}
}

// The native address field, Go button and refusal retain the previous
// checkpoint; the page is a recorder, so this test creates no window or network.
func TestBrowserSpecialIPv6NativeNavigationParity60(t *testing.T) {
	a := rightbarFixture(t)
	tab := browserRefreshTab(t, a)
	a.rightbarPanelOwner().selectTab(tab.id)
	page := &browserHostTestPage{}
	tab.browser.page = page
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(c.Theme().Background).Children(func() { browserPanelBody(a, c) })
	}, 1100, 320)
	view.SetLocale("zh-CN")
	view.Frame()
	browserNoticeParityFillAddress(t, view, "http://[2001:0DB8:0000:0000:0000:0000:0000:0001]/a")
	browserSpecialIPv6Image60(t, view, "01-ipv6-input")
	if err := view.Click("前往"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	browserSpecialIPv6Image60(t, view, "02-ipv6-navigated")
	const canonical = "http://[2001:db8::1]/a"
	if len(page.loads) != 1 || page.URL() != canonical || tab.browser.target != canonical || tab.browser.address != canonical || tab.browser.restoreURL != canonical || tab.browser.restoreTitle != "[2001:db8::1]" {
		t.Fatalf("native Go did not canonicalize IPv6: loads=%v url=%q target=%q address=%q checkpoint=%q title=%q", page.loads, page.URL(), tab.browser.target, tab.browser.address, tab.browser.restoreURL, tab.browser.restoreTitle)
	}
	if !tab.browser.adoptTitle("Document title") || tab.browser.restoreTitle != "Document title" {
		t.Fatalf("native title update did not replace the IPv6 fallback: chip=%q checkpoint=%q", tab.browser.title, tab.browser.restoreTitle)
	}
	if !tab.browser.adoptTitle("") || tab.browser.title != "[2001:db8::1]" || tab.browser.restoreTitle != "[2001:db8::1]" {
		t.Fatalf("clearing the native title did not restore the bracketed IPv6 fallback: chip=%q checkpoint=%q", tab.browser.title, tab.browser.restoreTitle)
	}
	browserNoticeParityFillAddress(t, view, "http://[2001:::1]/")
	if err := view.Click("前往"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	browserSpecialIPv6Image60(t, view, "03-ipv6-invalid-refused")
	if len(page.loads) != 1 || tab.browser.target != canonical || tab.browser.restoreURL != canonical || !view.HasText("这个地址无效或过长。") {
		t.Fatalf("invalid IPv6 navigated or lost refusal: loads=%v target=%q checkpoint=%q texts=%v", page.loads, tab.browser.target, tab.browser.restoreURL, view.Texts())
	}
}

func TestBrowserSpecialIPv6CheckpointMigrationParity60(t *testing.T) {
	for _, test := range []struct{ old, want string }{
		{"http://[2001:0DB8:0000:0000:0000:0000:0000:0001]/a", "http://[2001:db8::1]/a"},
		{"http://[::ffff:192.0.2.1]/", "http://[::ffff:c000:201]/"},
	} {
		t.Run(test.old, func(t *testing.T) {
			a, owner, id, path, before := browserPortLegacySnapshot(t, test.old)
			restored := &rightbarPanelState{project: owner.project, session: owner.session}
			if !a.restoreRightbarPanel(restored) {
				t.Fatalf("legacy IPv6 checkpoint could not restore: %s", a.storageError)
			}
			tab := restored.record(string(id))
			if tab == nil || tab.browser.restoreURL != test.want || tab.browser.restoreTitle != "Kept document title" || tab.browser.page != nil || tab.browser.view != nil || restored.minter.Used() != owner.minter.Used() {
				t.Fatalf("legacy IPv6 checkpoint lost canonical URL/title or created a page: %+v", tab)
			}
			unchanged, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(unchanged, before) {
				t.Fatalf("restoring changed the saved layout file: %v", err)
			}
		})
	}
}

func TestBrowserSpecialIPv6CheckpointRejectsInvalidParity60(t *testing.T) {
	for _, input := range []string{
		"http://[fe80::1%25eth0]/",
		"http://[fe80::1%eth0]/",
		"http://[2001:::1]/",
		"http://[2001:db8::1::1]/",
		"http://[1:2:3:4:5:6:7:8:9]/",
		"http://[::ffff:192.0.2.999]/",
	} {
		t.Run(input, func(t *testing.T) {
			a, owner, _, path, before := browserPortLegacySnapshot(t, input)
			restored := &rightbarPanelState{project: owner.project, session: owner.session}
			if a.restoreRightbarPanel(restored) || !restored.persistence.blocked || a.storageError == "" {
				t.Fatalf("invalid IPv6 checkpoint was accepted: %q", input)
			}
			a.persistRightbarPanel(restored)
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(after, before) {
				t.Fatalf("rejected IPv6 checkpoint was rewritten: %v", err)
			}
		})
	}
}

func browserSpecialIPv6Image60(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_BROWSER60_EVIDENCE")
	if directory == "" {
		directory = t.ArtifactDir()
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(directory, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
