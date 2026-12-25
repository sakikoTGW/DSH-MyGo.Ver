package shelf

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestShelfComposeSlotAndOrder(t *testing.T) {
	root := t.TempDir()
	first := Item{Kind: File, Path: filepath.Join(root, "乙.txt")}
	second := Item{Kind: Folder, Path: root}
	items := Collection{Plain("原文" + Placeholder), first, second, Plain("末尾")}
	parts, err := Compose(Request{Items: items, Instruction: "比较[" + Placeholder + "]"})
	if err != nil || len(parts) != 5 {
		t.Fatalf("parts %v: %v", parts, err)
	}
	if parts[0].Text != "比较[原文"+Placeholder+"\n\n" || parts[2].Text != "\n\n" || parts[4].Text != "\n\n末尾]" ||
		parts[1].Ref == nil || *parts[1].Ref != first || parts[3].Ref == nil || *parts[3].Ref != second {
		t.Fatalf("wrong material order or placeholder substitution: %+v", parts)
	}
	parts[1].Ref.Name = "new"
	if items[1] != first {
		t.Fatal("reference aliases original material")
	}
}

func TestShelfComposeReadableSources(t *testing.T) {
	origin := Origin{Project: "C:/private", Session: "session-id", Message: "message-id", Role: "assistant", Conversation: "会话 A", Turn: 7}
	r := Request{Quote: true, Items: Collection{
		{Kind: Message, Text: "第一行\n第二行", Origin: origin}, Plain("摘录"),
	}}
	parts, err := Compose(r)
	want := "【材料 1 · 会话 A · 第 7 轮 · 助手】\n> 第一行\n> 第二行\n\n【材料 2】\n> 摘录"
	if err != nil || len(parts) != 1 || parts[0].Text != want {
		t.Fatalf("unexpected quoted content or leaked private fields: %v, %v", parts, err)
	}
	if label := origin.Label(true); label != "会话 A · Turn 7 · Assistant" {
		t.Fatalf("English source: %q", label)
	}
}

func TestShelfComposeCodeFence(t *testing.T) {
	code := Item{Kind: Code, Text: "示例\n```go\nfn()\n```\n", Language: "m`d"}
	parts, err := Compose(Request{Instruction: "解释", Items: Collection{code}})
	want := "解释\n\n````md\n示例\n```go\nfn()\n```\n````"
	if err != nil || len(parts) != 1 || parts[0].Text != want {
		t.Fatalf("unsafe nested code fence: %v, %v", parts, err)
	}
}

func TestShelfComposeLimits(t *testing.T) {
	full := strings.Repeat("x", 600<<10) + "尾部"
	parts, err := Compose(Request{Instruction: Placeholder, Items: Collection{Plain(full), Plain(full)}})
	if err != nil || len(parts) != 1 || parts[0].Text != full+"\n\n"+full {
		t.Fatalf("long text changed: %v", err)
	}
	for _, tc := range []struct {
		request Request
		want    error
	}{
		{Request{}, ErrSelect},
		{Request{Instruction: Placeholder}, ErrSelect},
		{Request{Instruction: Placeholder + Placeholder}, ErrPrompt},
		{Request{Instruction: strings.Repeat("x", MaxPrompt+1)}, ErrPrompt},
		{Request{Items: make(Collection, MaxBatch+1)}, ErrBatch},
	} {
		if got, err := Compose(tc.request); !errors.Is(err, tc.want) || len(got) != 0 {
			t.Errorf("got %d parts and %v, want %v", len(got), err, tc.want)
		}
	}
}
