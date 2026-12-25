package app

import (
	"encoding/json"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
)

func TestPresentationHistoryPreservesProcess(t *testing.T) {
	var transcript transcript
	const call = `{"seq":3,"type":"tool/call","data":{"turn":1,"step":1,"callId":"call-edit","name":"edit","arguments":"{\"file_path\":\"hello.go\",\"old_string\":\"world\",\"new_string\":\"MyGo\"}"}}`
	const result = `{"seq":4,"type":"tool/result","surfaceOp":"append","data":{"turn":1,"step":1,"message":{"role":"tool","toolCallId":"call-edit","source":{"kind":"tool","callId":"call-edit"},"content":[{"type":"text","text":"Updated hello.go"}]},"meta":{"path":"hello.go","diffs":[{"path":"hello.go","oldText":"package main\nfunc hello() {\n  return world\n}","newText":"package main\nfunc hello() {\n  return MyGo\n  // done\n}"}]}}}`
	for _, event := range []string{
		`{"seq":1,"type":"turn/start","data":{"turn":1}}`,
		`{"seq":2,"type":"assistant/message","surfaceOp":"append","data":{"turn":1,"step":1,"message":{"role":"assistant","content":[{"type":"reasoning","text":"需要修改问候语。"},{"type":"tool-call","id":"call-edit","name":"edit","arguments":"{\"file_path\":\"hello.go\"}"}]},"stream":[]}}`,
		call,
	} {
		transcript.applyHistory(dsh.Message{Raw: json.RawMessage(event)})
	}
	if len(transcript.rows) != 2 || transcript.rows[0].Kind != "reasoning" || transcript.rows[0].Text != "需要修改问候语。" {
		t.Fatalf("reasoning and call should stay separate: %+v", transcript.rows)
	}
	if tool := transcript.rows[1].Tool; tool == nil || tool.Status != "running" || tool.Path != "hello.go" {
		t.Fatalf("missing in-flight edit call: %+v", tool)
	}
	transcript.applyEvent(dsh.Event{Type: "approval", CallID: "call-edit", Reason: "需要你的授权"})
	if len(transcript.rows) != 2 || transcript.rows[1].Tool.Status != "pending" || transcript.rows[1].Tool.Detail != "需要你的授权" {
		t.Fatalf("approval should annotate the in-flight call: %+v", transcript.rows[1].Tool)
	}
	transcript.applyEvent(dsh.Event{Type: "approval-resolved", CallID: "call-edit"})
	if transcript.rows[1].Tool.Status != "running" {
		t.Fatalf("resolved approval should resume the call: %+v", transcript.rows[1].Tool)
	}
	for _, event := range []string{
		result,
		`{"seq":5,"type":"todo/write","data":{"todos":[{"content":"改好问候语","status":"completed"},{"content":"运行测试","status":"in_progress"}]}}`,
		`{"seq":6,"type":"goal/change","data":{"kind":"goal/change","version":1,"operation":"create","goal":{"id":"goal-1","revision":1,"objective":"完成问候语修复","phase":"active","maxGoalRounds":4},"roundsStarted":0,"createdAt":1,"updatedAt":1}}`,
	} {
		transcript.applyHistory(dsh.Message{Raw: json.RawMessage(event)})
	}
	transcript.applyEvent(dsh.Event{Type: "tool/result", Raw: json.RawMessage(result)})
	if len(transcript.rows) != 2 {
		t.Fatalf("the result should settle the original call, got %+v", transcript.rows)
	}
	tool := transcript.rows[1].Tool
	if tool == nil || tool.Status != "done" || tool.Detail != "Updated hello.go" || tool.Added != 2 || tool.Removed != 1 {
		t.Fatalf("wrong settled edit result: %+v", tool)
	}
	if len(tool.Diffs) != 1 || tool.Diffs[0].OldText == nil || !strings.Contains(*tool.Diffs[0].OldText, "return world") ||
		!strings.Contains(string(tool.Args), `"new_string":"MyGo"`) || !strings.Contains(string(tool.Result), `"text":"Updated hello.go"`) {
		t.Fatalf("edit diff, arguments, or content lost: %+v", tool)
	}
	if len(transcript.tasks) != 2 || transcript.tasks[1] != (taskRecord{Content: "运行测试", Status: "in_progress"}) {
		t.Fatalf("tasks not restored: %+v", transcript.tasks)
	}
	if transcript.goal == nil || *transcript.goal != (goalRecord{ID: "goal-1", Revision: 1, Objective: "完成问候语修复", Phase: "active", MaxGoalRounds: 4}) {
		t.Fatalf("goal not restored: %+v", transcript.goal)
	}
	transcript.applyEvent(dsh.Event{Type: "turn/start", Raw: json.RawMessage(`{"seq":7,"type":"turn/start","data":{"turn":2}}`)})
	transcript.applyEvent(dsh.Event{Type: "goal/change", Raw: json.RawMessage(`{"seq":8,"type":"goal/change","data":{"kind":"goal/change","version":1,"operation":"clear","cleared":{"id":"goal-1","revision":1},"clearedAt":2}}`)})
	if len(transcript.tasks) != 0 || transcript.goal != nil {
		t.Fatalf("new turn and clear should retire old dock state: %+v %+v", transcript.tasks, transcript.goal)
	}
}

func TestPresentationSettlesStreamedThinkingAndCanceledPrefix(t *testing.T) {
	for _, endBeforeMessage := range []bool{false, true} {
		var transcript transcript
		stream := func(frame string) {
			transcript.applyEvent(dsh.Event{Type: "assistant-stream", Raw: json.RawMessage(`{"type":"assistant-stream","frame":` + frame + `}`)})
		}
		stream(`{"type":"start","attemptId":"a","revision":1,"startedAfterSeq":2,"turn":1,"step":1}`)
		stream(`{"type":"chunk","attemptId":"a","revision":2,"index":0,"time":1,"chunk":{"type":"reasoning-delta","index":0,"text":"思考"}}`)
		stream(`{"type":"chunk","attemptId":"a","revision":3,"index":1,"time":2,"chunk":{"type":"text-delta","index":1,"text":"已找到"}}`)
		if len(transcript.rows) != 2 || !transcript.rows[0].Live || transcript.rows[0].Kind != "reasoning" || transcript.rows[1].Text != "已找到" {
			t.Fatalf("reasoning and visible output should stream separately: %+v", transcript.rows)
		}
		const end = `{"type":"end","attemptId":"a","revision":4,"index":2,"outcome":{"kind":"committed","eventType":"assistant/message","seq":3}}`
		if endBeforeMessage {
			stream(end)
		}
		durable := dsh.Event{Type: "assistant/message", Raw: json.RawMessage(`{"seq":3,"type":"assistant/message","surfaceOp":"append","data":{"turn":1,"step":1,"interrupted":true,"message":{"role":"assistant","content":[{"type":"reasoning","text":"思考"},{"type":"text","text":"已找到"}]},"stream":[]}}`)}
		transcript.applyEvent(durable)
		stream(end)
		transcript.applyHistory(dsh.Message{Raw: durable.Raw})
		if len(transcript.rows) != 2 || transcript.rows[0].Live || transcript.rows[1].Live || transcript.rows[0].Text != "思考" || transcript.rows[1].Text != "已找到" {
			t.Fatalf("settlement must preserve canceled output once, endBeforeMessage=%v: %+v", endBeforeMessage, transcript.rows)
		}
	}
}

// TestPresentationCarriesAssistantMessageUUID checks that every row projected
// from one durable assistant/message carries that message's own id: the
// feedback Remote addresses `deriveEventMessage(event)?.id` and rejects the
// event seq (packages/feedback/message-feedback/src/index.ts:172-175,
// packages/llm/llm/src/message.ts:246-252). Replacement copies and live
// stream rows have no feedback target.
func TestPresentationCarriesAssistantMessageUUID(t *testing.T) {
	const uuid = "5b0c6a3e-2f4d-4c8a-9e71-8a6d5c4b3a20"
	var transcript transcript
	transcript.applyHistory(dsh.Message{Raw: json.RawMessage(`{"seq":2,"type":"assistant/message","surfaceOp":"append","data":{"turn":1,"step":1,"message":{"id":"` + uuid + `","role":"assistant","content":[{"type":"reasoning","text":"想"},{"type":"text","text":"答"}]},"stream":[]}}`)})
	if len(transcript.rows) != 2 {
		t.Fatalf("assistant blocks should project two rows: %+v", transcript.rows)
	}
	for _, row := range transcript.rows {
		if row.MessageID != uuid {
			t.Fatalf("row %q carries message id %q; want the assistant message UUID", row.ID, row.MessageID)
		}
	}
	if transcript.rows[0].ID != "2" || transcript.rows[1].ID != "2:1" {
		t.Fatalf("row identity must stay the event seq: %q, %q", transcript.rows[0].ID, transcript.rows[1].ID)
	}
	// A surface replacement is model-only; it never enters the human transcript,
	// so it must not replace the feedback target either.
	transcript.applyHistory(dsh.Message{Raw: json.RawMessage(`{"seq":3,"type":"assistant/message","surfaceOp":{"op":"replace","startSeq":2,"endSeq":2},"data":{"turn":1,"step":1,"message":{"id":"` + uuid + `","role":"assistant","content":[{"type":"text","text":"压缩后的回答"}]},"stream":[]}}`)})
	if len(transcript.rows) != 2 || transcript.rows[1].Text != "答" {
		t.Fatalf("a replacement copy entered the transcript: %+v", transcript.rows)
	}
	// A live stream row has no durable message yet.
	transcript.applyEvent(dsh.Event{Type: "assistant-stream", Raw: json.RawMessage(`{"type":"assistant-stream","frame":{"type":"start","attemptId":"a","revision":1,"turn":2,"step":1}}`)})
	transcript.applyEvent(dsh.Event{Type: "assistant-stream", Raw: json.RawMessage(`{"type":"assistant-stream","frame":{"type":"chunk","attemptId":"a","revision":2,"index":0,"chunk":{"type":"text-delta","index":0,"text":"流式"}}}`)})
	live := transcript.rows[len(transcript.rows)-1]
	if !live.Live || live.MessageID != "" {
		t.Fatalf("a live row must carry no message UUID: %+v", live)
	}
}

func TestPresentationShowsImageFileAndUnknownBlocks(t *testing.T) {
	var transcript transcript
	const imageID = "sha256:257c060d8e1f456c8dee8ed32b3ffa8aef191e90996a1e0ee2766731a8e3337f"
	transcript.applyHistory(dsh.Message{Raw: json.RawMessage(`{"seq":1,"type":"user/message","surfaceOp":"append","data":{"source":{"kind":"user"},"role":"user","content":[{"type":"image","attachment":{"attachmentId":"` + imageID + `","name":"画面.png","mediaType":"image/png","width":320,"height":240,"bytes":100}},{"type":"file","attachment":{"attachmentId":"sha256:38aecd85d643bba30cad723cc8f1feaf89be5bc101492c63afae1229f4a1acf5","name":"日志.txt","bytes":50}}]},"nativeAttachmentPaths":{"` + imageID + `/画面.png":"E:\\sample\\image"}}`)})
	transcript.applyHistory(dsh.Message{Raw: json.RawMessage(`{"seq":2,"type":"assistant/message","surfaceOp":"append","data":{"turn":1,"step":1,"message":{"role":"assistant","content":[{"type":"plugin-chart","name":{"zh":"测试图"},"points":[3,5,8]}]},"stream":[]}}`)})
	if len(transcript.rows) != 2 {
		t.Fatalf("attachment-only messages and unknown content should survive: %+v", transcript.rows)
	}
	attachments := transcript.rows[0].Attachments
	if len(attachments) != 2 || attachments[0].ID != imageID || attachments[0].Name != "画面.png" || attachments[0].Width != 320 || attachments[0].Height != 240 || attachments[0].Path != `E:\sample\image` || attachments[1].Name != "日志.txt" {
		t.Fatalf("attachment metadata lost: %+v", attachments)
	}
	if !strings.Contains(transcript.rows[1].Text, "plugin-chart") || !strings.Contains(transcript.rows[1].Text, "测试图") {
		t.Fatalf("unknown plugin content lost: %+v", transcript.rows[1])
	}
}

func TestPresentationReopensActiveAttemptAndDockState(t *testing.T) {
	var transcript transcript
	const baseline = `{"type":"snapshot","cursor":5,"records":[{"type":"event","event":{"type":"user/message","seq":4,"surfaceOp":"append","data":{"role":"user","source":{"kind":"user"},"content":[{"type":"text","text":"继续"}]}}}],"projections":{"asOfSeq":5,"values":{"todos":[{"content":"写测试","status":"in_progress"}],"goal":{"goal":{"id":"goal-1","revision":2,"objective":"通过测试","phase":"paused","maxGoalRounds":3},"roundsStarted":1,"createdAt":1,"updatedAt":2}}},"assistantStream":{"revision":3,"activeAttempt":{"attemptId":"a","startedAfterSeq":5,"turn":2,"step":1,"nextIndex":2,"stream":[{"type":"reasoning-chunks","index":0,"time0":1,"dt":[0,1],"texts":["检查","回放"]}]}}}`
	transcript.applyEvent(dsh.Event{Type: "snapshot", Raw: json.RawMessage(baseline)})
	transcript.applyEvent(dsh.Event{Type: "snapshot", Raw: json.RawMessage(baseline)})
	transcript.applyEvent(dsh.Event{Type: "assistant-stream", Raw: json.RawMessage(`{"type":"assistant-stream","frame":{"type":"chunk","attemptId":"a","revision":4,"index":2,"time":3,"chunk":{"type":"reasoning-delta","index":0,"text":"顺序"}}}`)})
	transcript.applyEvent(dsh.Event{Type: "snapshot", Raw: json.RawMessage(baseline)})
	if len(transcript.rows) != 2 || transcript.rows[0].Text != "继续" || transcript.rows[1].Text != "检查回放顺序" || !transcript.rows[1].Live {
		t.Fatalf("reopen must restore the live prefix and append later deltas once: %+v", transcript.rows)
	}
	if len(transcript.tasks) != 1 || transcript.goal == nil || transcript.goal.Phase != "paused" {
		t.Fatalf("opening projections did not restore task and goal: %+v %+v", transcript.tasks, transcript.goal)
	}
}
