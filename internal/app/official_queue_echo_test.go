package app

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestBusySendAppearsInChatBeforeAdmission(t *testing.T) {
	for _, tc := range []struct {
		action string
		w, h   int
	}{{"enter", 1100, 720}, {"click", 560, 480}} {
		t.Run(tc.action, func(t *testing.T) {
			a := readingDesktop(t, readingMessages(20))
			client, _ := composerWireBridge(t)
			a.client, a.runtimes[a.project.Path].client = client, client
			updates := composerAsync65(t, a)
			a.running[a.sessionID], a.focusInput = true, true
			v := readingView(a, tc.w, tc.h)
			const prompt = "再核对一下导出记录。"
			v.Type(prompt)
			scrollReading(t, v, -1200)
			if a.timeline.AtEnd() {
				t.Fatal("expected to be reading history")
			}
			if tc.action == "click" {
				if err := v.Click("排队发送"); err != nil {
					t.Fatal(err)
				}
			} else {
				v.Key(0, ui.KeyEnter)
			}
			check := func(status string) {
				t.Helper()
				v.Frame()
				area, ok := v.AccessByRole(ui.RoleList, "会话内容")
				b, found := v.Find(prompt)
				if !ok || !a.timeline.AtEnd() || !found || b.Y < area.Bounds.Y || b.Y+b.H > area.Bounds.Y+area.Bounds.H || (status != "" && !v.HasText(status)) {
					t.Fatalf("expected %q at chat tail: bubble=%+v list=%+v texts=%q", status, b, area.Bounds, v.Texts())
				}
			}
			check("发送中…")
			queue := a.queueDockRows()
			if len(queue) != 1 || queue[0].RPCID == "" {
				t.Fatal("expected one queued submission with a request ID")
			}
			rpc := queue[0].RPCID
			for a.sending[a.sessionID] {
				select {
				case apply := <-updates:
					apply()
				case <-time.After(5 * time.Second):
					t.Fatal("no send acknowledgement")
				}
			}
			item := fmt.Sprintf(`{"id":"q","source":{"kind":"user","rpcId":%q},"content":[{"type":"text","text":%q}]}`, rpc, prompt)
			a.readDisplayMetadata(json.RawMessage(`{"type":"projection","seq":50,"key":"inbox","value":{"next-turn":[` + item + `]}}`))
			a.addMessage("stream", "assistant", "正在检查导出文件。", "", "")
			check("已排队")
			readingShot(t, v, "queue-"+tc.action)
			if body, ok := v.Find("正在检查导出文件。"); !ok {
				t.Fatal("missing current reply")
			} else if bubble, _ := v.Find(prompt); bubble.Y <= body.Y {
				t.Fatal("pending message moved above the current reply")
			}
			scrollReading(t, v, -1200)
			a.applyEvent(dsh.Event{Type: "user/message", SessionID: a.sessionID, Raw: json.RawMessage(`{"type":"user/message","seq":51,"data":` + item + `}`)})
			v.Frame()
			if a.timeline.AtEnd() {
				t.Fatal("late delivery interrupted reading")
			}
			a.timeline.ScrollToEnd()
			check("")
			if v.HasText("已排队") || len(a.queueDockRows()) != 0 {
				t.Fatal("delivery left an extra queued bubble")
			}
		})
	}
}

func TestQueuedChatBeforeFirstRecordedMessage(t *testing.T) {
	a := readingDesktop(t, nil)
	a.running[a.sessionID] = true
	v := readingView(a, 640, 480)
	id := a.echoComposerSubmission("", []attachmentRecord{{Name: "notes.md"}}, true)
	rpc := a.transcript.echoRPCID(id)
	v.Frame()
	if !v.HasText("notes.md") || !v.HasText("发送中…") {
		t.Fatal("attachment missing before admission", v.Texts())
	}
	a.readDisplayMetadata(json.RawMessage(fmt.Sprintf(`{"type":"projection","seq":1,"key":"inbox","value":{"next-turn":[{"id":"q1","source":{"kind":"user","rpcId":%q},"content":[{"type":"file","attachment":{"attachmentId":"doc","name":"notes.md"}}]}]}}`, rpc)))
	v.Frame()
	if !v.HasText("notes.md") || !v.HasText("已排队") || v.HasText("发送中…") || len(a.transcript.echoes) != 0 {
		t.Fatal("inbox handoff returned to the empty screen", v.Texts())
	}
}
