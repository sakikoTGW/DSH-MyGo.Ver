package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestScanFileMentions(t *testing.T) {
	cases := []struct {
		text string
		want []string // "path|label"
	}{
		{"@src/app.go please look", []string{"src/app.go|app.go"}},
		{"先看 @internal\\app\\x.go，再看这里", []string{"internal\\app\\x.go|x.go"}},
		{`@"C:\my docs\a.txt" and more`, []string{`C:\my docs\a.txt|a.txt`}},
		{"@[标题](dsh-session:abc) 不是文件", nil},
		{"mail me@example.com", nil},
		{"@ and @ alone", nil},
		{"@docs/ 目录", []string{"docs/|docs"}},
	}
	for _, tc := range cases {
		got := scanFileMentions(tc.text)
		if len(got) != len(tc.want) {
			t.Fatalf("%q: got %d mentions, want %d (%+v)", tc.text, len(got), len(tc.want), got)
		}
		for i, want := range tc.want {
			ref := got[i]
			if ref.Path+"|"+ref.Label != want {
				t.Errorf("%q: mention %d = %q|%q, want %q", tc.text, i, ref.Path, ref.Label, want)
			}
			if ref.Start < 0 || ref.End > len(tc.text) || ref.Start >= ref.End {
				t.Errorf("%q: mention %d has bad span %d..%d", tc.text, i, ref.Start, ref.End)
			}
		}
	}
}

func TestSingleImageFit(t *testing.T) {
	cases := []struct {
		width, height float32
		wantW, wantH  float32
	}{
		{400, 300, 240, 180},
		{100, 100, 100, 100}, // never scaled past its natural size
		{1000, 100, 240, 60}, // tall ratio clamped to 4
		{50, 1000, 50, 200},  // wide ratio clamped to 0.25
		{0, 0, 240, 240},     // unknown dimensions keep a square frame
	}
	for _, tc := range cases {
		width, height := singleImageFit(tc.width, tc.height)
		if width != tc.wantW || height != tc.wantH {
			t.Errorf("singleImageFit(%g,%g) = %gx%g, want %gx%g", tc.width, tc.height, width, height, tc.wantW, tc.wantH)
		}
	}
}

// TestScanUserInlineRefs covers file, skill and session chips in reading order,
// and the boundary that keeps a path like /usr/bin from reading as a skill.
func TestScanUserInlineRefs(t *testing.T) {
	cases := []struct {
		text string
		want []string // "label|kind"
	}{
		{"看 @a.go 和 /review 然后 @b.go", []string{"a.go|file", "review|skill", "b.go|file"}},
		{"@[会话标题](dsh-session:abc) 里说的", []string{"会话标题|session"}},
		{`@[源\\会话\]中文🙂](dsh-session:InMxIg) 里说的`, []string{`源\会话]中文🙂|session`}},
		{`@[旧\\路径\]标题](dsh-session:legacy-id)`, []string{`旧\路径]标题|session`}},
		{"路径 /usr/bin 不是技能", nil},
		{"只有 /review", []string{"review|skill"}},
		{"没有引用 @ alone", nil},
	}
	for _, tc := range cases {
		refs := scanUserInlineRefs(tc.text)
		if len(refs) != len(tc.want) {
			t.Fatalf("%q: got %d refs (%+v), want %d", tc.text, len(refs), refs, len(tc.want))
		}
		for i, want := range tc.want {
			if got := refs[i].Label + "|" + refs[i].Kind; got != want {
				t.Errorf("%q: ref %d = %q, want %q", tc.text, i, got, want)
			}
		}
	}
}

func TestReferenceLabels(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{"看 @src/app.go 和 @README.md", []string{"app.go", "README.md"}},
		{"@[会话标题](dsh-session:abc) 里说的", []string{"会话标题"}},
		{`@[源\\会话\]中文🙂](dsh-session:InMxIg) 和 @[源\\会话\]中文🙂](dsh-session:legacy-id)`, []string{`源\会话]中文🙂`}},
		{"用 /review 然后 @internal/x.go", []string{"/review", "x.go"}},
		{"重复 @a.go 再 @a.go", []string{"a.go"}},
		{"没有引用", nil},
	}
	for _, tc := range cases {
		got := referenceLabels(tc.text)
		if len(got) != len(tc.want) {
			t.Fatalf("%q: got %v, want %v", tc.text, got, tc.want)
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Errorf("%q: label %d = %q, want %q", tc.text, i, got[i], tc.want[i])
			}
		}
	}
}
func TestUserTextViewRendersFileMentions(t *testing.T) {
	a := &desktop{}
	img := ui.Render(func(c *ui.Context) {
		a.userTextView(c, transcriptMessage{ID: "m1", Role: "user", Text: "看 @internal/app/richview.go 这个文件"})
	}, 640, 200, 1)
	if img == nil {
		t.Fatal("userTextView rendered nothing")
	}
}
