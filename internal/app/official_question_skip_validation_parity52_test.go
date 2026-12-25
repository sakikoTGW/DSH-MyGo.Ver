package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Pinned alpha.2 QuestionComposer.tsx:450-460 clears old feedback before
// submitDrafts(:374-379) reports an earlier unanswered question. A final Skip
// must keep that new validation visible without submitting an incomplete batch.
func TestQuestionSkipIncompleteParity52KeepsValidation(t *testing.T) {
	f := newQuestionSkipParity52Fixture(t)
	f.skipLastWithMissingFirst(t)
	if f.pending.Notice != "请先完成这道问题。" || !f.view.HasText("请先完成这道问题。") {
		t.Errorf("final Skip erased the earlier unanswered question's feedback: notice=%q page=%d texts=%v", f.pending.Notice, f.pending.Page, f.view.Texts())
	}
}

func TestQuestionSkipIncompleteParity52CanSubmitAfterRepair(t *testing.T) {
	for _, repair := range []string{"answer", "explicit-skip"} {
		t.Run(repair, func(t *testing.T) {
			f := newQuestionSkipParity52Fixture(t)
			f.skipLastWithMissingFirst(t)
			want := []answerItem{
				{ID: "scope", Selected: []string{}},
				{ID: "notes", Selected: []string{}},
			}
			if repair == "answer" {
				if err := f.view.Click("补充回答"); err != nil {
					t.Fatal(err)
				}
				f.view.Type("  补齐首题的回答  ")
				f.view.Key(0, ui.KeyEnter)
				want[0].Custom = "补齐首题的回答"
			} else {
				f.clickButton(t, "跳过")
			}
			f.view.Frame()
			f.view.Frame()
			f.image(t, "repaired-before-submit")
			if f.pending.Page != 1 || f.pending.Notice != "" || f.pending.Submitting || !f.pending.Questions[1].Skipped {
				t.Fatalf("repair did not return to the retained final Skip: page=%d notice=%q submitting=%v lastSkipped=%v", f.pending.Page, f.pending.Notice, f.pending.Submitting, f.pending.Questions[1].Skipped)
			}
			f.assertNoSubmit(t, "repaired-before-submit")
			f.clickButton(t, "跳过")
			f.view.Frame()
			f.image(t, "submitted")
			if !f.pending.Submitting || f.pending.Notice != "" {
				t.Fatalf("completed batch did not enter submission: submitting=%v notice=%q", f.pending.Submitting, f.pending.Notice)
			}
			select {
			case update := <-f.updates:
				update()
			case <-time.After(15 * time.Second):
				t.Fatal("the real answer transport never returned to the UI owner")
			}
			f.view.Frame()
			f.image(t, "transport-acknowledged")
			if f.a.pending[questionSkipParity52Session] != f.pending || !f.pending.Submitting || f.pending.Notice != "" {
				t.Fatalf("transport receipt lost the question before its resolution event: %+v", f.pending)
			}
			f.a.applyEvent(questionSkipParity52Event(t, f.client, "question-resolved"))
			f.view.Frame()
			f.view.Frame()
			f.image(t, "resolved")
			if f.a.pending[questionSkipParity52Session] != nil || !f.view.HasText("问题已处理") {
				t.Fatal("the production answer resolution did not remove the completed card")
			}
			requests, waterfalls := 0, 0
			for _, record := range f.journal(t, "submitted") {
				if record.Kind == "request" && record.Request.Op == "answer-question" {
					requests++
					if record.Request.SessionID != questionSkipParity52Session || record.Request.CallID != questionSkipParity52Call || !reflect.DeepEqual(record.Request.Answer.Answers, want) {
						t.Errorf("answer transport changed the batch or its owner: %+v; want %#v", record.Request, want)
					}
				}
				if record.Kind == "waterfall-answer" {
					waterfalls++
					if !reflect.DeepEqual(record.Answer.Answers, want) {
						t.Errorf("the production waterfall received %#v, want %#v", record.Answer.Answers, want)
					}
				}
			}
			if requests != 1 || waterfalls != 1 {
				t.Errorf("completed batch sent %d answer commands and settled %d waterfalls, want one each", requests, waterfalls)
			}
		})
	}
}

func TestQuestionSkipIncompleteParity52NonFinalSkipClearsOldNotice(t *testing.T) {
	f := newQuestionSkipParity52Fixture(t)
	// Enter on an unselected option validates the existing batch, rather than
	// selecting that option (QuestionComposer.tsx:582-586).
	focusQuestionSubmissionOption(t, f.view, "首题选项甲")
	f.view.Key(0, ui.KeyEnter)
	f.view.Frame()
	f.view.Frame()
	f.image(t, "old-validation-before-nonfinal-skip")
	if f.pending.Page != 0 || f.pending.Notice != "请先完成这道问题。" || !f.view.HasText(f.pending.Notice) {
		t.Fatalf("the real option key did not establish old validation feedback: page=%d notice=%q", f.pending.Page, f.pending.Notice)
	}
	f.assertNoSubmit(t, "old-validation-before-nonfinal-skip")
	f.clickButton(t, "跳过")
	f.view.Frame()
	f.view.Frame()
	f.image(t, "nonfinal-skip-cleared-notice")
	if f.pending.Page != 1 || !f.pending.Questions[0].Skipped || f.pending.Questions[1].Skipped || f.pending.Notice != "" || f.view.HasText("请先完成这道问题。") || f.pending.Submitting {
		t.Fatalf("nonfinal Skip retained stale feedback or submitted: page=%d firstSkipped=%v lastSkipped=%v notice=%q submitting=%v", f.pending.Page, f.pending.Questions[0].Skipped, f.pending.Questions[1].Skipped, f.pending.Notice, f.pending.Submitting)
	}
	f.assertNoSubmit(t, "nonfinal-skip-cleared-notice")
}

const (
	questionSkipParity52Session = "question-skip-validation-parity52"
	questionSkipParity52Call    = "question-skip-validation-call"
	questionSkipParity52Raw     = `[
		{"id":"scope","header":"首题尚未回答","question":"先确认哪项验收？","options":[{"label":"首题选项甲"},{"label":"首题选项乙"}]},
		{"id":"notes","header":"末题跳过验收","question":"还有什么补充？","options":[{"label":"末题选项甲"},{"label":"末题选项乙"}]}
	]`
)

type questionSkipParity52Fixture struct {
	a       *desktop
	client  *dsh.Client
	pending *interaction
	view    *ui.Tester
	updates <-chan func()
	logPath string
}

func newQuestionSkipParity52Fixture(t *testing.T) *questionSkipParity52Fixture {
	t.Helper()
	client, logPath := questionSkipParity52Bridge(t)
	updates := make(chan func(), 4)
	a := &desktop{
		ctx: t.Context(), client: client, sessionID: questionSkipParity52Session,
		running: map[string]bool{}, runtimeUI: func(update func()) { updates <- update },
	}
	a.applyEvent(questionSkipParity52Event(t, client, "question"))
	pending := a.pending[questionSkipParity52Session]
	if pending == nil || pending.ID != questionSkipParity52Call || len(pending.Questions) != 2 {
		t.Fatalf("the production bridge did not publish the two-question batch: %+v", pending)
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
			if current := a.pending[questionSkipParity52Session]; current != nil {
				a.pendingView(c, current)
			} else {
				appText(c, "问题已处理")
			}
		})
	}, 900, 620)
	view.SetLocale("zh-CN")
	view.Frame()
	f := &questionSkipParity52Fixture{a: a, client: client, pending: pending, view: view, updates: updates, logPath: logPath}
	f.image(t, "initial")
	return f
}

func (f *questionSkipParity52Fixture) clickButton(t *testing.T, label string) {
	t.Helper()
	button, found := f.view.AccessByRole(ui.RoleButton, label)
	if !found || button.Disabled {
		t.Fatalf("native button %q is unavailable: found=%v disabled=%v", label, found, button.Disabled)
	}
	if err := f.view.Click(label); err != nil {
		t.Fatal(err)
	}
}

func (f *questionSkipParity52Fixture) skipLastWithMissingFirst(t *testing.T) {
	t.Helper()
	// The pager and primary share 下一题. The first accessible button is the
	// pager; the blank answer's later primary must stay disabled.
	var next []ui.AccessInfo
	for _, button := range f.view.AccessAll() {
		if button.Role == ui.RoleButton && button.Name == "下一题" {
			next = append(next, button)
		}
	}
	if len(next) != 2 || next[0].Disabled || !next[1].Disabled {
		t.Fatalf("the real pager/primary controls are not distinguishable: %+v", next)
	}
	f.view.ClickAt(next[0].Bounds.X+next[0].Bounds.W/2, next[0].Bounds.Y+next[0].Bounds.H/2)
	f.view.Frame()
	f.view.Frame()
	f.image(t, "pager-last-page")
	if f.pending.Page != 1 || f.pending.Questions[0].Skipped || f.pending.Questions[0].Custom != "" || questionOptionSelected(&f.pending.Questions[0]) {
		t.Fatal("the pager did not leave the first question unanswered")
	}
	f.clickButton(t, "跳过")
	f.view.Frame()
	f.view.Frame()
	f.image(t, "last-skip-returned-to-missing")
	if f.pending.Page != 0 || f.pending.Submitting || f.a.pending[questionSkipParity52Session] != f.pending || f.pending.Questions[0].Skipped || !f.pending.Questions[1].Skipped || f.pending.Questions[1].Custom != "" || questionOptionSelected(&f.pending.Questions[1]) {
		t.Fatalf("final Skip did not retain its draft and return to the missing first question: %+v", f.pending)
	}
	f.assertNoSubmit(t, "last-skip-returned-to-missing")
}

type questionSkipParity52Journal struct {
	Kind    string `json:"kind"`
	Request struct {
		Op, SessionID, CallID string
		Answer                struct{ Answers []answerItem }
	} `json:"request"`
	Answer struct{ Answers []answerItem } `json:"answer"`
}

func (f *questionSkipParity52Fixture) journal(t *testing.T, phase string) []questionSkipParity52Journal {
	t.Helper()
	data, err := os.ReadFile(f.logPath)
	if err != nil {
		t.Fatal(err)
	}
	path := questionSkipParity52EvidencePath(t, phase, "jsonl")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var records []questionSkipParity52Journal
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var record questionSkipParity52Journal
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatal(err)
		}
		records = append(records, record)
	}
	return records
}

func (f *questionSkipParity52Fixture) assertNoSubmit(t *testing.T, phase string) {
	t.Helper()
	for _, record := range f.journal(t, phase) {
		if record.Kind == "waterfall-answer" || record.Kind == "request" && record.Request.Op == "answer-question" {
			t.Fatalf("incomplete or unsubmitted batch reached the real transport: %+v", record)
		}
	}
}

func (f *questionSkipParity52Fixture) image(t *testing.T, phase string) {
	t.Helper()
	path := questionSkipParity52EvidencePath(t, phase, "png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, f.view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("real native question-skip frame: %s", path)
}

func questionSkipParity52EvidencePath(t *testing.T, phase, extension string) string {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_QUESTION_SKIP_VALIDATION_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	path := filepath.Join(dir, filepath.FromSlash(t.Name())+"-"+phase+"."+extension)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func questionSkipParity52Event(t *testing.T, client *dsh.Client, kind string) dsh.Event {
	t.Helper()
	select {
	case event := <-client.Events():
		if event.Type != kind || event.SessionID != questionSkipParity52Session || event.CallID != questionSkipParity52Call {
			t.Fatalf("the real transport published a different question event: %+v; want %s", event, kind)
		}
		return event
	case <-time.After(15 * time.Second):
		t.Fatalf("the real question transport never published %s", kind)
		return dsh.Event{}
	}
}

// Only the external Host carrier and callback timing are controlled. Install
// and answer execute the production bridge branches over a real dsh.Client pipe.
func questionSkipParity52Bridge(t *testing.T) (*dsh.Client, string) {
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
	answerStart, answerEnd := strings.Index(source, `    case "answer-question": {`), strings.Index(source, `    case "answer-approval": {`)
	if start < 0 || end <= start || answerStart < 0 || answerEnd <= answerStart {
		t.Fatal("the production question installation and answer branch were not found")
	}
	program := source[start:end] + "\nasync function skipCommand(command) { switch(command.op) {\n" + source[answerStart:answerEnd] + "\ndefault: throw new Error('unsupported fixture command'); } }\nglobalThis.skipCommand = skipCommand; installInteractions();"
	encodedSource, err := json.Marshal(program)
	if err != nil {
		t.Fatal(err)
	}
	encodedQuestions, _ := json.Marshal(questionSkipParity52Raw)
	encodedSession, _ := json.Marshal(questionSkipParity52Session)
	encodedCall, _ := json.Marshal(questionSkipParity52Call)
	script := strings.NewReplacer("__SOURCE__", string(encodedSource), "__QUESTIONS__", string(encodedQuestions), "__SESSION__", string(encodedSession), "__CALL__", string(encodedCall)).Replace(questionSkipParity52Script)
	dir := t.TempDir()
	bridge := filepath.Join(dir, "question-skip-parity52.mjs")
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

const questionSkipParity52Script = `import readline from 'node:readline';
import vm from 'node:vm';
import { appendFileSync } from 'node:fs';
import { randomUUID } from 'node:crypto';
const sessionId = __SESSION__;
const callId = __CALL__;
const questions = JSON.parse(__QUESTIONS__);
const record = value => appendFileSync(process.argv[1] + '.jsonl', JSON.stringify(value) + '\n');
const emit = value => process.stdout.write(JSON.stringify(value) + '\n');
const agent = { session: { id: sessionId } };
const sandbox = {
  AbortController, randomUUID, pendingQuestions: new Map(), pendingApprovals: new Map(),
  emitEvent(event) { record({kind:'event',event}); emit({kind:'event',event}); },
  root: {
    userQuestions: { answer() { throw new Error('unexpected continued answer'); } },
    sessionController: { async resolveAgent() { throw new Error('unexpected missing carrier'); } },
  },
};
vm.runInNewContext(__SOURCE__, sandbox);
emit({kind:'ready'});
sandbox.__DSH_NATIVE_INTERACTIONS.question({agent,callId,questions}, () => { throw new Error('unexpected delegation'); })
  .then(answer => record({kind:'waterfall-answer',answer}), error => record({kind:'waterfall-error',code:error.code,message:error.message}));
for await (const line of readline.createInterface({input:process.stdin,crlfDelay:Infinity})) {
  const command = JSON.parse(line);
  try {
    if (command.op === 'close') { emit({kind:'response',id:command.requestId,ok:true,value:{}}); break; }
    record({kind:'request',request:command});
    const value = await sandbox.skipCommand(command);
    emit({kind:'response',id:command.requestId,ok:true,value});
  } catch (error) { emit({kind:'response',id:command.requestId,ok:false,error:{code:'fixture/host',message:error.message}}); }
}
`
