package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// The protocol fixture evaluates the production bridge's interaction functions;
// it does not reimplement the keyed/unkeyed decision or waterfall cancellation.
func questionDismissalParityBridge(t *testing.T, mode string) (*dsh.Client, string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("Node is required for the production bridge dismissal fixture: %v", err)
	}
	source, err := os.ReadFile(filepath.Join("internal", "host", "dsh", "bridge.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(source), "function interactionEvent(")
	end := strings.Index(string(source), "async function handle(command")
	if start < 0 || end <= start {
		t.Fatal("production interaction and dismissal functions were not found")
	}
	encodedSource, err := json.Marshal(string(source[start:end]))
	if err != nil {
		t.Fatal(err)
	}
	encodedMode, _ := json.Marshal(mode)
	script := strings.ReplaceAll(questionDismissalParityScript, "__SOURCE__", string(encodedSource))
	script = strings.ReplaceAll(script, "__MODE__", string(encodedMode))
	dir := t.TempDir()
	bridge := filepath.Join(dir, "question-dismissal.mjs")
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
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	client, err := dsh.New(ctx, dsh.Config{
		NodePath: node, RuntimeRoot: dir, BridgePath: bridge,
		StateDir: filepath.Join(dir, "state"), WorkingDirectory: dir, PermissionMode: "read-only",
	})
	if err != nil {
		t.Fatalf("start production-function bridge fixture: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, bridge + ".jsonl"
}

func applyQuestionDismissalParityUpdate(t *testing.T, updates <-chan func()) {
	t.Helper()
	select {
	case update := <-updates:
		update()
	case <-time.After(time.Minute):
		t.Fatal("question dismissal never reached its UI-owner dispatcher")
	}
}

func TestQuestionDismissalParityCloseThroughHost(t *testing.T) {
	for _, mode := range []string{"keyed", "unkeyed", "refused", "unconfirmed"} {
		t.Run(mode, func(t *testing.T) {
			client, logPath := questionDismissalParityBridge(t, mode)
			updates := make(chan func(), 4)
			a := &desktop{ctx: t.Context(), client: client, sessionID: "question-dismissal-parity", runtimeUI: func(update func()) { updates <- update }}
			callID := "official-call-id"
			if mode == "unkeyed" {
				callID = "bridge-generated-question-id"
			} else if mode == "refused" {
				callID = "missing-call-id"
			}
			pending := questionInteraction(callID, json.RawMessage(`[{"id":"scope","header":"关闭行为验收","question":"尚未提交的问题"}]`))
			pending.Questions[0].Custom = "保留尚未提交的草稿"
			a.enqueueInteraction(a.sessionID, pending)
			next := questionInteraction("next-call", json.RawMessage(`[{"id":"next","question":"下一条请求"}]`))
			a.enqueueInteraction(a.sessionID, next)
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Padding(24).Children(func() {
					if current := a.pending[a.sessionID]; current != nil && !current.Hidden {
						a.questionCardView(c, current)
					} else {
						appText(c, "问题面板已隐藏")
					}
				})
			}, 900, 620)
			view.SetLocale("zh-CN")
			view.Frame()
			if err := view.Click("收起问题面板"); err != nil {
				t.Fatal(err)
			}
			if pending.Hidden || !pending.Submitting || a.pending[a.sessionID] != pending || !view.HasText("尚未提交的问题") {
				t.Fatalf("close settled before Host acknowledgement: hidden=%v submitting=%v current=%p texts=%v", pending.Hidden, pending.Submitting, a.pending[a.sessionID], view.Texts())
			}
			writeQuestionSubmissionParityImage(t, "dismiss-"+mode+"-awaiting.png", view)
			_ = view.Click("收起问题面板")
			applyQuestionDismissalParityUpdate(t, updates)
			view.Frame()
			if pending.Submitting || pending.Questions[0].Custom != "保留尚未提交的草稿" || pending.Questions[0].Skipped {
				t.Fatalf("dismissal changed the draft or remained busy: %+v", pending)
			}
			switch mode {
			case "keyed":
				if !pending.Hidden || a.findInteraction(a.sessionID, pending.ID) != pending || a.pending[a.sessionID] != next || len(a.pendingQueue[a.sessionID]) != 1 || !view.HasText("下一条请求") || view.HasText("尚未提交的问题") {
					t.Fatalf("keyed dismissal must retain the hidden request and promote the next seat: hidden=%v current=%p queue=%d texts=%v", pending.Hidden, a.pending[a.sessionID], len(a.pendingQueue[a.sessionID]), view.Texts())
				}
			case "unkeyed":
				if a.pending[a.sessionID] != next || len(a.pendingQueue[a.sessionID]) != 0 || !view.HasText("下一条请求") {
					t.Fatalf("unkeyed cancellation did not promote the next request: current=%p next=%p texts=%v", a.pending[a.sessionID], next, view.Texts())
				}
			default:
				if pending.Hidden || a.pending[a.sessionID] != pending || pending.Notice == "" || !view.HasText("无法关闭问题") || !view.HasText("尚未提交的问题") {
					t.Fatalf("unconfirmed close lost the visible request/error: hidden=%v current=%p notice=%q texts=%v", pending.Hidden, a.pending[a.sessionID], pending.Notice, view.Texts())
				}
			}
			writeQuestionSubmissionParityImage(t, "dismiss-"+mode+"-settled.png", view)
			data, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			dismissals := 0
			for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
				var record struct {
					Request struct {
						Op        string          `json:"op"`
						SessionID string          `json:"sessionId"`
						CallID    string          `json:"callId"`
						Answer    json.RawMessage `json:"answer"`
					} `json:"request"`
					Pending       bool   `json:"pending"`
					RejectionCode string `json:"rejectionCode"`
				}
				if err := json.Unmarshal(line, &record); err != nil {
					t.Fatal(err)
				}
				if record.Request.Op == "answer-question" || len(record.Request.Answer) != 0 {
					t.Fatalf("close fabricated an answer: %s", line)
				}
				if record.Request.Op != "dismiss-question" {
					continue
				}
				dismissals++
				if record.Request.SessionID != a.sessionID || record.Request.CallID != callID {
					t.Fatalf("dismissal addressed a different request: %s", line)
				}
				if mode == "unkeyed" {
					if record.Pending || record.RejectionCode != "ASK_CANCELLED" {
						t.Fatalf("production bridge did not cancel the unkeyed waterfall: %s", line)
					}
				} else if !record.Pending || record.RejectionCode != "" {
					t.Fatalf("hidden/refused dismissal settled the Host waterfall: %s", line)
				}
			}
			if dismissals != 1 {
				t.Fatalf("close sent %d dismissal requests, want one: %s", dismissals, data)
			}
		})
	}
}

const questionDismissalParityScript = `
import { appendFileSync } from 'node:fs';
import { createInterface } from 'node:readline';
import { runInNewContext } from 'node:vm';
const mode = __MODE__;
const pendingQuestions = new Map();
let rejectionCode = '';
const sandbox = {
  pendingApprovals: new Map(), pendingQuestions, AbortController,
  randomUUID: () => 'bridge-generated-question-id',
  emitEvent: () => {},
};
sandbox.globalThis = sandbox;
const dismiss = runInNewContext(__SOURCE__ + '; installInteractions(); dismissQuestion', sandbox);
const request = { agent: { session: { id: 'question-dismissal-parity' } }, questions: [{ id: 'scope', question: '尚未提交的问题' }] };
if (mode !== 'unkeyed') request.callId = 'official-call-id';
void sandbox.__DSH_NATIVE_INTERACTIONS.question(request, () => { throw new Error('unexpected delegation'); })
  .catch(error => { rejectionCode = error.code; });
const emit = value => process.stdout.write(JSON.stringify(value) + '\n');
const record = (request, result) => appendFileSync(process.argv[1] + '.jsonl', JSON.stringify({
  request, result, pending: pendingQuestions.size !== 0, rejectionCode,
}) + '\n');
emit({ kind: 'ready' });
for await (const line of createInterface({ input: process.stdin, crlfDelay: Infinity })) {
  const command = JSON.parse(line);
  if (command.op === 'close') {
    emit({ kind: 'response', id: command.requestId, ok: true });
    break;
  }
  try {
    let value;
    if (command.op === 'dismiss-question') {
      value = mode === 'unconfirmed' ? { accepted: false, dismissal: 'hide' } : dismiss(command);
      await Promise.resolve();
    }
    record(command, value);
    emit({ kind: 'response', id: command.requestId, ok: true, value });
  } catch (error) {
    record(command, { error: error.message });
    emit({ kind: 'response', id: command.requestId, ok: false, error: { code: 'fixture/refused', message: error.message } });
  }
}
`
