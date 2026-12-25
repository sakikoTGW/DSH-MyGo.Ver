//go:build windows && (amd64 || arm64)

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/features/genui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const visualNativeProofChild = "DSH_MYGO_VISUAL_NATIVE_CHILD"

// The isolated child starts the real application loop on the main goroutine;
// ordinary app tests keep their existing TestMain and never open this window.
func init() {
	if os.Getenv(visualNativeProofChild) != "1" {
		return
	}
	if err := runGenuiHTMLNativeProof(os.Getenv("DSH_MYGO_VISUAL_PROOF_DIR")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestGenuiHTMLNativeWebViewLifecycle(t *testing.T) {
	if os.Getenv("DSH_MYGO_VISUAL_NATIVE") != "1" {
		t.Skip("set DSH_MYGO_VISUAL_NATIVE=1 for the isolated real WebView2/native lifecycle proof")
	}
	base := os.Getenv("DSH_MYGO_VISUAL_PROOF_DIR")
	if base == "" {
		base = os.TempDir()
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	// Retain the evidence and isolated profile; WebView2 may release profile
	// files after its owning process exits, so t.TempDir is unsuitable here.
	root, err := os.MkdirTemp(base, "visual-native-")
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), visualNativeProofChild+"=1", "DSH_MYGO_VISUAL_PROOF_DIR="+root,
		"WEBVIEW2_USER_DATA_FOLDER="+filepath.Join(root, "profile"))
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("real native visual proof: %v\n%s\nEvidence: %s", err, output, root)
	}
	if !strings.Contains(string(output), "PASS: real native visual lifecycle") {
		t.Fatalf("missing child proof result: %s", output)
	}
	t.Logf("%s\nEvidence: %s", output, root)
}

func visualNativeFragment(name string, height int) string {
	return fmt.Sprintf(`<div id="box" style="height:%dpx;background:var(--primary)"><button id="increment">%s increment</button></div><script>
const box=document.getElementById('box'),button=document.getElementById('increment');let count=0;
const status=()=>{let p='open',s='open';try{void parent.document.body}catch{p='blocked'}try{localStorage.setItem('proof','1')}catch{s='blocked'}return '%s:'+count+':scheme='+getComputedStyle(document.documentElement).colorScheme+':parent='+p+':storage='+s+':native='+typeof window.mygo;};
button.onclick=()=>{count++;box.style.height=String(%d+48*count)+'px';throw new Error(status())};
addEventListener('message',event=>{if(event.source!==parent)return;if(event.data==='proof-click')button.click();if(event.data==='proof-inspect')throw new Error(status());});
</script>`, height, name, name, height)
}

func runGenuiHTMLNativeProof(root string) error {
	groups, err := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "whoami.exe"), "/groups", "/fo", "csv").CombinedOutput()
	if err != nil || !strings.Contains(string(groups), "S-1-16-8192") {
		return fmt.Errorf("native proof requires a Medium-integrity test executable; compile with go test -c and Set-MyGoExecutableIntegrity before running: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	results := make(chan error, 1)
	mygo.App.SetName("DSH isolated visual proof")
	mygo.App.WhenReady(func() {
		a := &desktop{}
		theme := ui.DarkTheme()
		// The scoped GenUI design keeps the host's text family. A family that
		// matches neither stock theme proves that pass-through, where comparing
		// two empty defaults would prove nothing.
		theme.Font = "Segoe UI Variable"
		hostFont := theme.Font
		visible := [2]bool{true, true}
		nodes := [2]genui.Node{
			{Type: "visual", Fields: map[string]any{"title": "Native visual A", "html": visualNativeFragment("A", 96), "height": 9999.0}},
			{Type: "visual", Fields: map[string]any{"title": "Native visual B", "html": visualNativeFragment("B", 220), "height": 1.0}},
		}
		// Render scopes visual to its design theme, which this design keeps light
		// for both host appearances, so a host appearance switch cannot change the
		// composition's payload. This third visual still runs the production
		// genuiHTML view but takes the host theme directly, so the live
		// dark-to-light path is exercised on a real appearance change.
		hostNode := genui.Node{Type: "visual", Fields: map[string]any{"title": "Host theme visual", "html": visualNativeFragment("H", 80)}}
		var states [3]*genuiHTMLView
		var bounds [3]ui.Rect
		var scopedTheme *ui.Theme
		w := mygo.NewWindow(mygo.WindowOptions{Title: "DSH isolated visual proof", Width: 760, Height: 760,
			Hidden: true, Content: ui.View(func(c *ui.Context) {
				c.SetTheme(theme)
				ui.Scroll(c).Fill().Children(func() {
					ui.Column(c).FillWidth().Padding(12).Gap(16).Children(func() {
						for i := range nodes {
							if !visible[i] {
								continue
							}
							ui.Column(c).Key(fmt.Sprintf("visual-%d", i)).FillWidth().Children(func() {
								genui.Render(c, genui.Spec{Items: []genui.Node{nodes[i]}}, genui.Options{HTML: func(c *ui.Context, node genui.Node) ui.Element {
									element := a.genuiHTML(c, node)
									if i == 0 {
										// The exact theme the production composition hands
										// visual is the only correct oracle for its payload.
										scopedTheme = c.Theme()
									}
									states[i] = ui.Local(element, "genui-html", func() genuiHTMLView { panic("missing host-owned state") })
									bounds[i] = element.Bounds()
									return element
								}})
							})
						}
						ui.Column(c).Key("visual-host-theme").FillWidth().Children(func() {
							element := a.genuiHTML(c, hostNode)
							states[2] = ui.Local(element, "genui-html", func() genuiHTMLView { panic("missing host-owned state") })
							bounds[2] = element.Bounds()
						})
					})
				})
			})})
		a.window = w
		w.ShowInactive()
		w.Invalidate()
		wait := func(label string, condition func() bool) error {
			ticks := time.NewTicker(20 * time.Millisecond)
			defer ticks.Stop()
			for {
				met := false
				mygo.RunOnMain(func() { met = condition(); w.Invalidate() })
				if met {
					return nil
				}
				select {
				case <-ctx.Done():
					var details string
					mygo.RunOnMain(func() {
						for i, state := range states {
							if state != nil {
								details += fmt.Sprintf(" instance%d ready=%v height=%v bounds=%+v load=%v content=%q", i, state.ready, state.height, bounds[i], state.err, state.contentError)
							}
						}
					})
					if png, err := w.CapturePage(); err == nil {
						_ = os.WriteFile(filepath.Join(root, "failed-native-visual.png"), png, 0600)
					}
					return fmt.Errorf("waiting for %s: %w;%s", label, ctx.Err(), details)
				case <-ticks.C:
				}
			}
		}
		command := func(index int, value string) error {
			var page *mygo.Page
			mygo.RunOnMain(func() { page = states[index].view.Page() })
			encoded, _ := json.Marshal(value)
			_, err := page.EvalContext(ctx, "document.querySelector('iframe').contentWindow.postMessage("+string(encoded)+",'*')")
			return err
		}
		go func() {
			defer mygo.App.Quit()
			proof := map[string]any{"nativeApplication": true, "isolatedProfile": true, "untrustedWebViews": true}
			err := func() error {
				if err := wait("independent content heights and real native bounds", func() bool {
					return states[0] != nil && states[1] != nil && states[0].ready && states[1].ready &&
						states[0].height == 96 && states[1].height == 220 && bounds[0].H == 96 && bounds[1].H == 220 &&
						states[2] != nil && states[2].ready && states[2].height == 80 &&
						states[2].theme == genuiHTMLTheme(theme)
				}); err != nil {
					return err
				}
				proof["initialNativeHeights"] = []int{96, 220, 80}
				if err := command(0, "proof-click"); err != nil {
					return err
				}
				if err := command(2, "proof-click"); err != nil {
					return err
				}
				if err := wait("interactive resize, native error row and opaque isolation", func() bool {
					return states[0].height == 144 && bounds[0].H > 144 && strings.Contains(states[0].contentError, "A:1:") &&
						strings.Contains(states[0].contentError, "parent=blocked:storage=blocked:native=undefined") &&
						states[1].height == 220 && states[1].contentError == "" &&
						states[2].height == 128 &&
						strings.Contains(states[2].contentError, "H:1:scheme=dark:parent=blocked:storage=blocked:native=undefined")
				}); err != nil {
					return err
				}
				// Compare the live view with the exact theme its callback received,
				// not the raw host theme: the scoped design tokens differ from both
				// stock themes, stay light in a dark host, and keep the host font.
				var scoped, scopedFont, hostDark string
				var scopedDark, rawLight, rawDark, scopedMissing bool
				mygo.RunOnMain(func() {
					if scopedTheme == nil {
						scopedMissing = true
						return
					}
					scoped, scopedDark, scopedFont = genuiHTMLTheme(scopedTheme), scopedTheme.Dark, scopedTheme.Font
					rawLight, rawDark = scoped == genuiHTMLTheme(ui.LightTheme()), scoped == genuiHTMLTheme(ui.DarkTheme())
					hostDark = genuiHTMLTheme(theme)
				})
				if scopedMissing {
					return fmt.Errorf("composition never handed visual a theme")
				}
				if rawLight || rawDark {
					return fmt.Errorf("visual theme %s is a raw stock theme, not the scoped design theme", scoped)
				}
				if scopedDark {
					return fmt.Errorf("scoped design theme is dark: %s", scoped)
				}
				if scopedFont != hostFont {
					return fmt.Errorf("scoped design theme dropped the host font %q: %q", hostFont, scopedFont)
				}
				if err := wait("scoped design theme before the host appearance switch", func() bool {
					return states[0].theme == scoped && states[1].theme == scoped
				}); err != nil {
					return err
				}
				proof["scopedDesignTheme"], proof["hostDarkTheme"] = scoped, hostDark
				var original, hostOriginal *mygo.WebView
				var generation, hostGeneration uint64
				mygo.RunOnMain(func() {
					original, generation = states[0].view, states[0].generation
					hostOriginal, hostGeneration = states[2].view, states[2].generation
					theme = ui.LightTheme()
					w.Invalidate()
				})
				if err := wait("host appearance reaches the direct visual without replacing either prototype", func() bool {
					return states[0].theme == scoped && states[0].view == original && states[0].generation == generation &&
						states[2].theme == genuiHTMLTheme(theme) && states[2].view == hostOriginal && states[2].generation == hostGeneration
				}); err != nil {
					return err
				}
				// The content reports its actual live scheme, rather than assuming
				// that queuing the message means the opaque child has consumed it.
				for {
					if err := command(2, "proof-inspect"); err != nil {
						return err
					}
					consumed := false
					mygo.RunOnMain(func() { consumed = strings.Contains(states[2].contentError, "H:1:scheme=light") })
					if consumed {
						break
					}
					select {
					case <-ctx.Done():
						return fmt.Errorf("host theme acknowledgement: %w", ctx.Err())
					case <-time.After(20 * time.Millisecond):
					}
				}
				if err := command(0, "proof-inspect"); err != nil {
					return err
				}
				if err := wait("scoped surface keeps the design scheme after the host switch", func() bool {
					return strings.Contains(states[0].contentError, "A:1:scheme=light")
				}); err != nil {
					return err
				}
				if err := command(0, "proof-click"); err != nil {
					return err
				}
				if err := wait("retained button count and runtime after theme change", func() bool {
					return states[0].view == original && states[0].generation == generation && states[0].height == 192 &&
						strings.Contains(states[0].contentError, "A:2:scheme=light")
				}); err != nil {
					return err
				}
				if err := command(2, "proof-click"); err != nil {
					return err
				}
				if err := wait("host theme update retained the child runtime and counter", func() bool {
					return states[2].view == hostOriginal && states[2].generation == hostGeneration && states[2].height == 176 &&
						strings.Contains(states[2].contentError, "H:2:scheme=light")
				}); err != nil {
					return err
				}
				proof["opaqueParentAndStorageBlocked"], proof["childNativeBridgeAbsent"], proof["themePreservesRuntimeAndCounter"] = true, true, true
				proof["hostThemeUpdatePreservesRuntimeAndCounter"] = true
				if png, err := w.CapturePage(); err == nil {
					if err := os.WriteFile(filepath.Join(root, "native-ui-only.png"), png, 0600); err != nil {
						return err
					}
				}
				bluePixels, err := genuiHTMLCaptureDisplayed(w, filepath.Join(root, "native-visual.png"))
				if err != nil {
					return err
				}
				proof["screenshotIncludesOSComposition"], proof["displayedBlueHTMLPixels"] = true, bluePixels
				mygo.RunOnMain(func() { nodes[0].Fields["html"] = visualNativeFragment("Tall", 5000); w.Invalidate() })
				if err := wait("4096px content ceiling and old view destruction", func() bool {
					return states[0].ready && states[0].height == 4096 && original.IsDestroyed() &&
						states[2].view == hostOriginal && states[2].height == 176
				}); err != nil {
					return err
				}
				proof["contentHeightCeiling"] = 4096
				mygo.RunOnMain(func() { nodes[0].Fields["html"] = visualNativeFragment("New", 50); w.Invalidate() })
				if err := wait("fresh replacement report without stale errors", func() bool {
					return states[0].ready && states[0].height == 50 && states[0].contentError == "" && states[1].height == 220 &&
						states[2].height == 176
				}); err != nil {
					return err
				}
				var removed *genuiHTMLView
				var removedView *mygo.WebView
				readerCancelled := false
				mygo.RunOnMain(func() {
					removed, removedView = states[0], states[0].view
					cancel := removed.cancel
					removed.cancel = func() { readerCancelled = true; cancel() }
					visible[0] = false
					w.Invalidate()
				})
				if err := wait("unmounted instance cancellation and destruction", func() bool {
					return readerCancelled && removed.view == nil && removed.cancel == nil && len(removed.off) == 0 && removedView.IsDestroyed()
				}); err != nil {
					return err
				}
				if err := command(1, "proof-click"); err != nil {
					return err
				}
				if err := wait("other mounted instance still interactive", func() bool {
					return states[1].height == 268 && strings.Contains(states[1].contentError, "B:1:")
				}); err != nil {
					return err
				}
				proof["replacementClearsError"], proof["unmountCancelsReaderAndDestroysView"], proof["instancesRemainIndependent"] = true, true, true
				encoded, _ := json.MarshalIndent(proof, "", "  ")
				if err := os.WriteFile(filepath.Join(root, "verification.json"), encoded, 0600); err != nil {
					return err
				}
				fmt.Printf("PASS: real native visual lifecycle\n%s\n", encoded)
				return nil
			}()
			results <- err
		}()
	})
	if err := mygo.App.Run(); err != nil {
		return err
	}
	return <-results
}

// Native CapturePage intentionally captures the MyGo canvas, whose WebView2
// areas are composition holes. Read the displayed client rectangle for visual
// proof of the actual isolated browser surfaces without activating a window.
func genuiHTMLCaptureDisplayed(window *mygo.Window, path string) (int, error) {
	const script = `Add-Type -AssemblyName System.Drawing
Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class GenuiVisualCapture {
  [StructLayout(LayoutKind.Sequential)] public struct Point { public int X; public int Y; }
  [StructLayout(LayoutKind.Sequential)] public struct Rect { public int Left; public int Top; public int Right; public int Bottom; }
  [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr handle, out Rect rect);
  [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr handle, ref Point point);
  [DllImport("user32.dll")] public static extern IntPtr SetThreadDpiAwarenessContext(IntPtr context);
  [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr handle, IntPtr after, int x, int y, int width, int height, uint flags);
  [DllImport("dwmapi.dll")] public static extern int DwmFlush();
}
'@
[GenuiVisualCapture]::SetThreadDpiAwarenessContext([IntPtr]::new(-4)) | Out-Null
$handle = [IntPtr]::new([long]$env:DSH_GENUI_CAPTURE_HANDLE)
if (-not [GenuiVisualCapture]::SetWindowPos($handle, [IntPtr]::new(-1), 0, 0, 0, 0, 83)) { throw 'Nonactivating proof-window raise failed' }
[GenuiVisualCapture]::DwmFlush() | Out-Null
$rect = New-Object GenuiVisualCapture+Rect
$origin = New-Object GenuiVisualCapture+Point
if (-not [GenuiVisualCapture]::GetClientRect($handle, [ref]$rect)) { throw 'GetClientRect failed' }
if (-not [GenuiVisualCapture]::ClientToScreen($handle, [ref]$origin)) { throw 'ClientToScreen failed' }
$bitmap = New-Object System.Drawing.Bitmap($rect.Right, $rect.Bottom)
$graphics = [System.Drawing.Graphics]::FromImage($bitmap)
try {
  $graphics.CopyFromScreen($origin.X, $origin.Y, 0, 0, $bitmap.Size, [System.Drawing.CopyPixelOperation]::SourceCopy)
  $bitmap.Save($env:DSH_GENUI_CAPTURE_PATH, [System.Drawing.Imaging.ImageFormat]::Png)
} finally {
  $graphics.Dispose(); $bitmap.Dispose()
  [GenuiVisualCapture]::SetWindowPos($handle, [IntPtr]::new(-2), 0, 0, 0, 0, 19) | Out-Null
}
`
	command := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script)
	command.Env = append(os.Environ(), "DSH_GENUI_CAPTURE_HANDLE="+fmt.Sprint(window.NativeHandle()), "DSH_GENUI_CAPTURE_PATH="+path)
	if output, err := command.CombinedOutput(); err != nil {
		return 0, fmt.Errorf("capture real displayed native visual: %w: %s", err, output)
	}
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	image, err := png.Decode(file)
	if err != nil {
		return 0, err
	}
	blue := 0
	for y := image.Bounds().Min.Y; y < image.Bounds().Max.Y; y++ {
		for x := image.Bounds().Min.X; x < image.Bounds().Max.X; x++ {
			r, g, b, _ := image.At(x, y).RGBA()
			if b>>8 > 160 && int(b>>8)-int(r>>8) > 40 && int(b>>8)-int(g>>8) > 20 {
				blue++
			}
		}
	}
	if blue < 20000 {
		return blue, fmt.Errorf("displayed screenshot lacks actual blue HTML regions: %d pixels", blue)
	}
	return blue, nil
}
