package app

import (
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestMentionIndexInvalidationToolResultRefreshesComposerThroughFollow(t *testing.T) {
	for _, failed := range []bool{false, true} {
		name := "success"
		if failed {
			name = "tool-error"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			mentionInvalidationPreserve(t)
			client := mentionInvalidationBridge(t, root)
			a, updates := mentionInvalidationDesktop(t, root, client)
			deliver := mentionInvalidationFollow(t, a, updates, root, client)
			oldPath, newPath := "before/deep/needle-before.md", "after/deep/needle-after.md"
			mentionIndexRetryWrite(t, root, oldPath)
			a.mentionIndex()
			mentionIndexRetryWait(t)
			a.focusInput = true
			view := newComposerTester(a, 900, 700)
			view.Frame()
			view.Type("@needle")
			view.Frame()
			if !view.HasText("needle-before.md") {
				t.Fatalf("warm composer lacks nested file: %v", view.Texts())
			}
			mentionInvalidationImage(t, view, name+"-before")
			removed := filepath.Join(root, filepath.FromSlash(oldPath))
			if err := os.Remove(removed); err != nil {
				t.Fatal(err)
			}
			mentionIndexRetryWrite(t, root, newPath)
			deliver(a.sessionID, "tool/result", failed)

			// The same owner keeps stale entries while rebuilding, without waiting
			// for the timer. A nested match cannot come from live root fallback.
			mentionIndexRetryWantPath(t, root, a.mentionIndex(), "needle", oldPath)
			mentionIndexRetryWait(t)
			view.Frame()
			if !view.HasText("needle-after.md") || view.HasText("needle-before.md") {
				t.Fatalf("tool/result did not refresh same-owner nested composer candidates: %v", view.Texts())
			}
			mentionInvalidationImage(t, view, name+"-after")
			view.Key(0, ui.KeyEnter)
			view.Frame()
			assertComposerMentionReference(t, a, composerReference{Kind: "file", ID: filepath.Join(root, filepath.FromSlash(newPath)), Title: "needle-after.md"})
		})
	}
}

func TestMentionIndexInvalidationIgnoresOtherSessionSourceAndEventType(t *testing.T) {
	root := t.TempDir()
	mentionInvalidationPreserve(t)
	client := mentionInvalidationBridge(t, root)
	a, updates := mentionInvalidationDesktop(t, root, client)
	deliver := mentionInvalidationFollow(t, a, updates, root, client)
	foreign := mentionInvalidationBridge(t, root)
	deliverForeign := mentionInvalidationFollow(t, a, updates, root+"-foreign-runtime", foreign)
	mentionIndexRetryWrite(t, root, "before/deep/needle-before.md")
	a.mentionIndex()
	mentionIndexRetryWait(t)
	mentionIndexRetryWrite(t, root, "after/deep/needle-after.md")
	for _, tc := range []struct {
		name, session, kind string
		foreign             bool
	}{
		{name: "other-session", session: "other-session", kind: "tool/result"},
		{name: "other-source", session: a.sessionID, kind: "tool/result", foreign: true},
		{name: "assistant-message", session: a.sessionID, kind: "assistant/message"},
		{name: "tool-call", session: a.sessionID, kind: "tool/call"},
		{name: "unscoped-result", kind: "tool/result"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.foreign {
				deliverForeign(tc.session, tc.kind, false)
			} else {
				deliver(tc.session, tc.kind, false)
			}
			mentionIndexRetryWantPath(t, root, a.mentionIndex(), "needle-before", "before/deep/needle-before.md")
			mentionIndexRetryWait(t)
			if items := mentionCandidates(root, "needle-after", a.mentionIndex()); len(items) != 0 {
				t.Fatalf("unrelated event refreshed this Agent's warm index: %+v", items)
			}
		})
	}
}

func mentionInvalidationPreserve(t *testing.T) {
	t.Helper()
	mentionIndexOwnerPreserve(t)
	workspaceMentionIndex.Lock()
	invalidations, settledAt := workspaceMentionIndex.invalidations, workspaceMentionIndex.settledAt
	workspaceMentionIndex.invalidations, workspaceMentionIndex.settledAt = 0, 0
	workspaceMentionIndex.Unlock()
	t.Cleanup(func() {
		// Restore counters even if waiting for a failed test's builder calls Fatal.
		defer func() {
			workspaceMentionIndex.Lock()
			workspaceMentionIndex.invalidations, workspaceMentionIndex.settledAt = invalidations, settledAt
			workspaceMentionIndex.Unlock()
		}()
		mentionLifecycleWaitBuilders(t, false)
	})
}

func mentionInvalidationDesktop(t *testing.T, root string, client *dsh.Client) (*desktop, chan func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	updates := make(chan func(), 16)
	a := &desktop{ctx: ctx, client: client, sessionID: "mention-owner", runtimes: map[string]*projectRuntime{}, runtimeUI: func(update func()) { updates <- update }}
	a.project.Path = root
	return a, updates
}

// Only the Host service is a fixture. The adapter functions below are loaded
// from bridge.mjs, followed by real dsh.Client.Events, follow and UI dispatch.
func mentionInvalidationBridge(t *testing.T, root string) *dsh.Client {
	t.Helper()
	node, err := exec.LookPath("node.exe")
	if err != nil {
		t.Fatal(err)
	}
	bridgeSource, err := os.ReadFile(filepath.Join("internal", "host", "dsh", "bridge.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(bridgeSource)
	cut := func(start, end string) string {
		i, j := strings.Index(source, start), strings.Index(source, end)
		if i < 0 || j <= i {
			t.Fatalf("production bridge adapter range missing: %q to %q", start, end)
		}
		return source[i:j]
	}
	presentation, err := filepath.Abs(filepath.Join("internal", "host", "dsh", "presentation.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	presentationURL := (&url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(presentation)}).String()
	encodedURL, _ := json.Marshal(presentationURL)
	script := "import {eventWithAttachmentPaths,withAttachmentPaths} from " + string(encodedURL) + ";\nconst root={attachments:{}};\n" +
		cut("function textFrom(", "const presentationEventTypes") + cut("function eventToPublic(", "function messageFromEvent(") + mentionInvalidationCarrier
	dir := t.TempDir()
	profile := filepath.Join(dir, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js")
	if err := os.MkdirAll(filepath.Dir(profile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profile, []byte("// isolated transport fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bridge := filepath.Join(dir, "mention-invalidation.mjs")
	if err := os.WriteFile(bridge, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	client, err := dsh.New(t.Context(), dsh.Config{NodePath: node, RuntimeRoot: dir, BridgePath: bridge, StateDir: filepath.Join(dir, "state"), WorkingDirectory: root, PermissionMode: "read-only"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func mentionInvalidationFollow(t *testing.T, a *desktop, updates chan func(), path string, client *dsh.Client) func(string, string, bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(a.appContext())
	a.ctx = ctx
	run := &projectRuntime{client: client, active: map[string]struct{}{}}
	a.runtimes[path] = run
	done := make(chan struct{})
	go func() { defer close(done); a.follow(path, run) }()
	t.Cleanup(func() {
		// Cancel before closing the carrier so follow cannot reconnect it.
		cancel()
		_ = client.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("mention carrier follow did not exit")
		}
	})
	seq := int64(0)
	return func(session, kind string, failed bool) {
		t.Helper()
		seq++
		if _, err := client.Call(t.Context(), "mentionFixture", "emit", session, kind, failed, seq); err != nil {
			t.Fatal(err)
		}
		select {
		case update := <-updates:
			update()
		case <-time.After(5 * time.Second):
			t.Fatal("carrier event did not reach production follow UI dispatch")
		}
	}
}

func mentionInvalidationImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_MENTION_INVALIDATION_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
}

const mentionInvalidationCarrier = `
import readline from 'node:readline';
const emit = value => process.stdout.write(JSON.stringify(value)+'\n');
emit({kind:'ready'});
for await (const line of readline.createInterface({input:process.stdin,crlfDelay:Infinity})) {
 const q=JSON.parse(line);
 if(q.op==='close') { emit({kind:'response',id:q.requestId,ok:true,value:{}}); break; }
 if(q.op==='call' && q.service==='mentionFixture' && q.method==='emit') {
  const [sessionId,type,isError,seq]=q.args;
  const event={type,seq,data:{callId:'mention-fixture',name:'write',message:{role:type==='assistant/message'?'assistant':'tool',source:{kind:'tool',callId:'mention-fixture'},content:[{type:'text',text:'fixture result'}],isError}}};
  emit({kind:'event',event:eventFromFrame(sessionId,{type:'event',event})});
 }
 emit({kind:'response',id:q.requestId,ok:true,value:{}});
}
`
