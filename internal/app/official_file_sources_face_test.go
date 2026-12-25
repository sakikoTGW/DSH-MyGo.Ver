package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestOriginalFileActionsFaceVMProducerSaveImageAndNativeDrag(t *testing.T) {
	a := &desktop{}
	directory := t.TempDir()
	a.fileActions.downloadsDir = func() (string, error) { return directory, nil }
	savedPath := filepath.Join(directory, "saved-as.bin")
	a.fileActions.saveDialog = func(options mygo.SaveDialogOptions) (string, error) {
		if options.DefaultPath == "" {
			t.Error("saveAs did not suggest a file name")
		}
		return savedPath, nil
	}
	payload := []byte{0, 127, 128, 255}
	a.fileActions.sourcePolicy = fileSourcePolicy{HostURL: "http://127.0.0.1:3080", Transport: fileSourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "fixture.invalid" {
			t.Errorf("unexpected HTTP source: %s", r.URL)
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" {
			t.Error("image credentials leaked")
		}
		return fileSourceResponse(200, string(payload), "image/original-fixture", ""), nil
	})}
	defer a.closeFileSources()
	var handle string
	document := `{"version":0,"plugin":{"name":"file-actions/fixture","entry":"logic.js","root":"root"},"components":{"root":{"render":"root","hooks":[{"kind":"state","slot":0,"init":"idle"}]}},"nodes":{"root":{"kind":"element","tag":"div","children":["run","status"]},"run":{"kind":"element","tag":"button","events":{"onClick":"run"},"children":["label"]},"label":{"kind":"text","value":"Save original files"},"status":{"kind":"text","expr":"status"}}}`
	source := `var owner;globalThis.__np={apply:function(ctx){owner=ctx;ctx.resources.register({protocol:'binary-fixture',open:function(address){var first=true;return {[Symbol.asyncIterator]:function(){return this},next:function(){if(first){first=false;return Promise.resolve({done:false,value:{ok:true,value:{kind:'file',name:'original.bin',mediaType:'application/octet-stream',data:new Uint8Array([0,127,128,255])}}})}return new Promise(function(){})}}}})},status:function(ctx){return ctx.state(0)},run:async function(event){try{var files=owner.nativeFileActions;await files.download({address:'dsh-resource://binary-fixture/authorized'});await files.saveAs({name:'save.bin',data:new Uint8Array([0,127,128,255])});var image=await files.readClipboardImage('https://fixture.invalid/original');if(!(image.bytes instanceof Uint8Array)||image.bytes.length!==4||image.bytes[3]!==255||image.mediaType!=='image/original-fixture')throw Error('original image bytes or MIME changed');var drag=await files.prepareDrag({address:'dsh-resource://binary-fixture/authorized'});if(drag.path!==undefined||typeof drag.handle!=='string')throw Error('VM received a temporary path');owner.probe.handle(drag.handle);event.setState(0,'Original files saved; native drag prepared')}catch(error){event.setState(0,'FAILED: '+error.message);throw error}}}`
	runtime := nativeContributionRuntime(t, document, source, nativeplugin.Options{Services: map[string]any{"nativeFileActions": a.nativeFileActionsFace(), "resources": a.nativeResourcesService(), "probe": map[string]any{"handle": func(value string) { handle = value }}}})
	view := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); runtime.View(c) }, 680, 200)
	if err := view.Click("Save original files"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !view.HasText("Original files saved; native drag prepared") && time.Now().Before(deadline) {
		view.Frame()
		time.Sleep(time.Millisecond)
	}
	if !view.HasText("Original files saved; native drag prepared") {
		t.Fatalf("real VM face did not complete: texts=%v problems=%v", view.Texts(), runtime.Problems())
	}
	nativeContributionProblems(t, runtime)
	for _, path := range []string{filepath.Join(directory, "original.bin"), savedPath} {
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(data, payload) {
			t.Fatalf("actual VM file operation %q saved %v %v", path, data, err)
		}
	}
	if handle == "" {
		t.Fatal("VM did not receive an opaque prepared handle")
	}
	// Constructing transfer data uses the same native carrier as a real drag;
	// this test never starts OS drag-and-drop or changes the clipboard.
	data, err := a.takeNativeFileDrag(context.Background(), handle)
	if err != nil {
		t.Fatal(err)
	}
	_ = data
	if _, err := a.takeNativeFileDrag(context.Background(), handle); err == nil {
		t.Fatal("native transfer handle was reusable")
	}
	if dir := os.Getenv("DSH_MYGO_FILE_SOURCE_SHOTS"); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(filepath.Join(dir, "native-file-actions-face.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOriginalFileActionsFaceUsesVMPumpAndReplacesNavigationOwner(t *testing.T) {
	a := &desktop{}
	defer a.closeFileSources()
	started, allow := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-allow:
		default:
			close(allow)
		}
	}()
	var requests atomic.Int32
	a.fileActions.sourcePolicy = fileSourcePolicy{Transport: fileSourceRoundTrip(func(*http.Request) (*http.Response, error) {
		if requests.Add(1) == 1 {
			close(started)
			<-allow
		}
		return fileSourceResponse(200, "original", "image/fixture", ""), nil
	})}
	var inFrame atomic.Bool
	var imageCallbacks atomic.Int32
	var handles []string
	probe := map[string]any{
		"image": func() {
			if !inFrame.Load() {
				t.Error("Async image continuation entered Goja outside the native UI pump")
			}
			imageCallbacks.Add(1)
		},
		"handle": func(handle string) {
			if !inFrame.Load() {
				t.Error("Async drag continuation entered Goja outside the native UI pump")
			}
			handles = append(handles, handle)
		},
	}
	document := `{"version":0,"plugin":{"name":"file-actions/lifetime-fixture","entry":"logic.js","root":"root"},"components":{"root":{"render":"root","hooks":[{"kind":"state","slot":0,"init":"idle"}]}},"nodes":{"root":{"kind":"element","tag":"div","children":["run","status"]},"run":{"kind":"element","tag":"button","events":{"onClick":"run"},"children":["label"]},"label":{"kind":"text","value":"Prepare file drag"},"status":{"kind":"text","expr":"status"}}}`
	source := `var owner;globalThis.__np={apply:function(ctx){owner=ctx},status:function(ctx){return ctx.state(0)},run:async function(event){try{var image=await owner.nativeFileActions.readClipboardImage('https://fixture.invalid/original');if(!(image.bytes instanceof Uint8Array))throw Error('bytes are not Uint8Array');owner.probe.image();var drag=await owner.nativeFileActions.prepareDrag({name:'drag.bin',data:new Uint8Array([0,128,255])});owner.probe.handle(drag.handle);event.setState(0,'ready')}catch(error){event.setState(0,'FAILED: '+error.message);throw error}}}`
	runtime := nativeContributionRuntime(t, document, source, nativeplugin.Options{Services: map[string]any{"nativeFileActions": a.nativeFileActionsFace(), "probe": probe}})
	view := ui.NewTester(func(c *ui.Context) { runtime.View(c) }, 500, 160)
	click := func() {
		t.Helper()
		inFrame.Store(true)
		err := view.Click("Prepare file drag")
		inFrame.Store(false)
		if err != nil {
			t.Fatal(err)
		}
	}
	pumpUntil := func(want int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for len(handles) < want && time.Now().Before(deadline) {
			inFrame.Store(true)
			view.Frame()
			inFrame.Store(false)
			time.Sleep(time.Millisecond)
		}
		if len(handles) != want {
			t.Fatalf("VM callback did not complete: handles=%d texts=%v problems=%v", len(handles), view.Texts(), runtime.Problems())
		}
	}
	click()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("Async worker did not reach the isolated HTTP boundary")
	}
	close(allow)
	deadline := time.Now().Add(5 * time.Second)
	for runtime.PendingHostCalls() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if runtime.PendingHostCalls() != 0 {
		t.Fatal("Async worker did not complete")
	}
	if imageCallbacks.Load() != 0 || len(handles) != 0 {
		t.Fatal("worker ran VM continuations before the UI pump")
	}
	pumpUntil(1)
	old := a.fileActions.originals
	old.drags.mu.Lock()
	entry := old.drags.entries[handles[0]]
	old.drags.mu.Unlock()
	if entry == nil {
		t.Fatal("prepared handle was not owned by the current file operation owner")
	}
	oldPath := entry.path
	// This is the same owner hook used by successful project/session navigation.
	if err := a.closeFileSources(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("navigation retained the old prepared bytes: %v", err)
	}
	if _, err := a.takeNativeFileDrag(context.Background(), handles[0]); err == nil {
		t.Fatal("old prepared handle survived navigation")
	}
	// Keep the same bound Goja face alive; the next call must acquire a fresh owner.
	click()
	pumpUntil(2)
	if a.fileActions.originals == nil || a.fileActions.originals == old {
		t.Fatal("bound face reused the closed navigation owner")
	}
	if _, err := a.takeNativeFileDrag(context.Background(), handles[0]); err == nil {
		t.Fatal("old handle was redeemed against the new navigation owner")
	}
	if _, err := a.takeNativeFileDrag(context.Background(), handles[1]); err != nil {
		t.Fatalf("fresh navigation handle was not redeemable: %v", err)
	}
	nativeContributionProblems(t, runtime)
}

func TestOriginalFileActionsFaceResourceIdentityFromVM(t *testing.T) {
	payload := []byte{0, 127, 128, 255}
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	emptyDigest := fmt.Sprintf("%x", sha256.Sum256(nil))
	for _, tc := range []struct {
		name         string
		properties   string
		empty        bool
		wantPrepared bool
		wantRead     bool
	}{
		{name: "matching", properties: ",name:'original.bin',size:4,sha256:'" + digest + "'", wantPrepared: true, wantRead: true},
		{name: "omitted", wantPrepared: true, wantRead: true},
		{name: "integer-number", properties: ",size:4.0", wantPrepared: true, wantRead: true},
		{name: "size-mismatch", properties: ",size:3", wantRead: true},
		{name: "explicit-zero-is-not-omitted", properties: ",size:0", wantRead: true},
		{name: "sha256-mismatch", properties: ",sha256:'0000000000000000000000000000000000000000000000000000000000000000'", wantRead: true},
		{name: "name-mismatch", properties: ",name:'another.bin'", wantRead: true},
		{name: "empty-matching", properties: ",size:0,sha256:'" + emptyDigest + "'", empty: true, wantPrepared: true, wantRead: true},
		{name: "empty-omitted", empty: true, wantPrepared: true, wantRead: true},
		{name: "largest-safe-size-is-validated-against-resource", properties: ",size:9007199254740991", wantRead: true},
		{name: "size-string", properties: ",size:'4'"},
		{name: "size-null", properties: ",size:null"},
		{name: "size-undefined", properties: ",size:undefined"},
		{name: "size-boolean", properties: ",size:true"},
		{name: "size-array", properties: ",size:[4]"},
		{name: "size-object", properties: ",size:{}"},
		{name: "size-boxed-number", properties: ",size:new Number(4)"},
		{name: "size-bigint", properties: ",size:4n"},
		{name: "size-negative", properties: ",size:-1"},
		{name: "size-fractional", properties: ",size:3.5"},
		{name: "size-unsafe-integer", properties: ",size:9007199254740992"},
		{name: "size-nan", properties: ",size:NaN"},
		{name: "size-infinity", properties: ",size:Infinity"},
		{name: "sha256-number", properties: ",sha256:123"},
		{name: "sha256-null", properties: ",sha256:null"},
		{name: "sha256-undefined", properties: ",sha256:undefined"},
		{name: "sha256-object", properties: ",sha256:{}"},
		{name: "sha256-boxed-string", properties: ",sha256:new String('" + digest + "')"},
		{name: "sha256-empty", properties: ",sha256:''"},
		{name: "sha256-short", properties: ",sha256:'abc'"},
		{name: "sha256-uppercase", properties: ",sha256:'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA'"},
		{name: "sha256-nonhex", properties: ",sha256:'gggggggggggggggggggggggggggggggggggggggggggggggggggggggggggggggg'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &desktop{}
			defer a.closeFileSources()
			outcome, detail, handle := "", "", ""
			opens := 0
			data := "0,127,128,255"
			want := payload
			if tc.empty {
				data = ""
				want = []byte{}
			}
			document := `{"version":0,"plugin":{"name":"file-actions/resource-identity","entry":"logic.js","root":"root"},"components":{"root":{"render":"root","hooks":[{"kind":"state","slot":0,"init":"idle"}]}},"nodes":{"root":{"kind":"element","tag":"div","children":["run","status"]},"run":{"kind":"element","tag":"button","events":{"onClick":"run"},"children":["label"]},"label":{"kind":"text","value":"Prepare resource"},"status":{"kind":"text","expr":"status"}}}`
			source := `var owner;globalThis.__np={apply:function(ctx){owner=ctx;ctx.resources.register({protocol:'identity-fixture',open:function(address){owner.probe.open();var first=true;return {[Symbol.asyncIterator]:function(){return this},next:function(){if(first){first=false;return Promise.resolve({done:false,value:{ok:true,value:{kind:'file',name:'original.bin',mediaType:'application/octet-stream',data:new Uint8Array([` + data + `])}}})}return new Promise(function(){})}}}})},status:function(ctx){return ctx.state(0)},run:async function(event){try{var drag=await owner.nativeFileActions.prepareDrag({address:'dsh-resource://identity-fixture/authorized'` + tc.properties + `});if(drag.path!==undefined||typeof drag.handle!=='string')throw Error('invalid opaque handle');owner.probe.result('prepared','',drag.handle)}catch(error){owner.probe.result('rejected',String(error),'')}event.setState(0,'done')}}`
			probe := map[string]any{
				"open": func() { opens++ },
				"result": func(status, message, token string) {
					outcome, detail, handle = status, message, token
				},
			}
			runtime := nativeContributionRuntime(t, document, source, nativeplugin.Options{Services: map[string]any{"nativeFileActions": a.nativeFileActionsFace(), "resources": a.nativeResourcesService(), "probe": probe}})
			view := ui.NewTester(func(c *ui.Context) { runtime.View(c) }, 500, 160)
			if err := view.Click("Prepare resource"); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for !view.HasText("done") && time.Now().Before(deadline) {
				view.Frame()
				time.Sleep(time.Millisecond)
			}
			if !view.HasText("done") {
				t.Fatalf("real VM request did not settle: %v problems=%v", view.Texts(), runtime.Problems())
			}
			nativeContributionProblems(t, runtime)
			if tc.wantPrepared != (outcome == "prepared") || outcome != "prepared" && outcome != "rejected" {
				t.Fatalf("real Goja prepareDrag = %q (%s), want prepared=%v; resource opens=%d", outcome, detail, tc.wantPrepared, opens)
			}
			if tc.wantRead != (opens > 0) {
				t.Fatalf("resource provider opened %d times, want read=%v; result=%s (%s)", opens, tc.wantRead, outcome, detail)
			}
			store := a.fileActions.originals.drags
			store.mu.Lock()
			entry, count := store.entries[handle], len(store.entries)
			store.mu.Unlock()
			if !tc.wantPrepared {
				if handle != "" || count != 0 {
					t.Fatalf("rejected identity retained a drag handle: handle=%q entries=%d", handle, count)
				}
				return
			}
			if entry == nil {
				t.Fatal("accepted identity did not prepare a native original file")
			}
			got, err := os.ReadFile(entry.path)
			if err != nil || filepath.Base(entry.path) != "original.bin" || !bytes.Equal(got, want) {
				t.Fatalf("registered resource -> real prepared original = %v %v", got, err)
			}
		})
	}
}

func TestOriginalFileSourcesNativeMenuScreenshot(t *testing.T) {
	a := &desktop{}
	defer a.closeFileSources()
	a.fileActions.saveDialog = func(mygo.SaveDialogOptions) (string, error) { return "", nil }
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		c.SetMenuPresentation(ui.PopoverMenus)
		button := ui.ButtonBase(c).Width(270).Height(40).Label("Original image resource")
		button.Children(func() { ui.Text(c, "Original image resource") })
		a.mountFileActionMenu(c, button, fileActionSource{URL: "https://fixture.invalid/original.png", Name: "original.png", ImageTarget: true, MediaType: "image/png"})
	}, 580, 260)
	if err := view.RightClick("Original image resource"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"复制图片", "下载", "另存为…"} {
		found := false
		for _, item := range view.Menu() {
			if item == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("original-source native menu lacks %s: %v", want, view.Menu())
		}
	}
	if dir := os.Getenv("DSH_MYGO_FILE_SOURCE_SHOTS"); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(filepath.Join(dir, "native-original-image-menu.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
			t.Fatal(err)
		}
	}
}
