//go:build windows

package app

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSaveSessionExportAtomicallyPreservesExistingDestinationDACL(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "protected explicit DACL", args: []string{"/inheritance:r", "/grant:r", "*S-1-1-0:(M)"}},
		{name: "inherited DACL with explicit ACE", args: []string{"/grant:r", "*S-1-1-0:(M)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "source.zip")
			destination := filepath.Join(dir, "chosen.zip")
			if err := os.WriteFile(source, []byte("new archive"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(destination, []byte("previous archive"), 0o600); err != nil {
				t.Fatal(err)
			}

			// Everyone is granted Modify only on this isolated temp test file;
			// no project or user files are touched.
			args := append([]string{destination}, tc.args...)
			output, err := exec.Command("icacls.exe", args...).CombinedOutput()
			if err != nil {
				t.Fatalf("set test DACL: %v\n%s", err, output)
			}
			before, err := readExportDACL(destination)
			if err != nil {
				t.Fatal(err)
			}

			err = saveExportAtomically(source, destination, func(dst io.Writer, src io.Reader) (int64, error) {
				temporary, ok := dst.(*os.File)
				if !ok {
					return 0, fmt.Errorf("copy destination type = %T, want *os.File", dst)
				}
				duringCopy, err := readExportDACL(temporary.Name())
				if err != nil {
					return 0, fmt.Errorf("read temporary DACL before copy: %w", err)
				}
				if err := assertExportDACLUnchanged(before, duringCopy); err != nil {
					return 0, fmt.Errorf("temporary DACL was not preserved before copy: %w", err)
				}
				return io.Copy(dst, src)
			}, replaceOfficialShortcutFile)
			if err != nil {
				t.Fatal(err)
			}
			after, err := readExportDACL(destination)
			if err != nil {
				t.Fatal(err)
			}
			if len(before) < 4 || len(after) < 4 {
				t.Fatalf("security descriptors are unexpectedly short: before=%x after=%x", before, after)
			}
			if err := assertExportDACLUnchanged(before, after); err != nil {
				t.Fatalf("destination DACL changed during replacement: %v", err)
			}
			contents, err := os.ReadFile(destination)
			if err != nil || string(contents) != "new archive" {
				t.Fatalf("destination contents = %q, err=%v", contents, err)
			}
			assertNoExportTemps(t, dir)
		})
	}
}

func assertExportDACLUnchanged(want, got []byte) error {
	if len(want) < 4 || len(got) < 4 {
		return fmt.Errorf("security descriptors are unexpectedly short: want=%x got=%x", want, got)
	}
	// Windows recalculates SE_DACL_AUTO_INHERITED when applying a
	// descriptor. Compare ACEs and all other control bits, especially
	// SE_DACL_PROTECTED, which governs whether the DACL stays isolated.
	wantComparable := append([]byte(nil), want...)
	gotComparable := append([]byte(nil), got...)
	wantComparable[3] &^= 0x04
	gotComparable[3] &^= 0x04
	if !bytes.Equal(gotComparable, wantComparable) {
		return fmt.Errorf("want=%x got=%x", want, got)
	}
	return nil
}
