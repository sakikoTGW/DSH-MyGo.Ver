//go:build windows && (amd64 || arm64)

package windows

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/transfer"
)

// A Windows upload target asks for CF_HDROP as an HGLOBAL. Prove the
// native data object preserves the original Unicode notebook path.
func TestNativeFileDragHDropNotebook(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dropOnce.Do(initDropTarget)
	path := filepath.Join(t.TempDir(), "编程作业07-集成 学习#1.ipynb")
	if err := os.WriteFile(path, []byte("notebook"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := transfer.FileData(path)
	if err != nil {
		t.Fatal(err)
	}
	object := newTransferData(data, "", false, false)
	defer release(object)
	if !slices.Contains(dragObjects[object].formats, uint16(cfHDrop)) {
		t.Fatal("CF_HDROP not advertised")
	}
	f := nativeFormat(cfHDrop)
	if hr := comCall(object, 5, uintptr(unsafe.Pointer(&f))); failed(hr) {
		t.Fatal(hresultError("IDataObject::QueryGetData", hr))
	}
	var medium stgMedium
	if hr := comCall(object, dataGetData, uintptr(unsafe.Pointer(&f)), uintptr(unsafe.Pointer(&medium))); failed(hr) {
		t.Fatal(hresultError("IDataObject::GetData", hr))
	}
	defer procReleaseStgMedium.Call(uintptr(unsafe.Pointer(&medium)))
	if medium.Tymed != tymedHGlobal || medium.Handle == 0 {
		t.Fatalf("invalid file drop data: %+v", medium)
	}
	if got := droppedHDropPaths(medium.Handle); !slices.Equal(got, []string{path}) {
		t.Fatalf("CF_HDROP paths = %q, want %q", got, path)
	}
}
