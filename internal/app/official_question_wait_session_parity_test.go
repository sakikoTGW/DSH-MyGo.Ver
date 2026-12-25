package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Specification: the fixed alpha.2 checkout below, not the installed runtime.
// packages/client/ui-user-questions/src/client/contract/slots.ts:359-383 owns
// the timer on PendingQuestion, independently of the mounted composer/selection;
// :499-508 rejects that carrier's waterfall with ASK_TIMED_OUT and keeps its card.
// packages/interaction/user-questions/src/index.ts:234-245 attaches a wait by
// exact agent/callId; :248-287 maps its timeout to a pending result; :156-194
// permits a later answer only for that Session's continued question.
// packages/interaction/user-questions/src/timed-wait.ts:33-67 suspends the Host
// timer while a Client claim exists. Losing a Client tick while retaining this
// claim must therefore fail the behavior below, rather than pass via Host expiry.
const questionWaitSessionPinned = ".research/benchmark-20261128/github-run-20261128/source-pinned/official-alpha2/deepseek-harness-4b399c39a6d1479cd84ca591b4d7c88e24d38a96"
const questionWaitSessionChild = "DSH_MYGO_QUESTION_WAIT_SESSION_CHILD"
const questionWaitSessionA = "timer-owner-session-a"
const questionWaitSessionB = "timer-owner-session-b"
const questionWaitSessionCallA = "timer-owner-call-a"
const questionWaitSessionCallB = "timer-owner-call-b"
const questionWaitSessionDraftA = "会话 A 超时前保留的草稿"
const questionWaitSessionDraftB = "会话 B 不应被改变的草稿"

// The child owns only a native application event loop, with no native windows.
// Its zero-value Window supplies the real Window.Update dispatch queue, while
// ui.Tester renders and clicks in memory. Ordinary tests never start this loop.
func init() {
	mode := os.Getenv(questionWaitSessionChild)
	if mode == "" {
		return
	}
	if err := runQuestionWaitSessionChild(mode, os.Getenv("DSH_MYGO_QUESTION_WAIT_SESSION_ROOT"), os.Getenv("DSH_MYGO_QUESTION_WAIT_SESSION_FIXTURE"), os.Getenv("DSH_MYGO_QUESTION_WAIT_SESSION_EVIDENCE")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("PASS: automatic question timer kept its originating Session and late reply")
	os.Exit(0)
}

func TestQuestionWaitSessionParityCountdownSurvivesSessionSwitch(t *testing.T) {
	questionWaitSessionParityChild(t, "after-switch")
}

func TestQuestionWaitSessionParityBackgroundAttachUsesRequestSession(t *testing.T) {
	questionWaitSessionParityChild(t, "background-attach")
}

func questionWaitSessionParityChild(t *testing.T, mode string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("the isolated no-window native dispatcher fixture currently targets Windows")
	}
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	pinnedWait := filepath.Join(root, filepath.FromSlash(questionWaitSessionPinned), "packages", "interaction", "user-questions", "src", "timed-wait.ts")
	if _, err := os.Stat(pinnedWait); err != nil {
		t.Fatalf("fixed alpha.2 wait source is required: %v", err)
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Fatalf("Node is required to transform and execute the pinned Host wait: %v", err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	evidence := os.Getenv("DSH_QUESTION_WAIT_SESSION_PARITY_EVIDENCE")
	if evidence == "" {
		evidence = t.ArtifactDir()
	}
	evidence = filepath.Join(evidence, mode)
	if err := os.MkdirAll(evidence, 0o755); err != nil {
		t.Fatal(err)
	}
	evidence, err = os.MkdirTemp(evidence, "run-")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, executable, "-test.run=^$")
	command.Dir = root
	command.Env = append(os.Environ(), questionWaitSessionChild+"="+mode,
		"DSH_MYGO_QUESTION_WAIT_SESSION_ROOT="+root,
		"DSH_MYGO_QUESTION_WAIT_SESSION_FIXTURE="+t.TempDir(),
		"DSH_MYGO_QUESTION_WAIT_SESSION_EVIDENCE="+evidence)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("automatic timer/session ownership: %v\n%s\nEvidence: %s", err, output, evidence)
	}
	if !strings.Contains(string(output), "PASS: automatic question timer kept its originating Session and late reply") {
		t.Fatalf("child returned without its behavior result: %s", output)
	}
	t.Logf("%s\nEvidence: %s", output, evidence)
}

func runQuestionWaitSessionChild(mode, root, fixture, evidence string) error {
	if mode != "after-switch" && mode != "background-attach" {
		return fmt.Errorf("unknown question wait scenario %q", mode)
	}
	results := make(chan error, 1)
	mygo.App.SetName("DSH question wait session fixture")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyProhibited)
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(func() {
		go func() {
			results <- exerciseQuestionWaitSession(mode, root, fixture, evidence)
			mygo.App.Quit()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		return err
	}
	select {
	case err := <-results:
		return err
	default:
		return fmt.Errorf("native dispatcher stopped before the question scenario finished")
	}
}

func exerciseQuestionWaitSession(mode, root, fixture, evidence string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, journal, err := questionWaitSessionBridge(ctx, root, fixture, evidence)
	if err != nil {
		return err
	}
	defer client.Close()
	var a *desktop
	var view *ui.Tester
	var originalA, originalB *interaction
	mygo.RunOnMain(func() {
		selected := questionWaitSessionA
		if mode == "background-attach" {
			selected = questionWaitSessionB
		}
		a = &desktop{ctx: ctx, client: client, window: &mygo.Window{}, sessionID: selected, running: map[string]bool{}}
		view = ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			ui.Column(c).Fill().Padding(24).Gap(16).Children(func() {
				ui.Row(c).Gap(12).Children(func() {
					ui.Button(c, "会话 A").OnClick(func() { a.showSession(dsh.Session{ID: questionWaitSessionA, Title: "会话 A"}) })
					ui.Button(c, "会话 B").OnClick(func() { a.showSession(dsh.Session{ID: questionWaitSessionB, Title: "会话 B"}) })
				})
				ui.Spacer(c)
				if pending := a.pending[a.sessionID]; pending != nil {
					a.questionCardView(c, pending)
				} else {
					appText(c, "当前会话没有待回答问题")
				}
			})
		}, 1000, 850)
		view.SetLocale("zh-CN")
		view.Frame()
	})
	defer mygo.RunOnMain(func() {
		cancel()
		for _, p := range []*interaction{originalA, originalB} {
			if p != nil && p.countdown != nil {
				p.countdown.Stop()
			}
		}
	})
	if _, err := client.Call(ctx, "questionWaitFixture", "begin"); err != nil {
		return fmt.Errorf("start Host question fixture: %w", err)
	}

	// Only real bridge events enter applyEvent. No expiry, timeout command,
	// continued state, deadline, or timer callback is injected by this test.
	receive := func(wanted func(dsh.Event) bool) error {
		waitCtx, stopWait := context.WithTimeout(ctx, 8*time.Second)
		defer stopWait()
		for {
			select {
			case event, ok := <-client.Events():
				if !ok {
					return fmt.Errorf("Host event stream ended")
				}
				var updateErr error
				mygo.RunOnMain(func() {
					a.applyEvent(event)
					if event.Type == "question" && event.Status == "" {
						p := a.findInteraction(event.SessionID, event.CallID)
						if p == nil {
							updateErr = fmt.Errorf("Host question %s/%s was not retained", event.SessionID, event.CallID)
							return
						}
						// Hydrate existing drafts without a fresh editing gesture:
						// editing would intentionally engage and stop the countdown.
						if event.SessionID == questionWaitSessionA {
							originalA, p.Questions[0].Custom = p, questionWaitSessionDraftA
						} else if event.SessionID == questionWaitSessionB {
							originalB, p.Questions[0].Custom = p, questionWaitSessionDraftB
						}
					}
					if event.Type == "question-wait" && event.SessionID == questionWaitSessionA && mode == "after-switch" {
						// Switch in the same UI turn that armed A's timer, before
						// even an already-queued first tick can run.
						updateErr = view.Click("会话 B")
					}
					view.Frame()
					if event.Type == "question-wait" && event.SessionID == questionWaitSessionA {
						if originalA == nil || originalB == nil || originalA.Held || originalA.Engaged || originalA.Focused || originalA.Continued || originalA.Deadline.IsZero() || a.sessionID != questionWaitSessionB {
							updateErr = fmt.Errorf("fixture did not leave pristine timed A behind selected B: A=%+v B=%+v selected=%q", originalA, originalB, a.sessionID)
						} else if updateErr == nil {
							updateErr = questionWaitSessionImage(view, evidence, "b-selected-a-counting.png")
						}
					}
				})
				if updateErr != nil {
					return updateErr
				}
				if wanted(event) {
					return nil
				}
			case <-waitCtx.Done():
				data, _ := os.ReadFile(journal)
				return fmt.Errorf("automatic question timer did not produce the expected Host event: %w\nHost journal:\n%s", waitCtx.Err(), data)
			}
		}
	}
	if err := receive(func(event dsh.Event) bool {
		return event.Type == "question-wait" && event.SessionID == questionWaitSessionA && event.CallID == questionWaitSessionCallA
	}); err != nil {
		return err
	}
	var checkErr error
	if err := receive(func(event dsh.Event) bool {
		return event.Type == "question" && event.SessionID == questionWaitSessionA && event.CallID == questionWaitSessionCallA && event.Status == "continued"
	}); err != nil {
		return err
	}
	if err := questionWaitSessionInspect(ctx, client, false); err != nil {
		return err
	}
	if err := questionWaitSessionJournal(journal, false); err != nil {
		return err
	}
	mygo.RunOnMain(func() {
		if a.sessionID != questionWaitSessionB || a.pending[questionWaitSessionB] != originalB || originalB.Continued || originalB.Submitting || originalB.Questions[0].Custom != questionWaitSessionDraftB || !view.HasText("会话 B 保持等待的问题") {
			checkErr = fmt.Errorf("A's timeout changed selected B: selected=%q B=%+v texts=%v", a.sessionID, originalB, view.Texts())
			return
		}
		if a.findInteraction(questionWaitSessionA, questionWaitSessionCallA) != originalA || !originalA.Continued || originalA.Questions[0].Custom != questionWaitSessionDraftA {
			checkErr = fmt.Errorf("automatic timeout lost A's question or draft: %+v", originalA)
			return
		}
		if checkErr = questionWaitSessionImage(view, evidence, "b-unchanged-a-continued.png"); checkErr != nil {
			return
		}
		if checkErr = view.Click("会话 A"); checkErr != nil {
			return
		}
		answer, answerShown := view.AccessByRole(ui.RoleTextField, "补充回答")
		if !view.HasText("已继续工作，仍可回答") || !answerShown || answer.Value != questionWaitSessionDraftA {
			checkErr = fmt.Errorf("returning to A lost its answerable continued draft: field=%+v shown=%v texts=%v", answer, answerShown, view.Texts())
			return
		}
		if checkErr = questionWaitSessionImage(view, evidence, "a-returned-late-answer.png"); checkErr != nil {
			return
		}
		if checkErr = view.Click("提交回答"); checkErr != nil {
			return
		}
		if !originalA.Submitting {
			checkErr = fmt.Errorf("native submit did not send A's late answer")
			return
		}
		checkErr = view.Click("会话 B")
	})
	if checkErr != nil {
		return checkErr
	}
	if err := receive(func(event dsh.Event) bool {
		return event.Type == "question-resolved" && event.SessionID == questionWaitSessionA && event.CallID == questionWaitSessionCallA
	}); err != nil {
		return err
	}
	if err := questionWaitSessionInspect(ctx, client, true); err != nil {
		return err
	}
	mygo.RunOnMain(func() {
		if a.findInteraction(questionWaitSessionA, questionWaitSessionCallA) != nil || a.sessionID != questionWaitSessionB || a.pending[questionWaitSessionB] != originalB || originalB.Questions[0].Custom != questionWaitSessionDraftB || !view.HasText("会话 B 保持等待的问题") {
			checkErr = fmt.Errorf("late resolution cleared or changed B: selected=%q B=%+v texts=%v", a.sessionID, originalB, view.Texts())
			return
		}
		checkErr = questionWaitSessionImage(view, evidence, "a-resolved-b-unchanged.png")
	})
	if checkErr != nil {
		return checkErr
	}
	return questionWaitSessionJournal(journal, true)
}

func questionWaitSessionInspect(ctx context.Context, client *dsh.Client, answered bool) error {
	raw, err := client.Call(ctx, "questionWaitFixture", "inspect")
	if err != nil {
		return err
	}
	var state struct {
		BPending      bool `json:"bPending"`
		ReplyAccepted bool `json:"replyAccepted"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return err
	}
	if !state.BPending || state.ReplyAccepted != answered {
		return fmt.Errorf("Host changed B or accepted A at the wrong time: %s", raw)
	}
	return nil
}

func questionWaitSessionImage(view *ui.Tester, directory, name string) error {
	file, err := os.Create(filepath.Join(directory, name))
	if err != nil {
		return err
	}
	defer file.Close()
	return png.Encode(file, view.Image())
}

func questionWaitSessionJournal(path string, answered bool) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var attached, timedOut, lateAnswers, timeoutCommands, answerCommands int
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var record struct {
			Kind      string `json:"kind"`
			SessionID string `json:"sessionId"`
			CallID    string `json:"callId"`
			Code      string `json:"code"`
			Command   struct {
				Op        string `json:"op"`
				SessionID string `json:"sessionId"`
				CallID    string `json:"callId"`
			} `json:"command"`
			Answer struct {
				Answers []answerItem `json:"answers"`
			} `json:"answer"`
		}
		if err := json.Unmarshal(line, &record); err != nil {
			return err
		}
		if record.Kind == "request" && (record.Command.Op == "timeout-question" || record.Command.Op == "answer-question") {
			if record.Command.SessionID != questionWaitSessionA || record.Command.CallID != questionWaitSessionCallA {
				return fmt.Errorf("question command used selected B instead of originating A: %s", line)
			}
			if record.Command.Op == "timeout-question" {
				timeoutCommands++
			} else {
				answerCommands++
			}
		}
		switch record.Kind {
		case "wait-attach", "waterfall-ended", "late-answer":
			if record.SessionID != questionWaitSessionA || record.CallID != questionWaitSessionCallA {
				return fmt.Errorf("Host wait or answer changed another request: %s", line)
			}
			if record.Kind == "wait-attach" {
				attached++
			} else if record.Kind == "waterfall-ended" {
				if record.Code != "ASK_TIMED_OUT" {
					return fmt.Errorf("foreground wait ended with a different outcome: %s", line)
				}
				timedOut++
			} else {
				lateAnswers++
				if len(record.Answer.Answers) != 1 || record.Answer.Answers[0].ID != "question-a" || record.Answer.Answers[0].Custom != questionWaitSessionDraftA {
					return fmt.Errorf("late reply did not retain A's draft: %s", line)
				}
			}
		}
	}
	wantAnswers := 0
	if answered {
		wantAnswers = 1
	}
	if attached != 1 || timedOut != 1 || timeoutCommands != 1 || lateAnswers != wantAnswers || answerCommands != wantAnswers {
		return fmt.Errorf("Host lifecycle counts: attach=%d timeout=%d timeout-command=%d late-answer=%d answer-command=%d want-answers=%d\n%s", attached, timedOut, timeoutCommands, lateAnswers, answerCommands, wantAnswers, data)
	}
	return nil
}

func questionWaitSessionBridge(ctx context.Context, root, fixture, evidence string) (*dsh.Client, string, error) {
	node, err := exec.LookPath("node")
	if err != nil {
		return nil, "", err
	}
	source, err := os.ReadFile(filepath.Join(root, "internal", "host", "dsh", "bridge.mjs"))
	if err != nil {
		return nil, "", err
	}
	text := string(source)
	interactionStart := strings.Index(text, "function interactionEvent(")
	interactionEnd := strings.Index(text, "async function handle(command")
	commandStart := strings.Index(text, `    case "timeout-question":`)
	commandEnd := strings.Index(text, `    case "answer-approval":`)
	if interactionStart < 0 || interactionEnd <= interactionStart || commandStart < 0 || commandEnd <= commandStart {
		return nil, "", fmt.Errorf("production bridge interaction/timeout/answer handlers were not found")
	}
	encode := func(value string) string {
		data, _ := json.Marshal(value)
		return string(data)
	}
	pinnedWait := filepath.Join(root, filepath.FromSlash(questionWaitSessionPinned), "packages", "interaction", "user-questions", "src", "timed-wait.ts")
	if _, err := os.Stat(pinnedWait); err != nil {
		return nil, "", err
	}
	transpiledWait := filepath.Join(fixture, "timed-wait.mjs")
	transform := `import { stripTypeScriptTypes } from 'node:module'; import { readFileSync, writeFileSync } from 'node:fs'; writeFileSync(process.argv[2], stripTypeScriptTypes(readFileSync(process.argv[1], 'utf8'), { mode: 'transform' }));`
	compile := exec.CommandContext(ctx, node, "--experimental-transform-types", "--input-type=module", "-e", transform, pinnedWait, transpiledWait)
	if output, err := compile.CombinedOutput(); err != nil {
		return nil, "", fmt.Errorf("transpile pinned Host timer for this Node version: %w: %s", err, output)
	}
	pinnedWait = transpiledWait
	journal := filepath.Join(evidence, "host-wait.jsonl")
	script := strings.NewReplacer(
		"__PINNED_WAIT__", encode(pinnedWait),
		"__JOURNAL__", encode(journal),
		"__INTERACTIONS__", encode(text[interactionStart:interactionEnd]),
		"__COMMANDS__", encode(text[commandStart:commandEnd]),
	).Replace(questionWaitSessionBridgeScript)
	bridge := filepath.Join(fixture, "question-wait-session.mjs")
	if err := os.WriteFile(bridge, []byte(script), 0o600); err != nil {
		return nil, "", err
	}
	lib := filepath.Join(fixture, "node_modules", "@deepseek-ai", "dsh", "lib")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		return nil, "", err
	}
	if err := os.WriteFile(filepath.Join(lib, "profile-boot.js"), []byte("// production interaction functions with the fixed Host wait class\n"), 0o600); err != nil {
		return nil, "", err
	}
	client, err := dsh.New(ctx, dsh.Config{NodePath: node, RuntimeRoot: fixture, BridgePath: bridge, StateDir: filepath.Join(fixture, "state"), WorkingDirectory: root, PermissionMode: "read-only"})
	return client, journal, err
}

// The production bridge and pinned TimedQuestionWait run unchanged. Only Agent
// creation and continued-projection answer authorization are fixture boundaries;
// this does not assert durable projection/inbox parity. Neither fixture timeout
// settlement nor the test calls TimeoutQuestion or questionCountdownExpiredAt.
const questionWaitSessionBridgeScript = `import readline from 'node:readline';
import vm from 'node:vm';
import { appendFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { randomUUID } from 'node:crypto';
const { TimedQuestionWait } = await import(pathToFileURL(__PINNED_WAIT__).href);
const log = value => appendFileSync(__JOURNAL__, JSON.stringify(value) + '\n');
const emit = value => process.stdout.write(JSON.stringify(value) + '\n');
const sessionA = 'timer-owner-session-a', sessionB = 'timer-owner-session-b';
const callA = 'timer-owner-call-a', callB = 'timer-owner-call-b';
const agentA = { session: { id: sessionA } }, agentB = { session: { id: sessionB } };
const questionA = [{ id: 'question-a', header: 'A 的计时问题', question: '会话 A 的问题仍可迟答' }];
const questionB = [{ id: 'question-b', header: 'B 的独立问题', question: '会话 B 保持等待的问题' }];
let wait, began = false, replyAccepted = false;
const sandbox = {
  AbortController, randomUUID, pendingQuestions: new Map(), pendingApprovals: new Map(),
  emitEvent(event) { log({ kind: 'event', event }); emit({ kind: 'event', event }); },
  root: {
    userQuestions: {
      async *attachWait(owner, callId, signal) {
        if (owner !== agentA || callId !== callA) throw new Error('wrong Host wait identity');
        log({ kind: 'wait-attach', sessionId: owner.session.id, callId });
        try { yield* wait.attach(signal); }
        finally { log({ kind: 'wait-release', sessionId: owner.session.id, callId }); }
      },
      answer(owner, callId, answer) {
        const pending = sandbox.pendingQuestions.get(callId);
        if (owner !== agentA || callId !== callA || !pending?.continued || replyAccepted) return false;
        replyAccepted = true;
        log({ kind: 'late-answer', sessionId: owner.session.id, callId, answer });
        return true;
      },
    },
    sessionController: { async resolveAgent(id) { return { agent: id === sessionA ? agentA : agentB }; } },
  },
};
vm.runInNewContext(__INTERACTIONS__ + '; installInteractions(); globalThis.questionWaitCommand = async function(command) { switch(command.op) {' + __COMMANDS__ + ' default: throw new Error("unexpected question operation " + command.op); } };', sandbox);
function begin() {
  if (began) throw new Error('fixture already started');
  began = true;
  void sandbox.__DSH_NATIVE_INTERACTIONS.question({ agent: agentB, callId: callB, questions: questionB }, () => { throw new Error('unexpected B delegation'); });
  const timeout = Object.assign(new Error('ask_user_question timed out before the user answered'), { code: 'ASK_TIMED_OUT' });
  wait = new TimedQuestionWait(Date.now() + 1500, undefined, timeout);
  sandbox.__DSH_NATIVE_INTERACTIONS.question({ agent: agentA, callId: callA, questions: questionA, signal: wait.signal, wait: { callId: callA, timed: true } }, () => { throw new Error('unexpected A delegation'); })
    .then(answer => { log({ kind: 'foreground-answer', sessionId: sessionA, callId: callA, answer }); wait.close(); }, error => {
      log({ kind: 'waterfall-ended', sessionId: sessionA, callId: callA, code: error.code });
      wait.close(error);
    });
}
emit({ kind: 'ready' });
for await (const line of readline.createInterface({ input: process.stdin, crlfDelay: Infinity })) {
  const command = JSON.parse(line);
  log({ kind: 'request', command });
  try {
    if (command.op === 'close') {
      wait?.close(new Error('fixture closed'));
      emit({ kind: 'response', id: command.requestId, ok: true, value: {} });
      break;
    }
    let value;
    if (command.op === 'call') {
      if (command.service === 'questionWaitFixture' && command.method === 'begin') { begin(); value = {}; }
      else if (command.service === 'questionWaitFixture' && command.method === 'inspect') value = { bPending: sandbox.pendingQuestions.has(callB), replyAccepted };
      else value = [];
    } else value = await sandbox.questionWaitCommand(command);
    emit({ kind: 'response', id: command.requestId, ok: true, value });
  } catch (error) {
    emit({ kind: 'response', id: command.requestId, ok: false, error: { code: 'fixture/host', message: error.message } });
  }
}
`
