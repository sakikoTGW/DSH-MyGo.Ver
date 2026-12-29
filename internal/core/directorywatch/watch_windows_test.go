package directorywatch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDirectoryWatchChangesAndShutdown(t *testing.T) {
	dir := t.TempDir()
	subdir := filepath.Join(dir, "聊天")
	if err := os.Mkdir(subdir, 0700); err != nil {
		t.Fatal(err)
	}
	changes := make(chan string, 32)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w, err := Watch(ctx, dir, func(paths []string, overflow bool) {
		if overflow {
			changes <- "overflow"
		}
		for _, p := range paths {
			changes <- p
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	want := func(expected string) {
		t.Helper()
		timeout := time.After(3 * time.Second)
		for {
			select {
			case p := <-changes:
				if p == "overflow" {
					t.Fatal("watch lost")
				}
				if p == expected {
					return
				}
			case <-timeout:
				t.Fatalf("no change for %q", expected)
			}
		}
	}
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(subdir, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a", "1")
	want("聊天/a")
	if err := os.Rename(filepath.Join(subdir, "a"), filepath.Join(subdir, "b")); err != nil {
		t.Fatal(err)
	}
	want("聊天/a")
	want("聊天/b")
	write("b", "22")
	want("聊天/b")
	if err := os.Remove(filepath.Join(subdir, "b")); err != nil {
		t.Fatal(err)
	}
	want("聊天/b")
	cancel()
	select {
	case <-w.(*subscription).done:
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation left pending I/O")
	}
}

func TestDirectoryWatchRejectsInvalidRecords(t *testing.T) {
	for _, data := range [][]byte{
		nil,
		{0, 0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0, 0},
		{4, 0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0, 'a', 0},
		{0, 0, 0, 0, 1, 0, 0, 0, 4, 0, 0, 0, '.', 0, '.', 0},
	} {
		if _, ok := decodeChanges(data, nil); ok {
			t.Fatalf("accepted %v", data)
		}
	}
}
