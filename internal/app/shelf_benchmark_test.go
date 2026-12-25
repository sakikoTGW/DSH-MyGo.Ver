package app

import (
	"fmt"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

// Compare the same MyGo view with and without the collection entry point.
// The tool window stays closed. This is not a comparison with DSH Desktop.
func BenchmarkShelfMessageFrame(b *testing.B) {
	for _, tc := range []struct {
		role string
		kib  int
	}{
		{"assistant", 32},
		{"user", 8},
	} {
		const line = "Review the API response - keep URLs, headers and status fields in order.\n"
		n := tc.kib << 10
		text := strings.Repeat(line, n/len(line)+1)[:n]
		m := transcriptMessage{ID: "1", Role: tc.role, Kind: "text", Text: text}
		for _, view := range []string{"Message", "Actions"} {
			for _, entry := range []string{"NoEntry", "Entry"} {
				b.Run(fmt.Sprintf("%s%dKiB/%s/%s", tc.role, tc.kib, view, entry), func(b *testing.B) {
					a := &desktop{sessionID: "bench"}
					if entry == "Entry" {
						a.stateDir = b.TempDir()
					}
					a.transcript.rows = []transcriptMessage{m}
					v := ui.NewTester(func(c *ui.Context) {
						c.SetTheme(workbenchTheme)
						ui.Column(c).Fill().Children(func() {
							switch {
							case view == "Actions" && m.Role == "assistant":
								a.turnTailView(c, m, -1, true)
							case view == "Actions":
								a.userActionsRow(c, m)
							case m.Role == "assistant":
								a.assistantNodeView(c, m, false)
							default:
								a.userNodeView(c, m)
							}
						})
					}, 640, 240)
					v.SetLocale("zh-CN")
					v.Frame()
					// A long message can put the action row outside the viewport.
					if _, ok := v.AccessByRole(ui.RoleButton, "暂存消息"); view == "Actions" && ok != (entry == "Entry") {
						b.Fatal("unexpected collection entry visibility")
					}
					b.ReportAllocs()
					for b.Loop() {
						v.Frame()
					}
					if a.shelf != nil {
						b.Fatal("rendering a message eagerly loaded Shelf")
					}
				})
			}
		}
	}
}

// Use a full item list and 4 MiB of representative material. The on-disk
// benchmark measures opening and decoding a local file with warm OS caches.
func BenchmarkShelfLibrary(b *testing.B) {
	dir := b.TempDir()
	var files shelfFiles
	book, err := files.load(dir)
	if err != nil {
		b.Fatal(err)
	}
	items := make(shelf.Collection, shelf.MaxItems)
	const row = "Sample Project - API response and build notes. "
	const size = (4 << 20) / shelf.MaxItems
	body := strings.Repeat(row, size/len(row)+1)
	for i := range items {
		id := fmt.Sprintf("entry-%03d", i)
		items[i] = shelf.Item{ID: id, Kind: shelf.Text, Pinned: true, Text: body[:size-len(id)] + id}
	}
	if err := book.Change(items); err != nil {
		b.Fatal(err)
	}
	b.Run("Load", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var incoming shelfFiles
			got, err := incoming.load(dir)
			if err != nil || len(got.Items) != len(items) {
				b.Fatalf("read %d entries: %v", len(got.Items), err)
			}
		}
	})
	b.Run("FilteredFrame", func(b *testing.B) {
		s := &shelfController{book: book}
		s.search = items[len(items)-1].ID
		if len(s.visibleItems()) != 1 {
			b.Fatal("failed to warm selection")
		}
		b.ReportAllocs()
		for b.Loop() {
			if len(s.visibleItems()) != 1 {
				b.Fatal("lost result")
			}
		}
	})
	b.Run("Search", func(b *testing.B) {
		query := items[len(items)-1].ID
		b.ReportAllocs()
		for b.Loop() {
			hits := 0
			for _, item := range items {
				if item.Matches(query) {
					hits++
				}
			}
			if hits != 1 {
				b.Fatalf("expected one match, got %d", hits)
			}
		}
	})
}
