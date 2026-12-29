package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestChatToolPathDoesNotCoverDisclosure(t *testing.T) {
	for _, width := range []int{360, 940} {
		a := &desktop{expanded: map[string]bool{}}
		a.project.Path = t.TempDir()
		const name = "清单.txt"
		if err := os.WriteFile(filepath.Join(a.project.Path, name), []byte("附件齐全"), 0600); err != nil {
			t.Fatal(err)
		}
		msg := stepToolMessage("read1", "read", "done", "{}")
		msg.Tool.Path = name
		view := ui.NewTester(func(c *ui.Context) { a.toolView(c, msg) }, width, 320)
		view.Frame()
		if err := view.Click(name); err != nil || !a.previewOpen || a.previewText != "附件齐全" || a.expanded["tool:read1"] {
			t.Fatalf("width %d: file target did not exclusively open the preview: %v", width, err)
		}
		a.previewOpen = false
		if err := view.Click(toolLabel(msg.Tool)); err != nil || a.previewOpen || !a.expanded["tool:read1"] {
			t.Fatalf("width %d: row did not exclusively expand tool details: %v", width, err)
		}
	}
}

func TestChatMotionStreamingStep(t *testing.T) {
	a, apply := liveStepFixture(t)
	apply("turn/start", 1, `{"turn":1}`)
	apply("user/message", 2, `{"content":[{"type":"text","text":"检查文件"}]}`)
	a.running[a.sessionID] = true
	stream := func(raw string) {
		a.applyEvent(dsh.Event{Type: "assistant-stream", SessionID: a.sessionID, Raw: []byte(raw)})
	}
	stream(`{"type":"start","attemptId":"step","turn":1,"step":1,"revision":1}`)
	stream(`{"type":"chunk","attemptId":"step","revision":2,"index":0,"chunk":{"type":"reasoning-delta","index":0,"text":"核对"}}`)
	view := readingView(a, 980, 640)
	before := a.transcript.chat
	// A standalone live reasoning row previews a line once it is complete.
	stream(`{"type":"chunk","attemptId":"step","revision":3,"index":1,"chunk":{"type":"reasoning-delta","index":0,"text":"文件清单\n"}}`)
	view.Frame()
	checkLiveReplyProjection(t, a)
	if a.transcript.chat != before {
		t.Fatal("live event rebuilt the projection")
	}
	if !view.HasText("核对文件清单") {
		t.Fatalf("stale reasoning preview: %q", view.Texts())
	}
}

func TestChatMotionStepRestsBetweenSweeps(t *testing.T) {
	a := &desktop{}
	row := flowRow{key: "test", messages: []transcriptMessage{stepToolMessage("one", "read", "running", `{"file_path":"清单.xlsx"}`)}}
	frames := 0
	view := ui.NewTester(func(c *ui.Context) {
		frames++
		a.chatStepGroupView(c, row)
	}, 420, 120)
	view.Frame()
	initial := frames
	view.Advance(1100 * time.Millisecond)
	if frames == initial {
		t.Fatal("missing title sweep")
	}
	pause := frames
	view.Advance(300 * time.Millisecond)
	if frames != pause {
		t.Fatalf("idle highlight caused %d redraws", frames-pause)
	}
	view.Advance(200 * time.Millisecond)
	if frames == pause {
		t.Fatal("next sweep never resumed")
	}
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	view.Frame()
	view.Advance(100 * time.Millisecond)
	settled := frames
	view.Advance(2 * time.Second)
	if frames != settled {
		t.Fatal("reduced motion kept scheduling sweep frames")
	}
}

func TestChatMotionFollow(t *testing.T) {
	for _, tc := range []struct {
		width  int
		reduce bool
	}{{1100, false}, {540, false}, {1100, true}} {
		t.Run(fmt.Sprintf("width%d/reduced%t", tc.width, tc.reduce), func(t *testing.T) {
			a := readingDesktop(t, readingMessages(18))
			view := readingView(a, tc.width, 720)
			view.SetPreferences(ui.Preferences{ReduceMotion: tc.reduce})
			view.Frame()
			previousY := func() float32 {
				question, ok := view.Find("帮我核对第 18 版的导出记录。")
				if !ok || !a.timeline.AtEnd() {
					t.Fatalf("lost previous question or tail at %v", view.Now())
				}
				return question.Y
			}
			before := previousY()
			snap := func(i int) {
				if !tc.reduce && os.Getenv("MYGO_CHAT_READING_ARTIFACTS") != "" {
					readingShot(t, view, fmt.Sprintf("motion-%d-%02d", tc.width, i))
				}
			}
			snap(0)
			a.addMessage("new", "assistant", "我还核对了附件的大小和修改时间，两项都和导出记录一致。", "", "")
			view.Frame()
			snap(1)
			first := previousY()
			last := first
			var middle float32
			for i := 2; i <= 14; i++ {
				view.Advance(time.Second / 60)
				snap(i)
				y := previousY()
				if y > last+.5 {
					t.Fatalf("follow overshot or reversed: %v -> %v", last, y)
				}
				if i == 4 {
					middle = y
				}
				last = y
			}
			view.Advance(300 * time.Millisecond)
			end := previousY()
			if end >= before-1 || last != end {
				t.Fatalf("tail did not settle: %v -> %v -> %v", before, last, end)
			}
			if tc.reduce {
				if first != end {
					t.Fatalf("reduced motion glided: %v -> %v", first, end)
				}
			} else if !(first == before && before > middle && middle > end) {
				t.Fatalf("expected continuous follow: %v -> %v -> %v -> %v", before, first, middle, end)
			}
		})
	}
}

func TestChatMotionManualScrollCancelsFollow(t *testing.T) {
	a := readingDesktop(t, readingMessages(18))
	view := readingView(a, 1100, 720)
	a.addMessage("new", "assistant", "我还核对了附件的大小和修改时间，两项都和导出记录一致。", "", "")
	view.Frame()
	view.Advance(35 * time.Millisecond)
	scrollReading(t, view, -320)
	anchor, ok := view.Find("帮我核对第 17 版的导出记录。")
	if !ok || a.timeline.AtEnd() {
		t.Fatal("could not scroll away from the live reply")
	}
	view.Advance(320 * time.Millisecond)
	after, ok := view.Find("帮我核对第 17 版的导出记录。")
	if !ok || after.Y != anchor.Y || a.timeline.AtEnd() {
		t.Fatalf("a pending glide moved the reading position: %v -> %v", anchor.Y, after.Y)
	}
}
