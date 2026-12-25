package shelf

import (
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestItemsBatchOrderAndIdentity(t *testing.T) {
	root := t.TempDir()
	a := Item{Kind: File, Path: filepath.Join(root, "工作区 甲", "同名.txt")}
	b := Item{Kind: File, Path: filepath.Join(root, "工作区 乙", "同名.txt")}
	old := a
	old.ID, old.Pinned, old.Name = "first", true, "自定义名称"
	items := Collection{{ID: "other", Kind: Text, Text: "保留"}, old}
	before := slices.Clone(items)
	a.Path = filepath.Dir(a.Path) + "/nested/../同名.txt"
	batch := Collection{b, a, b, Plain("最后")}
	raw := slices.Clone(batch)
	got, ids, err := items.Add(batch)
	if err != nil || len(got) != 4 || len(ids) != 3 {
		t.Fatalf("batch returned %v, ids %v, error %v", got, ids, err)
	}
	if got[0].Path != b.Path || got[0].Title() != "同名.txt" || got[1] != old ||
		got[2].Text != "最后" || got[3] != before[0] || !slices.Equal(ids, []string{got[0].ID, old.ID, got[2].ID}) {
		t.Fatalf("unexpected order or lost identity: %v, ids %v", got, ids)
	}
	picked, err := got.Pick([]string{ids[2], ids[0]})
	if err != nil || !slices.Equal(picked, Collection{got[2], got[0]}) {
		t.Fatalf("pick ignored selection order: %v, %v", picked, err)
	}
	if _, err := got.Pick([]string{old.ID, "gone"}); !errors.Is(err, ErrMissing) {
		t.Fatalf("missing item: %v", err)
	}
	got[1].Name = "修改副本"
	if !slices.Equal(items, before) || !slices.Equal(batch, raw) {
		t.Fatal("Add modified a source collection")
	}
}

func TestItemsImmutableEditsAndSaved(t *testing.T) {
	items := Collection{
		{ID: "t", Kind: Text, Text: "临时"},
		{ID: "p", Kind: Prompt, Name: "总结", Text: "总结 " + Placeholder},
		{ID: "f", Kind: Message, Text: "保留", Pinned: true},
	}
	before := slices.Clone(items)
	edited := items[0]
	edited.Name = "新名"
	replaced, err := items.Replace(edited)
	if err != nil || replaced[0] != edited {
		t.Fatalf("replace: %v, %v", replaced, err)
	}
	if _, err := items.Replace(Item{ID: "gone"}); !errors.Is(err, ErrMissing) {
		t.Fatalf("missing replacement: %v", err)
	}
	edited.Text = " "
	if _, err := items.Replace(edited); !errors.Is(err, ErrText) {
		t.Fatalf("invalid replacement: %v", err)
	}
	removed := items.Remove([]string{"t", "f"})
	saved, all := items.Saved(false), items.Saved(true)
	if !slices.Equal(removed, before[1:2]) || !slices.Equal(saved, before[1:]) || !slices.Equal(all, before) {
		t.Fatalf("remove %v, saved %v, all %v", removed, saved, all)
	}
	removed[0].Name, saved[0].Name, all[0].Name = "a", "b", "c"
	if !slices.Equal(items, before) {
		t.Fatal("editing a derived slice changed the original")
	}
}

func TestItemsFilterAndOrigins(t *testing.T) {
	v := Item{Kind: Code, Language: "Go", Name: "示例", Text: "func CardCount()", Origin: Origin{Conversation: "项目讨论", Session: "private-id"}}
	for _, query := range []string{"", "  GO ", "例", "讨论", "CoDE", "cardcount"} {
		if !v.Matches(query) {
			t.Errorf("missing match for %q", query)
		}
	}
	if v.Matches("private-id") || !(Item{Path: "board/素材"}).Matches("BOARD") {
		t.Fatal("filter must search paths but not internal session IDs")
	}
	other := v
	other.Origin.Session = "different"
	got, _, err := (Collection{}).Add(Collection{v, other, v})
	if err != nil || len(got) != 2 {
		t.Fatalf("origins collapsed: %v, %v", got, err)
	}
	if Preview(" 甲\n\t🧭乙 ", 2) != "甲 🧭…" || Plain("https://example.org/a").Kind != Link || Plain("https://example.org/a 说明").Kind != Text {
		t.Fatal("unexpected Unicode preview or URL classification")
	}
}

func TestItemsContentLimits(t *testing.T) {
	fullText := strings.Repeat("甲", 100000)
	fullPrompt := Placeholder + strings.Repeat("x", MaxPrompt-len(Placeholder))
	fullName := strings.Repeat("a", MaxName)
	if _, _, err := (Collection{}).Add(Collection{Plain(fullText), {Kind: Prompt, Name: fullName, Text: fullPrompt}}); err != nil {
		t.Fatal(err)
	}
	items := Collection{{ID: "keep", Kind: Text, Text: "original"}}
	for _, tc := range []struct {
		item Item
		want error
	}{
		{Plain(" \n\t"), ErrText},
		{Plain("a\x00b"), ErrText},
		{Plain("\xff"), ErrText},
		{Plain(fullText + "\x00"), ErrText},
		{Item{Kind: Prompt, Name: " ", Text: "hello"}, ErrName},
		{Item{Kind: Prompt, Name: fullName + "x", Text: "hello"}, ErrName},
		{Item{Kind: Prompt, Name: "总结", Text: fullPrompt + "x"}, ErrPrompt},
		{Item{Kind: Prompt, Name: "总结", Text: Placeholder + Placeholder}, ErrPrompt},
		{Item{Kind: "unknown", Text: "hello"}, ErrItem},
	} {
		out, ids, err := items.Add(Collection{Plain("valid"), tc.item})
		if !errors.Is(err, tc.want) || len(out) != 0 || len(ids) != 0 || items[0].Text != "original" {
			t.Errorf("invalid batch: got %v, want %v, returned %d items and %d ids", err, tc.want, len(out), len(ids))
		}
	}
}

func TestItemsAssetsAndPaths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "本地.png")
	base := strings.Repeat("a0", 16)
	asset := base + ".png"
	image := Item{Kind: Image, Name: "封面.png", Asset: asset}
	if _, _, err := (Collection{}).Add(Collection{image, {Kind: Folder, Path: filepath.Dir(path)}}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../" + asset, base + ".a/b", base + ".a\\b", base + "..png", base + ".PNG", base[1:] + ".png", base + "." + strings.Repeat("a", 13)} {
		if ValidAsset(bad) {
			t.Errorf("accepted invalid asset %q", bad)
		}
	}
	for _, bad := range []Item{
		{Kind: File, Path: "relative.txt"}, {Kind: File, Path: path + "\x00"}, {Kind: File, Path: path + "\n"},
		{Kind: Image, Asset: "../" + asset, Name: "x"}, {Kind: Image, Asset: asset},
		{Kind: Image, Asset: asset, Path: path, Name: "x"}, {Kind: Folder, Asset: asset, Name: "x"},
	} {
		if _, _, err := (Collection{}).Add(Collection{bad}); !errors.Is(err, ErrPath) {
			t.Errorf("accepted invalid file %+v: %v", bad, err)
		}
	}
}

func TestItemsCollectionLimits(t *testing.T) {
	items := make(Collection, MaxItems)
	for i := range items {
		items[i] = Item{ID: strconv.Itoa(i), Kind: Text, Text: "item " + strconv.Itoa(i)}
	}
	if err := items.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := items.Add(Collection{Plain("overflow")}); !errors.Is(err, ErrFull) {
		t.Fatalf("item limit: %v", err)
	}
	if _, _, err := items.Add(items[:MaxBatch]); err != nil {
		t.Fatalf("re-adding duplicates at capacity: %v", err)
	}
	if _, _, err := items.Add(items[:MaxBatch+1]); !errors.Is(err, ErrBatch) {
		t.Fatalf("batch limit: %v", err)
	}
	if _, err := items.Pick(make([]string, MaxBatch+1)); !errors.Is(err, ErrBatch) {
		t.Fatalf("pick limit: %v", err)
	}
	if err := (Collection{items[0], items[0]}).Validate(); !errors.Is(err, ErrItem) {
		t.Fatalf("duplicate ID: %v", err)
	}
	items = items[:MaxMetadataBytes/32768]
	text := strings.Repeat("x", 32768)
	for i := range items {
		items[i].Origin.Conversation = text
	}
	if err := items.Validate(); err != nil {
		t.Fatalf("exact byte limit: %v", err)
	}
	items[0].Name = "x"
	if err := items.Validate(); !errors.Is(err, ErrFull) {
		t.Fatalf("metadata beyond byte limit: %v", err)
	}
}
