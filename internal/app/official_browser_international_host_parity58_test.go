package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Expected hrefs come from the pinned parseBrowserAddress function, executed in
// .research/evidence/parity58/browser/hosts-oracle.mjs before product changes.
func TestBrowserInternationalHostAddressParity58(t *testing.T) {
	for _, test := range []struct{ name, input, want string }{
		{"chinese", "https://例子.测试/path?q=1#kept", "https://xn--fsqu00a.xn--0zwm56d/path?q=1#kept"},
		{"accented bare host", "BÜCHER.example:443/文档", "https://xn--bcher-kva.example/%E6%96%87%E6%A1%A3"},
		{"nontransitional sharp s", "https://faß.de/", "https://xn--fa-hia.de/"},
		{"width and ideographic dot", "https://ｅｘａｍｐｌｅ。ｃｏｍ/", "https://example.com/"},
		{"escaped unicode", "https://%E4%BE%8B%E5%AD%90.%E6%B5%8B%E8%AF%95/", "https://xn--fsqu00a.xn--0zwm56d/"},
		{"escaped ascii", "https://%65xample.com:443/", "https://example.com/"},
		{"leading hyphen remains allowed", "https://-example.com/", "https://-example.com/"},
		{"underscore remains allowed", "https://sub_domain.example/", "https://sub_domain.example/"},
		{"symbol domain", "https://☃.example/", "https://xn--n3h.example/"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, failure := browserPanelAddress(test.input)
			if failure != "" || got != test.want {
				t.Fatalf("address=%q failure=%q, want pinned href=%q", got, failure, test.want)
			}
			if again, failure := browserPanelAddress(got); failure != "" || again != got {
				t.Fatalf("checkpoint changed on reparse: address=%q failure=%q", again, failure)
			}
		})
	}
}

func TestBrowserInternationalHostRefusalsParity58(t *testing.T) {
	for _, input := range []string{
		"https://xn--/", "https://a\u200db.example/", "https://%C0%AF.example/",
		"https://ex%2Fample.com/", "https://example.com%23blocked/",
	} {
		t.Run(input, func(t *testing.T) {
			if got, failure := browserPanelAddress(input); got != "" || failure != browserFailureInvalid {
				t.Fatalf("address=%q failure=%q, want pinned invalid refusal", got, failure)
			}
		})
	}
}

// The production native input, Go button and checkpoint run here; the external
// page is only a navigation recorder. No native window or network is created.
func TestBrowserInternationalHostNativeNavigationParity58(t *testing.T) {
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
	const raw = "https://例子.测试/path?q=1#kept"
	const canonical = "https://xn--fsqu00a.xn--0zwm56d/path?q=1#kept"
	browserNoticeParityFillAddress(t, view, raw)
	browserInternationalHostImage58(t, view, "01-entered")
	if err := view.Click("前往"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	browserInternationalHostImage58(t, view, "02-navigated")
	if len(page.loads) != 1 || page.URL() != canonical || tab.browser.target != canonical || tab.browser.address != canonical || tab.browser.restoreURL != canonical || tab.browser.restoreTitle != "xn--fsqu00a.xn--0zwm56d" {
		t.Fatalf("native Go did not send and checkpoint the official address: loads=%v address=%q checkpoint=%q title=%q", page.loads, tab.browser.address, tab.browser.restoreURL, tab.browser.restoreTitle)
	}
	browserNoticeParityFillAddress(t, view, "https://a\u200db.example/")
	if err := view.Click("前往"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	browserInternationalHostImage58(t, view, "03-refused")
	if len(page.loads) != 1 || tab.browser.target != canonical || tab.browser.restoreURL != canonical || !view.HasText("这个地址无效或过长。") {
		t.Fatalf("invalid international host changed navigation or lost refusal: loads=%v target=%q texts=%v", page.loads, tab.browser.target, view.Texts())
	}
}

func TestBrowserInternationalHostCheckpointMigrationParity58(t *testing.T) {
	for _, test := range []struct{ old, want string }{
		{"https://%E4%BE%8B%E5%AD%90.%E6%B5%8B%E8%AF%95/path?q=1#kept", "https://xn--fsqu00a.xn--0zwm56d/path?q=1#kept"},
		{"https://fa%C3%9F.de/path", "https://xn--fa-hia.de/path"},
	} {
		t.Run(test.old, func(t *testing.T) {
			a, owner, id, path, before := browserPortLegacySnapshot(t, test.old)
			restored := &rightbarPanelState{project: owner.project, session: owner.session}
			if !a.restoreRightbarPanel(restored) {
				t.Fatalf("legacy international-host layout could not restore: %s", a.storageError)
			}
			tab := restored.record(string(id))
			if tab == nil || tab.browser.restoreURL != test.want || tab.browser.restoreTitle != "Kept document title" || tab.browser.page != nil || tab.browser.view != nil || restored.minter.Used() != owner.minter.Used() {
				t.Fatalf("legacy address lost its canonical host, title or no-navigation behavior: %+v", tab)
			}
			unchanged, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(unchanged, before) {
				t.Fatalf("restoring changed the saved layout file: %v", err)
			}
		})
	}
}

func browserInternationalHostImage58(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_HOST58_EVIDENCE")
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
