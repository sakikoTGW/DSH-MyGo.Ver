package app

import (
	"context"
	"encoding/json"
	"html"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/genui"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestGenuiAssistantMarkdownPreservesTextAndSurfaceDraft(t *testing.T) {
	a := &desktop{project: workspace.Project{Path: t.TempDir()}, sessionID: "conversation"}
	message := transcriptMessage{ID: "reply", Role: "assistant", Text: "Before native surface\n\n```DSH-UI\n{\"items\":[{\"type\":\"input\",\"id\":\"name\",\"label\":\"Your name\"}]}\n```\n\nAfter native surface\n\n```go\nprintln(42)\n```"}
	visible := true
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() {
			if visible {
				a.assistantNodeView(c, message, false)
			}
		})
	}, 720, 700)
	view.Frame()
	for _, text := range []string{"Before native surface", "After native surface", "Your name", "go", "println(42)"} {
		if !view.HasText(text) {
			t.Fatalf("missing %q from actual assistant renderer; texts=%q", text, view.Texts())
		}
	}
	if view.HasText("DSH-UI") || len(a.genuiSurfaces) != 1 {
		t.Fatalf("fence was not replaced by one native surface: texts=%q surfaces=%d", view.Texts(), len(a.genuiSurfaces))
	}
	if err := view.Click("Your name"); err != nil {
		t.Fatal(err)
	}
	view.Type("Ada")
	// Native row virtualization unmounts widgets. Surface-owned form state must
	// restore the user's value when the same message comes back on screen.
	visible = false
	view.Frame()
	visible = true
	view.Frame()
	if err := view.Click("Your name"); err != nil {
		t.Fatal(err)
	}
	view.Key(ui.Ctrl, ui.KeyA)
	view.Key(ui.Ctrl, ui.KeyC)
	if got := view.Clipboard(); got != "Ada" {
		t.Fatalf("surface lost draft on remount: %q", got)
	}
	message.Text = "```dsh-ui\n{\"items\":[{\"type\":\"unknown-component\"}]}\n```"
	view.Frame()
	if !view.HasText("dsh-ui") {
		t.Fatalf("invalid GenUI was hidden instead of keeping normal code fallback: %q", view.Texts())
	}
}

func TestGenuiSurfaceIdentityAndRefresh(t *testing.T) {
	a := &desktop{}
	key := genuiSurfaceKey{Project: "project", Session: "session", Message: "message", Block: 1}
	code := `{"items":[{"type":"input","id":"name","label":"Name"}]}`
	first := a.genuiSurfaceFor(key, code)
	if first == nil || a.genuiSurfaceFor(key, code) != first {
		t.Fatal("same surface did not retain its state")
	}
	if a.genuiSurfaceFor(key, `{"title":"Updated","items":[{"type":"input","id":"name"}]}`).state != first.state {
		t.Fatal("streamed spec refresh replaced the surface state")
	}
	for _, other := range []genuiSurfaceKey{
		{Project: "other", Session: key.Session, Message: key.Message, Block: key.Block},
		{Project: key.Project, Session: "other", Message: key.Message, Block: key.Block},
		{Project: key.Project, Session: key.Session, Message: "other", Block: key.Block},
		{Project: key.Project, Session: key.Session, Message: key.Message, Block: 2},
	} {
		if a.genuiSurfaceFor(other, code).state == first.state {
			t.Errorf("unrelated surface shared state: %+v", other)
		}
	}
	if a.genuiSurfaceFor(key, `{"items":[`) != nil {
		t.Fatal("incomplete stream was treated as a renderable surface")
	}
}

func TestGenuiMediaResolvesNativeHostReferences(t *testing.T) {
	project := t.TempDir()
	local := filepath.Join(project, "assets", "cover a.png")
	for _, tc := range []struct{ source, want string }{
		{"assets/cover%20a.png", local},
		{local, local},
		{documentFileURL(local), local},
		{"/api/file?path=" + url.QueryEscape(local), local},
		{"http://127.0.0.1:3080/api/file?path=" + url.QueryEscape(local), local},
		{"/api/file?path=assets%2Fcover%20a.png", local},
		{"https://example.test/cover.png", "https://example.test/cover.png"},
		{"data:image/png;base64,AAAA", "data:image/png;base64,AAAA"},
		{"", ""},
	} {
		if got := resolveGenuiMedia(project, tc.source); got != tc.want {
			t.Errorf("resolve(%q)=%q; want %q", tc.source, got, tc.want)
		}
	}
}

func TestGenuiHTMLKeepsScriptInsideOpaqueNetworkSandbox(t *testing.T) {
	fragment := `<button id="increment">Add</button><output id="count">0</output><script>increment.onclick=()=>count.textContent=+count.textContent+1</script>`
	document := genuiHTMLDocument(fragment, `Title " < >`, ui.LightTheme())
	for _, required := range []string{`sandbox="allow-scripts"`, `referrerpolicy="no-referrer"`, `connect-src 'none'`, `frame-src about:`, `form-action 'none'`, `object-src 'none'`} {
		if !strings.Contains(document, required) {
			t.Errorf("missing isolation boundary %q", required)
		}
	}
	if strings.Contains(document, "allow-same-origin") || strings.Contains(document, "allow-popups") || strings.Contains(document, "mygo.invoke") {
		t.Fatal("prototype obtained host privileges")
	}
	_, srcdoc, found := strings.Cut(document, `srcdoc="`)
	if !found {
		t.Fatal("missing child document")
	}
	srcdoc, _, _ = strings.Cut(srcdoc, `"`)
	inner := html.UnescapeString(srcdoc)
	if !strings.Contains(inner, fragment) || !strings.Contains(inner, "frame-src 'none'") {
		t.Fatal("sandbox changed the interactive HTML or lost nested frame policy")
	}
}

// Run the host-generated document in the system Chromium engine. This proves
// scripts remain usable while the child cannot read its parent or use storage;
// WebView2's separate Untrusted flag supplies the native-IPC boundary.
func TestGenuiHTMLSystemBrowserSandbox(t *testing.T) {
	edge := filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe")
	if _, err := os.Stat(edge); err != nil {
		t.Skip("system Edge unavailable for executable sandbox-document proof")
	}
	fragment := `<button id="increment">Add</button><output id="count">0</output><script>
addEventListener('DOMContentLoaded',()=>{
 const button=document.querySelector('#increment'), count=document.querySelector('#count');
 button.onclick=()=>count.textContent=String(+count.textContent+1);
 button.click();button.click();
 let parentRead='open',storage='open';
 try{void parent.document.body}catch{parentRead='blocked'}
 try{localStorage.setItem('prototype','1')}catch{storage='blocked'}
 parent.postMessage({proof:count.textContent+':'+parentRead+':'+storage},'*');
});</script>`
	document := genuiHTMLDocument(fragment, "Sandbox proof", ui.LightTheme())
	// An observer in the policy document receives proof only from its child.
	observer := `<script>addEventListener('message',event=>{if(event.source===document.querySelector('iframe').contentWindow && event.origin==='null' && typeof event.data?.proof==='string')document.body.setAttribute('data-genui-proof',event.data.proof)});</script>`
	document = strings.Replace(document, "</body></html>", observer+"</body></html>", 1)
	root := t.TempDir()
	page := filepath.Join(root, "sandbox.html")
	if err := os.WriteFile(page, []byte(document), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, edge, "--headless", "--disable-gpu", "--no-first-run", "--disable-extensions", "--user-data-dir="+filepath.Join(root, "edge-profile"), "--virtual-time-budget=1000", "--dump-dom", documentFileURL(page))
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("system browser proof: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), `data-genui-proof="2:blocked:blocked"`) {
		t.Fatalf("interactive opaque sandbox proof missing:\n%s", output)
	}
}

func TestGenuiActionPromptUsesOfficialPayload(t *testing.T) {
	action := genui.Action{Kind: "submit", ID: "save", Value: map[string]any{"type": "submit", "answers": map[string]any{"name": "Ada"}}}
	got, err := genuiActionPrompt(action)
	if err != nil || got != `[genui-action] save {"answers":{"name":"Ada"},"type":"submit"}` {
		t.Fatalf("action prompt=%q, %v", got, err)
	}
	if _, err := genuiActionPrompt(genui.Action{}); err == nil {
		t.Fatal("unnamed action accepted")
	}
	if _, err := genuiActionPrompt(genui.Action{ID: "invalid", Value: make(chan int)}); err == nil {
		t.Fatal("invalid JSON action accepted")
	}
}

// This drives the actual assistant code-fence callback and native button,
// followed by the production dsh.Client send transport. Only the other end of
// the Node transport is a recorder, so no model call or desktop restart occurs.
func TestGenuiNativeButtonSendsDSHMessageWithoutConsumingComposer(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node unavailable for real DSH transport fixture")
	}
	root := t.TempDir()
	boot := filepath.Join(root, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js")
	if err := os.MkdirAll(filepath.Dir(boot), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(boot, []byte("// transport fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	bridge := filepath.Join(root, "record.mjs")
	recorder := `import {createInterface} from 'node:readline';
import {writeFileSync} from 'node:fs';
console.log(JSON.stringify({kind:'ready',clientModules:['@changfenhuang/dsh-genui']}));
for await(const line of createInterface({input:process.stdin})) {
 const q=JSON.parse(line);
 if(q.op==='send') writeFileSync('sent.json',JSON.stringify(q));
 console.log(JSON.stringify({kind:'response',id:q.requestId,ok:true,value:null}));
}`
	if err := os.WriteFile(bridge, []byte(recorder), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := dsh.New(ctx, dsh.Config{NodePath: node, RuntimeRoot: root, StateDir: filepath.Join(root, "state"), BridgePath: bridge, WorkingDirectory: root})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	// An in-flight composer send must neither swallow the explicit surface
	// event nor have its admission state cleared by the GenUI completion.
	a := &desktop{ctx: ctx, client: client, project: workspace.Project{Path: root}, sessionID: "owner-session", draft: "unfinished composer draft", sending: map[string]bool{"owner-session": true}}
	updates := make(chan func(), 1)
	a.runtimeUI = func(fn func()) { updates <- fn }
	message := transcriptMessage{ID: "reply", Role: "assistant", Text: "```dsh-ui\n{\"items\":[{\"type\":\"button\",\"label\":\"Send native action\",\"action\":\"continue\"}]}\n```"}
	view := ui.NewTester(func(c *ui.Context) { a.assistantNodeView(c, message, false) }, 700, 500)
	view.Frame()
	if err := view.Click("Send native action"); err != nil {
		t.Fatal(err)
	}
	select {
	case update := <-updates:
		update()
	case <-ctx.Done():
		t.Fatal("native button did not complete the DSH send transport")
	}
	raw, err := os.ReadFile(filepath.Join(root, "sent.json"))
	if err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Op, SessionID, Prompt, Mode string
		Attachments                 []json.RawMessage
	}
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Op != "send" || sent.SessionID != "owner-session" || sent.Prompt != `[genui-action] continue {"label":"Send native action","type":"button"}` || len(sent.Attachments) != 0 {
		t.Fatalf("wrong DSH input: %s", raw)
	}
	if a.draft != "unfinished composer draft" || !a.sending["owner-session"] || a.notice != "" {
		t.Fatalf("acceptance mutated composer ownership: draft=%q sending=%v notice=%q", a.draft, a.sending, a.notice)
	}
	// Keep a callback from the old surface: changing selection must reject it.
	a.sessionID = "another-session"
	a.sendGenuiAction(genuiSurfaceKey{Project: root, Session: "owner-session", Message: "reply"}, client, genui.Action{ID: "wrong-session"})
	if len(updates) != 0 || !a.sending["owner-session"] {
		t.Fatal("stale surface callback sent or mutated composer ownership")
	}
}
