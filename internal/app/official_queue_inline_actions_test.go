package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQueueDockInlineEditAndRemoveDuringRunningStep(t *testing.T) {
	carrier := strings.Replace(workspaceListsCarrier56, "if(q.op==='list'", "if(q.op==='queue-update'||q.op==='list'", 1)
	carrier = strings.Replace(carrier, "op:q.op,", "op:q.op==='queue-update'?[q.action.kind,q.itemId,q.action.content?.[0]?.text].filter(Boolean).join('/'):q.op,", 1)
	f := newWorkspaceListsFixtureWithCarrier56(t, carrier)
	a, v := f.a, f.view
	a.running[a.sessionID] = true
	a.addMessage("live", "assistant", "正在核对记录", "", "")
	const first = `{"id":"q1","source":{"kind":"user","rpcId":"r1"},"content":[{"type":"text","text":"整理记录"}]},`
	const second = `{"id":"q2","source":{"kind":"user","rpcId":"r2"},"content":[{"type":"text","text":"保留原图"}]}`
	project := func(seq int, prefix string) {
		a.readDisplayMetadata(json.RawMessage(fmt.Sprintf(`{"type":"projection","seq":%d,"key":"inbox","value":{"next-turn":[%s%s]}}`, seq, prefix, second)))
		v.Frame()
		v.Frame()
		if !v.HasText("保留原图") || !v.HasText("正在核对记录") ||
			v.HasText("整理记录") != strings.Contains(prefix, "整理记录") ||
			v.HasText("导出记录") != strings.Contains(prefix, "导出记录") {
			t.Fatalf("conversation diverged from projection %d: %v", seq, v.Texts())
		}
	}
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err)
		}
		v.Frame()
	}
	accept := func(op string) {
		t.Helper()
		f.release(t, f.nextSessionAsync56(t, op), map[string]any{"accepted": true}, "")
		f.apply(t)
	}
	project(1, first)
	list, ok := v.AccessByRole(ui.RoleList, "会话内容")
	one, found := v.Find("整理记录")
	two, visible := v.Find("保留原图")
	if !ok || !found || !visible || one.Y < list.Bounds.Y || one.Y >= two.Y || two.Y+two.H > list.Bounds.Y+list.Bounds.H {
		t.Fatal("queued messages must appear in order inside the conversation", v.Texts())
	}
	click("编辑排队消息")
	field, ok := v.AccessByRole(ui.RoleTextField, "编辑排队消息")
	if !ok {
		t.Fatal("missing inline editor")
	}
	v.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	v.Key(ui.Cmd, ui.KeyA)
	v.Type("导出记录")
	click("保存排队消息")
	accept("edit/q1/导出记录")
	project(2, strings.Replace(first, "整理记录", "导出记录", 1))
	click("删除排队消息")
	accept("remove/q1")
	project(3, "")
}
