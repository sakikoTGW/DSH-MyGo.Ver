package app

import (
	"context"
	"encoding/json"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

const continuedQuestionSession = "continued-question-lifecycle"
const continuedQuestionRaw = `[{"id":"scope","header":"迟答生命周期验收","question":"继续工作后还要保留哪项说明？","options":[{"label":"保留原有选项"}]}]`

func TestQuestionContinuedInitialAndTurnLifecycle(t *testing.T) {
	for _, ending := range []dsh.Event{{Type: "turn/end"}, {Type: "status", Status: "ready"}, {Type: "error"}} {
		t.Run(ending.Type+ending.Status, func(t *testing.T) {
			a := &desktop{running: map[string]bool{continuedQuestionSession: true}}
			a.enqueueInteraction(continuedQuestionSession, &interaction{ID: "expired-approval"})
			a.applyEvent(dsh.Event{Type: "question", SessionID: continuedQuestionSession, CallID: "continued", Status: "continued", Questions: json.RawMessage(continuedQuestionRaw)})
			p := a.findInteraction(continuedQuestionSession, "continued")
			if p == nil || !p.Continued || questionWaitStatus(p) != "已继续工作，仍可回答" {
				t.Fatalf("restored continued state = %+v", p)
			}
			p.Questions[0].Custom = "不能丢失的迟答草稿"
			a.enqueueInteraction(continuedQuestionSession, questionInteraction("expired-question", json.RawMessage(continuedQuestionRaw)))
			other := questionInteraction("other-continued", json.RawMessage(continuedQuestionRaw))
			other.Continued, other.Hidden = true, true
			a.enqueueInteraction(continuedQuestionSession, other)
			ending.SessionID = continuedQuestionSession
			a.applyEvent(ending)
			if a.pending[continuedQuestionSession] != p || len(a.pendingQueue[continuedQuestionSession]) != 1 || a.pendingQueue[continuedQuestionSession][0] != other || p.Questions[0].Custom != "不能丢失的迟答草稿" {
				t.Fatalf("ending lost a continued draft or retained stale requests: current=%+v queue=%+v", a.pending[continuedQuestionSession], a.pendingQueue[continuedQuestionSession])
			}
			a.applyEvent(dsh.Event{Type: "question-resolved", SessionID: continuedQuestionSession, CallID: p.ID})
			if a.pending[continuedQuestionSession] != nil || a.findInteraction(continuedQuestionSession, other.ID) != other || !other.Hidden {
				t.Fatal("resolved did not retain the hidden continued call outside the visible seat")
			}
			a.applyEvent(dsh.Event{Type: "question-resolved", SessionID: continuedQuestionSession, CallID: other.ID})
			if a.pending[continuedQuestionSession] != nil || len(a.pendingQueue[continuedQuestionSession]) != 0 {
				t.Fatal("resolved left a continued request")
			}
		})
	}
}

func TestQuestionContinuedRearmsOnlyForegroundSubmission(t *testing.T) {
	a := &desktop{}
	p := questionInteraction("call", json.RawMessage(continuedQuestionRaw))
	p.Timed, p.Submitting = true, true
	p.Questions[0].Custom = "原始草稿"
	p.Deadline = time.Now().Add(time.Hour)
	a.enqueueInteraction(continuedQuestionSession, p)
	continued := dsh.Event{Type: "question", SessionID: continuedQuestionSession, CallID: p.ID, Status: "continued"}
	a.applyEvent(continued)
	if !p.Continued || p.Submitting || p.Notice != "回答未送达，工作已继续，请再提交一次。" || !p.Deadline.IsZero() || p.Questions[0].Custom != "原始草稿" {
		t.Fatalf("continued failed to re-arm foreground submission: %+v", p)
	}
	p.Submitting, p.Notice = true, ""
	a.applyEvent(continued)
	a.applyEvent(dsh.Event{Type: "question-wait", SessionID: continuedQuestionSession, CallID: p.ID, RemainingMs: 5000})
	if !p.Continued || !p.Submitting || p.Notice != "" || !p.Deadline.IsZero() {
		t.Fatalf("duplicate state or stale wait unlocked a late reply: %+v", p)
	}
}

func continuedQuestionEvent(t *testing.T, client *dsh.Client, kind string) dsh.Event {
	t.Helper()
	select {
	case event := <-client.Events():
		if event.Type != kind {
			t.Fatalf("event type = %q, want %q: %+v", event.Type, kind, event)
		}
		return event
	case <-time.After(time.Minute):
		t.Fatalf("bridge never emitted %s", kind)
		return dsh.Event{}
	}
}

func continuedQuestionUpdate(t *testing.T, updates <-chan func()) {
	t.Helper()
	select {
	case update := <-updates:
		update()
	case <-time.After(time.Minute):
		t.Fatal("question reply never reached the UI owner")
	}
}

func continuedQuestionView(t *testing.T, client *dsh.Client) (*desktop, *interaction, *ui.Tester, chan func()) {
	t.Helper()
	updates := make(chan func(), 8)
	a := &desktop{ctx: t.Context(), client: client, sessionID: continuedQuestionSession, running: map[string]bool{}, runtimeUI: func(update func()) { updates <- update }}
	a.applyEvent(continuedQuestionEvent(t, client, "question"))
	p := a.pending[continuedQuestionSession]
	if p == nil {
		t.Fatal("Host question did not reach the composer")
	}
	p.Questions[0].Custom = "  保留超时前的原始草稿  "
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
			if current := a.pending[continuedQuestionSession]; current != nil {
				a.questionCardView(c, current)
			} else {
				appText(c, "问题已处理")
			}
		})
	}, 900, 620)
	view.SetLocale("zh-CN")
	view.Frame()
	return a, p, view, updates
}

func TestQuestionContinuedHostLateReply(t *testing.T) {
	for _, source := range []string{"live", "restored"} {
		for _, gesture := range []string{"click", "enter"} {
			t.Run(source+"-"+gesture, func(t *testing.T) {
				client, logPath := continuedQuestionBridge(t, source)
				a, p, view, updates := continuedQuestionView(t, client)
				if source == "live" {
					if err := client.TimeoutQuestion(t.Context(), continuedQuestionSession, p.ID); err != nil {
						t.Fatal(err)
					}
					a.applyEvent(continuedQuestionEvent(t, client, "question"))
				}
				for _, event := range []dsh.Event{{Type: "turn/end"}, {Type: "status", Status: "ready"}, {Type: "error"}} {
					event.SessionID = continuedQuestionSession
					a.applyEvent(event)
				}
				view.Frame()
				if a.pending[continuedQuestionSession] != p || !p.Continued || !view.HasText("已继续工作，仍可回答") {
					t.Fatalf("ended turn lost its late-reply surface: %+v texts=%v", p, view.Texts())
				}
				continuedQuestionImage(t, source+"-"+gesture+"-continued.png", view)
				if gesture == "enter" {
					focusQuestionSubmissionOption(t, view, "保留原有选项")
					view.Key(0, ui.KeyEnter)
				} else {
					view.Click("提交回答")
				}
				if !p.Submitting {
					t.Fatal("native gesture did not submit the continued draft")
				}
				continuedQuestionUpdate(t, updates)
				view.Frame()
				if a.pending[continuedQuestionSession] != p || !p.Submitting {
					t.Fatal("transport acknowledgment removed the question before resolved")
				}
				continuedQuestionImage(t, source+"-"+gesture+"-awaiting-resolved.png", view)
				a.applyEvent(continuedQuestionEvent(t, client, "question-resolved"))
				view.Frame()
				if a.pending[continuedQuestionSession] != nil || !view.HasText("问题已处理") {
					t.Fatal("Host resolved did not remove the answered call")
				}
				continuedQuestionImage(t, source+"-"+gesture+"-resolved.png", view)
				data, err := os.ReadFile(logPath)
				if err != nil {
					t.Fatal(err)
				}
				log := string(data)
				if strings.Count(log, `"kind":"late-answer"`) != 1 || !strings.Contains(log, `"custom":"保留超时前的原始草稿"`) || !strings.Contains(log, `"callId":"continued-call"`) {
					t.Fatalf("Host did not receive exactly the preserved draft: %s", log)
				}
				if source == "live" && !strings.Contains(log, `"code":"ASK_TIMED_OUT"`) {
					t.Fatalf("production timeout did not end the live waterfall: %s", log)
				}
				if source == "restored" && !strings.Contains(log, `"kind":"resolve-agent"`) {
					t.Fatalf("restored late answer did not use the production fallback: %s", log)
				}
			})
		}
	}
}

func TestQuestionContinuedOldReceiptPreservesRearmedDraft(t *testing.T) {
	client, _ := continuedQuestionBridge(t, "restored")
	a, p, view, updates := continuedQuestionView(t, client)
	p.Continued = false
	view.Frame()
	view.Click("提交回答")
	a.applyEvent(dsh.Event{Type: "question", SessionID: continuedQuestionSession, CallID: p.ID, Status: "continued"})
	continuedQuestionUpdate(t, updates)
	view.Frame()
	if a.pending[continuedQuestionSession] != p || p.Submitting || p.Questions[0].Custom != "  保留超时前的原始草稿  " || !view.HasText("回答未送达，工作已继续，请再提交一次。") {
		t.Fatalf("old foreground receipt consumed the re-armed draft: %+v texts=%v", p, view.Texts())
	}
	continuedQuestionImage(t, "foreground-receipt-after-continued.png", view)
	a.applyEvent(continuedQuestionEvent(t, client, "question-resolved"))
}

func TestQuestionContinuedHostRefusalKeepsDraft(t *testing.T) {
	client, _ := continuedQuestionBridge(t, "refused")
	a, p, view, updates := continuedQuestionView(t, client)
	view.Click("提交回答")
	continuedQuestionUpdate(t, updates)
	view.Frame()
	if a.pending[continuedQuestionSession] != p || p.Submitting || p.Questions[0].Custom != "  保留超时前的原始草稿  " || !strings.Contains(p.Notice, "unknown or no longer pending question") || !view.HasText("操作未确认。") {
		t.Fatalf("failed late reply lost its draft or error: %+v texts=%v", p, view.Texts())
	}
	continuedQuestionImage(t, "late-reply-refused.png", view)
}

func continuedQuestionImage(t *testing.T, name string, view *ui.Tester) {
	t.Helper()
	dir := os.Getenv("DSH_QUESTION_CONTINUED_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, view.Image()); err != nil {
		t.Fatal(err)
	}
}

// The fixture runs the production interaction functions and timeout/answer
// command branches over the real dsh.Client transport; only Host services vary.
func continuedQuestionBridge(t *testing.T, mode string) (*dsh.Client, string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("internal", "host", "dsh", "bridge.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	start, end := strings.Index(source, "function interactionEvent("), strings.Index(source, "async function handle(command")
	commands, commandsEnd := strings.Index(source, `    case "timeout-question": {`), strings.Index(source, `    case "answer-approval": {`)
	if start < 0 || end <= start || commands < 0 || commandsEnd <= commands {
		t.Fatal("production continued-question functions were not found")
	}
	program := source[start:end] + "\nasync function continuedCommand(command) { switch(command.op) {\n" + source[commands:commandsEnd] + "\ndefault: throw new Error('unsupported fixture command'); } }\nglobalThis.continuedCommand = continuedCommand; installInteractions();"
	encoded, _ := json.Marshal(program)
	encodedMode, _ := json.Marshal(mode)
	encodedQuestions, _ := json.Marshal(continuedQuestionRaw)
	script := strings.NewReplacer("__SOURCE__", string(encoded), "__MODE__", string(encodedMode), "__QUESTIONS__", string(encodedQuestions)).Replace(continuedQuestionBridgeScript)
	dir := t.TempDir()
	bridge := filepath.Join(dir, "continued-question.mjs")
	if err := os.WriteFile(bridge, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(dir, "node_modules", "@deepseek-ai", "dsh", "lib")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "profile-boot.js"), []byte("// transport fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	client, err := dsh.New(ctx, dsh.Config{NodePath: node, RuntimeRoot: dir, BridgePath: bridge, StateDir: filepath.Join(dir, "state"), WorkingDirectory: dir, PermissionMode: "read-only"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, bridge + ".jsonl"
}

const continuedQuestionBridgeScript = `import readline from 'node:readline';
import vm from 'node:vm';
import { appendFileSync } from 'node:fs';
import { randomUUID } from 'node:crypto';
const mode = __MODE__;
const questions = JSON.parse(__QUESTIONS__);
const sessionId = 'continued-question-lifecycle';
const callId = 'continued-call';
const log = (value) => appendFileSync(process.argv[1] + '.jsonl', JSON.stringify(value) + '\n');
const emit = (value) => process.stdout.write(JSON.stringify(value) + '\n');
const agent = { session: { id: sessionId } };
const sandbox = {
  AbortController, randomUUID, pendingQuestions: new Map(), pendingApprovals: new Map(),
  emitEvent(event) { log({kind:'event',event}); emit({kind:'event', event}); },
  root: {
    userQuestions: { answer(owner, id, answer) { log({kind:'late-answer',sessionId:owner.session.id,callId:id,answer}); return mode !== 'refused'; } },
    sessionController: { async resolveAgent(id) { log({kind:'resolve-agent',sessionId:id}); return {agent}; } },
  },
};
vm.runInNewContext(__SOURCE__, sandbox);
emit({kind:'ready'});
if (mode === 'live') {
  sandbox.__DSH_NATIVE_INTERACTIONS.question({agent,callId,questions}, () => { throw new Error('unexpected delegation'); })
    .then(answer => log({kind:'waterfall-answer',answer}), error => log({kind:'waterfall-ended',code:error.code}));
} else {
  sandbox.emitEvent({type:'question',sessionId,callId,questions,status:'continued'});
}
for await (const line of readline.createInterface({input:process.stdin,crlfDelay:Infinity})) {
  const command = JSON.parse(line);
  try {
    if (command.op === 'close') { emit({kind:'response',id:command.requestId,ok:true,value:{}}); break; }
    const value = await sandbox.continuedCommand(command);
    emit({kind:'response',id:command.requestId,ok:true,value});
  } catch (error) { emit({kind:'response',id:command.requestId,ok:false,error:{code:'fixture/host',message:error.message}}); }
}
`
