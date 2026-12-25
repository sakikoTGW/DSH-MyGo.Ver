package app

import (
	"bytes"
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

const restoredDismissalSession = "restored-question-dismissal"
const restoredDismissalCall = "snapshot-question-call"

func TestQuestionRestoredDismissalNativeHide(t *testing.T) {
	for _, state := range []string{"open", "continued"} {
		for _, gesture := range []string{"click", "enter"} {
			t.Run(state+"-"+gesture, func(t *testing.T) {
				client, journal := restoredDismissalBridge(t, state)
				updates := make(chan func(), 4)
				a := &desktop{ctx: t.Context(), client: client, sessionID: restoredDismissalSession, running: map[string]bool{}, runtimeUI: func(update func()) { updates <- update }}
				_ = continuedQuestionEvent(t, client, "snapshot")
				a.applyEvent(continuedQuestionEvent(t, client, "question"))
				p := a.pending[restoredDismissalSession]
				if p == nil || p.Continued != (state == "continued") {
					t.Fatalf("snapshot did not restore its question state: %+v", p)
				}
				p.Questions[0].Custom = "关闭后仍须保留的恢复草稿"
				tool := transcriptMessage{ID: "restored-question-row", Tool: &toolRecord{CallID: restoredDismissalCall, Name: "ask_user_question", Status: "done"}}
				view := ui.NewTester(func(c *ui.Context) {
					c.SetTheme(workbenchTheme)
					ui.Column(c).Fill().Padding(24).Gap(16).Children(func() {
						a.toolView(c, tool)
						if current := a.pending[restoredDismissalSession]; current != nil && !current.Hidden {
							a.questionCardView(c, current)
						} else {
							appText(c, "问题面板已隐藏，可从工具记录重新回答")
						}
					})
				}, 900, 620)
				view.SetLocale("zh-CN")
				view.Frame()
				restoredDismissalImage(t, state+"-"+gesture+"-restored.png", view)
				if gesture == "enter" {
					focusQuestionSubmissionOption(t, view, "收起问题面板")
					view.Key(0, ui.KeyEnter)
				} else if err := view.Click("收起问题面板"); err != nil {
					t.Fatal(err)
				}
				if p.Hidden || !p.Submitting || a.pending[restoredDismissalSession] != p {
					t.Fatalf("close changed the restored card before transport acknowledgement: %+v", p)
				}
				continuedQuestionUpdate(t, updates)
				view.Frame()
				if !p.Hidden || p.Submitting || p.Notice != "" || a.findInteraction(restoredDismissalSession, p.ID) != p || a.pending[restoredDismissalSession] != nil || p.Questions[0].Custom != "关闭后仍须保留的恢复草稿" || !view.HasText("问题面板已隐藏，可从工具记录重新回答") {
					t.Fatalf("snapshot-keyed close did not hide and retain the draft: %+v texts=%v", p, view.Texts())
				}
				restoredDismissalImage(t, state+"-"+gesture+"-hidden.png", view)
				if err := view.Click("回答"); err != nil {
					t.Fatal(err)
				}
				view.Frame()
				if p.Hidden || a.pending[restoredDismissalSession] != p || p.Questions[0].Custom != "关闭后仍须保留的恢复草稿" || !view.HasText("恢复的问题可以关闭并重新打开吗？") {
					t.Fatalf("the real tool row did not reopen the restored draft: %+v texts=%v", p, view.Texts())
				}
				restoredDismissalImage(t, state+"-"+gesture+"-reopened.png", view)
				data, err := os.ReadFile(journal)
				if err != nil {
					t.Fatal(err)
				}
				dismissals := 0
				for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
					var record struct {
						Event *struct {
							Type string `json:"type"`
						} `json:"event"`
						Request *struct {
							Op        string `json:"op"`
							SessionID string `json:"sessionId"`
							CallID    string `json:"callId"`
						} `json:"request"`
						LiveWaiters int `json:"liveWaiters"`
						Result      struct {
							Accepted  bool   `json:"accepted"`
							Dismissal string `json:"dismissal"`
						} `json:"result"`
					}
					if err := json.Unmarshal(line, &record); err != nil {
						t.Fatal(err)
					}
					if record.Event != nil && record.Event.Type == "question-resolved" {
						t.Fatalf("hiding a restored card resolved its Host question: %s", line)
					}
					if record.Request == nil {
						continue
					}
					if record.Request.Op != "dismiss-question" || record.Request.SessionID != restoredDismissalSession || record.Request.CallID != restoredDismissalCall || record.LiveWaiters != 0 || !record.Result.Accepted || record.Result.Dismissal != "hide" {
						t.Fatalf("restored close mutated a waterfall or sent another operation: %s", line)
					}
					dismissals++
				}
				if dismissals != 1 {
					t.Fatalf("native close sent %d commands, want one: %s", dismissals, data)
				}
			})
		}
	}
}

func TestQuestionRestoredDismissalScopeAndCleanup(t *testing.T) {
	client, _ := restoredDismissalBridge(t, "continued")
	_ = continuedQuestionEvent(t, client, "snapshot")
	_ = continuedQuestionEvent(t, client, "question")
	assertDismiss := func(session, call string, accepted bool) {
		t.Helper()
		hidden, err := client.DismissQuestion(t.Context(), session, call)
		if accepted {
			if err != nil || !hidden {
				t.Fatalf("known snapshot identity %s/%s was not hidden: hidden=%v err=%v", session, call, hidden, err)
			}
		} else if err == nil || hidden || !strings.Contains(err.Error(), "unknown or no longer pending question") {
			t.Fatalf("unrecognized snapshot identity %s/%s was accepted: hidden=%v err=%v", session, call, hidden, err)
		}
	}
	assertDismiss(restoredDismissalSession, restoredDismissalCall, true)
	assertDismiss("another-session", restoredDismissalCall, false)
	assertDismiss("", restoredDismissalCall, false)
	assertDismiss(restoredDismissalSession, "unknown-call", false)
	if _, err := client.Call(t.Context(), "fixture", "replace", "replacement-question-call"); err != nil {
		t.Fatal(err)
	}
	_ = continuedQuestionEvent(t, client, "snapshot")
	_ = continuedQuestionEvent(t, client, "question")
	assertDismiss(restoredDismissalSession, restoredDismissalCall, false)
	assertDismiss(restoredDismissalSession, "replacement-question-call", true)
	if _, err := client.Call(t.Context(), "fixture", "replace", ""); err != nil {
		t.Fatal(err)
	}
	_ = continuedQuestionEvent(t, client, "snapshot")
	assertDismiss(restoredDismissalSession, "replacement-question-call", false)
	if _, err := client.Call(t.Context(), "fixture", "replace", "after-empty-call"); err != nil {
		t.Fatal(err)
	}
	_ = continuedQuestionEvent(t, client, "snapshot")
	_ = continuedQuestionEvent(t, client, "question")
	assertDismiss(restoredDismissalSession, "after-empty-call", true)
	if _, err := client.Call(t.Context(), "fixture", "stop"); err != nil {
		t.Fatal(err)
	}
	assertDismiss(restoredDismissalSession, "after-empty-call", false)
}

func restoredDismissalImage(t *testing.T, name string, view *ui.Tester) {
	t.Helper()
	dir := os.Getenv("DSH_QUESTION_RESTORED_DISMISSAL_EVIDENCE")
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

// Production snapshot following and dismissal run over dsh.Client's real pipe;
// the external session-controller stream supplies deterministic Host snapshots.
func restoredDismissalBridge(t *testing.T, state string) (*dsh.Client, string) {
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
	followStart, followEnd := strings.Index(source, "async function stopFollower("), strings.Index(source, "function startControl(")
	start, end := strings.Index(source, "function interactionEvent("), strings.Index(source, "async function handle(command")
	if followStart < 0 || followEnd <= followStart || start < 0 || end <= start {
		t.Fatal("production question restoration and dismissal functions were not found")
	}
	program := source[followStart:followEnd] + "\n" + source[start:end] + "\ninstallInteractions(); globalThis.startFollower = startFollower; globalThis.stopFollower = stopFollower; globalThis.dismissQuestion = dismissQuestion;"
	encoded, _ := json.Marshal(program)
	encodedState, _ := json.Marshal(state)
	script := strings.NewReplacer("__SOURCE__", string(encoded), "__STATE__", string(encodedState)).Replace(restoredDismissalBridgeScript)
	dir := t.TempDir()
	bridge := filepath.Join(dir, "restored-question-dismissal.mjs")
	if err := os.WriteFile(bridge, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(dir, "node_modules", "@deepseek-ai", "dsh", "lib")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "profile-boot.js"), []byte("// protocol fixture\n"), 0o600); err != nil {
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

const restoredDismissalBridgeScript = `import readline from 'node:readline';
import vm from 'node:vm';
import { appendFileSync } from 'node:fs';
const state = __STATE__;
const sessionId = 'restored-question-dismissal';
const emit = value => process.stdout.write(JSON.stringify(value) + '\n');
const log = value => appendFileSync(process.argv[1] + '.jsonl', JSON.stringify(value) + '\n');
const pendingQuestions = new Map();
let cursor = 0;
let waiting;
const frames = [];
const snapshot = callId => ({type:'snapshot',cursor:++cursor,projections:{values:{userQuestions:{active:callId ? [{callId,state,questions:[{id:'restored',header:'恢复问题关闭验收',question:'恢复的问题可以关闭并重新打开吗？'}]}] : []}}}});
async function deliver(frame) {
  await new Promise(done => {
    const item = {frame,done};
    if (waiting) { const next = waiting; waiting = undefined; next(item); }
    else frames.push(item);
  });
}
const sandbox = {
  AbortController, pendingQuestions, pendingApprovals:new Map(), followers:new Map(), followCursors:new Map(),
  snapshotWithPaths: frame => frame,
  eventFromFrame: () => { throw new Error('unexpected non-snapshot Host frame'); },
  jsonError: error => ({message:error.message}),
  emitEvent(event) { log({event}); emit({kind:'event',event}); },
  root:{sessionController:{async *follow(request,signal) {
    const stop = () => { if (waiting) { const next = waiting; waiting = undefined; next(null); } };
    signal.addEventListener('abort',stop,{once:true});
    try {
      yield snapshot('snapshot-question-call');
      while (!signal.aborted) {
        const item = frames.length ? frames.shift() : await new Promise(resolve => { waiting = resolve; });
        if (!item) return;
        yield item.frame;
        item.done();
      }
    } finally { signal.removeEventListener('abort',stop); }
  }}},
};
vm.runInNewContext(__SOURCE__, sandbox);
emit({kind:'ready'});
sandbox.startFollower(sessionId);
for await (const line of readline.createInterface({input:process.stdin,crlfDelay:Infinity})) {
  const command = JSON.parse(line);
  try {
    let value;
    if (command.op === 'close') {
      await sandbox.stopFollower(sessionId);
      emit({kind:'response',id:command.requestId,ok:true,value:{}});
      break;
    } else if (command.op === 'dismiss-question') {
      value = sandbox.dismissQuestion(command);
      log({request:command,result:value,liveWaiters:pendingQuestions.size});
    } else if (command.op === 'call' && command.service === 'fixture') {
      if (command.method === 'replace') await deliver(snapshot(command.args[0]));
      else if (command.method === 'stop') await sandbox.stopFollower(sessionId);
      else throw new Error('unsupported fixture stream operation');
      value = {};
    } else throw new Error('unexpected question operation ' + command.op);
    emit({kind:'response',id:command.requestId,ok:true,value});
  } catch (error) {
    log({request:command,error:error.message,liveWaiters:pendingQuestions.size});
    emit({kind:'response',id:command.requestId,ok:false,error:{code:'fixture/host',message:error.message}});
  }
}
`
