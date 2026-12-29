package shelf

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestShelfNoteSourcesRoundTrip(t *testing.T) {
	root := t.TempDir()
	files := Collection{
		{ID: "photo", Kind: Image, Path: filepath.Join(root, "效果图.png")},
		{ID: "doc", Kind: File, Path: filepath.Join(root, "说明.pdf")},
	}
	note := Item{ID: "n", Kind: Text, Text: "请看交互细节", Pinned: true}.WithSources(files)
	files[0].Path = "changed"
	if files[0].Pinned || !note.Matches("效果图.png") {
		t.Fatal("note did not snapshot the selected files")
	}
	var disk bytes.Buffer
	book := Book{Snapshot: Default(), Write: func(data []byte) error {
		disk.Reset()
		_, err := disk.Write(data)
		return err
	}}
	prompt := Item{ID: "p", Kind: Prompt, Name: "复核", Text: "核对" + Placeholder}.WithSources(Collection{note}.ExpandNotes())
	if err := book.Change(Collection{note, prompt, {ID: "tmp", Kind: Text, Text: "临时"}}); err != nil {
		t.Fatal(err)
	}
	state, err := Read(&disk)
	if err != nil || len(state.Items) != 2 || !slices.Equal(state.Items[0].Sources(), note.Sources()) ||
		!slices.Equal(state.Items[1].Sources(), prompt.Sources()) || state.Items[1].Sources()[0].Materials != nil {
		t.Fatalf("note or flat prompt did not survive restart: %+v, %v", state, err)
	}
}

func TestShelfNoteSourcesValidation(t *testing.T) {
	root := t.TempDir()
	note := Item{ID: "n", Kind: Text, Text: "材料"}
	job := note
	job.Origin = Origin{Project: "proj", Session: "s", Job: "j", Role: "tool"}
	files := make(Collection, MaxBatch)
	for i := range files {
		id := strconv.Itoa(i)
		files[i] = Item{ID: id, Kind: File, Path: filepath.Join(root, id+".txt")}
	}
	if err := note.WithSources(files[:MaxBatch-1]).validate(); err != nil {
		t.Fatalf("31 attachments and one note: %v", err)
	}
	if err := note.WithSources(files).validate(); !errors.Is(err, ErrBatch) {
		t.Fatalf("32 attachments and one note: %v", err)
	}
	if err := (Item{ID: "p", Kind: Prompt, Name: "总结", Text: "总结"}).WithSources(files).validate(); err != nil {
		t.Fatalf("prompts still accept 32 sources: %v", err)
	}
	for _, invalid := range []Item{
		job.WithSources(files[:1]),
		note.WithSources(Collection{{ID: "asset", Kind: Image, Asset: strings.Repeat("a", 32) + ".png", Name: "封面.png"}}),
		note.WithSources(Collection{{ID: "dir", Kind: Folder, Path: root}}),
		note.WithSources(Collection{{ID: "text", Kind: Text, Text: "嵌套"}}),
		note.WithSources(Collection{{ID: "relative", Kind: File, Path: "a.txt"}}),
		note.WithSources(Collection{{ID: "net", Kind: File, Path: `\\server\share\a.txt`}}),
		note.WithSources(Collection{{ID: "stream", Kind: File, Path: files[0].Path + ":stream"}}),
		note.WithSources(Collection{files[0].WithSources(files[1:2])}),
		note.WithSources(Collection{files[0], files[0]}),
		note.WithSources(Collection{{ID: note.ID, Kind: File, Path: files[0].Path}}),
		{ID: "n", Kind: Text, Text: "未固定附件", Materials: &Collection{files[0]}},
	} {
		if err := invalid.validate(); err == nil {
			t.Errorf("accepted invalid note: %+v, sources %+v", invalid, invalid.Sources())
		}
	}
}

func TestShelfExpandNotesOrderAndIdentity(t *testing.T) {
	root := t.TempDir()
	a := Item{ID: "a", Kind: File, Path: filepath.Join(root, "甲", "说明.pdf")}
	b := Item{ID: "b", Kind: Image, Path: filepath.Join(root, "参考图.png")}
	c := Item{ID: "c", Kind: File, Path: filepath.Join(root, "乙", "说明.pdf")}
	other := b
	other.ID = "another-id"
	plain := Item{ID: "first", Kind: Text, Text: "请一起核对"}
	first := plain.WithSources(Collection{a, b})
	second := Item{ID: "second", Kind: Text, Text: "再复核一遍"}.WithSources(Collection{other, c})
	prompt := Item{ID: "prompt", Kind: Prompt, Name: "复核", Text: "检查"}.WithSources(Collection{c})
	input := Collection{a, first, prompt, second, b}
	got := input.ExpandNotes()
	want := Collection{a, plain, first.Sources()[1], prompt, second.WithSources(nil), second.Sources()[1]}
	if !slices.Equal(got, want) || !slices.Equal(got.ExpandNotes(), want) || len(input[1].Sources()) != 2 {
		t.Fatalf("unexpected order, duplication or mutation: %+v", got)
	}
	batch := Collection{plain, first, plain.WithSources(Collection{a, other}), plain.WithSources(Collection{b, a}), plain.WithSources(Collection{c, b})}
	items, ids, err := (Collection{}).Add(batch)
	if err != nil || len(items) != 4 || len(ids) != 4 {
		t.Fatalf("note identity must include ordered paths, not generated IDs: %+v, %v", items, err)
	}
}
