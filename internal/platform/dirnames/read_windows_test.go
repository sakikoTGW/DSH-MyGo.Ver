package dirnames

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unicode/utf16"
)

func TestDirectoryRecords(t *testing.T) {
	record := func(name string, attrs uint32) []byte {
		u := utf16.Encode([]rune(name))
		n := (68 + len(u)*2 + 7) &^ 7
		r := make([]byte, n)
		binary.LittleEndian.PutUint32(r[56:], attrs)
		binary.LittleEndian.PutUint32(r[60:], uint32(len(u)*2))
		for i, v := range u {
			binary.LittleEndian.PutUint16(r[68+2*i:], v)
		}
		return r
	}
	var data []byte
	for _, row := range [][]byte{
		record(".", 16), record("..", 16), record("链接", syscall.FILE_ATTRIBUTE_REPARSE_POINT|16),
		record("hidden", syscall.FILE_ATTRIBUTE_HIDDEN), record("文件🎧", syscall.FILE_ATTRIBUTE_DIRECTORY),
	} {
		binary.LittleEndian.PutUint32(row, uint32(len(row)))
		data = append(data, row...)
	}
	data = append(data, record("text", 0)...)
	x, ok := decode(data, nil, 3)
	if !ok || len(x) != 3 || !x[0].Hidden || !x[1].Dir || x[1].Name != "文件🎧" || x[2].Name != "text" {
		t.Fatal(x, ok)
	}
	if _, ok := decode(data, nil, 2); ok {
		t.Fatal("truncated without error")
	}
	for _, test := range []struct {
		at    int
		value uint32
	}{{0, 1}, {0, 64}, {0, 0xffffffff}, {60, 0}, {60, 1}, {60, 0xfffffffe}} {
		bad := append([]byte(nil), data...)
		binary.LittleEndian.PutUint32(bad[test.at:], test.value)
		if _, ok := decode(bad, nil, 5); ok {
			t.Fatalf("accepted broken record %+v", test)
		}
	}
}

func TestRelativeListing(t *testing.T) {
	path := t.TempDir()
	rel := "中文/a"
	dir := filepath.Join(path, filepath.FromSlash(rel))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// The names alone are longer than a 64 KiB buffer with record headers.
	for i := range 340 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%0120d", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var b Buffer
	rows, ok := b.Read(t.Context(), root, rel, 400)
	if !ok || len(rows) != 340 {
		t.Fatalf("read %d, ok=%v", len(rows), ok)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.Name] || r.Dir {
			t.Fatal("bad item")
		}
		seen[r.Name] = true
	}
	for _, bad := range []string{"../outside", "C:/", "/", "a/..", "a/./b", "foo:bar", "a\\..\\..", ""} {
		if _, ok := b.Read(t.Context(), root, bad, 400); ok {
			t.Fatalf("accepted %q", bad)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, ok := b.Read(ctx, root, ".", 400); ok {
		t.Fatal("cancellation ignored")
	}
}
