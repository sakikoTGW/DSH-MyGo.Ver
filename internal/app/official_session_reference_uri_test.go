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

	"github.com/egoist/mygo/ui"
)

type sessionURIOracleCase struct {
	Name    string `json:"name"`
	ID      string `json:"id"`
	Label   string `json:"label"`
	URI     string `json:"uri"`
	Mention string `json:"mention"`
	Prompt  string `json:"prompt"`
}

func sessionURIOracleCases() []sessionURIOracleCase {
	cases := []sessionURIOracleCase{
		{Name: "plain", ID: "session-child", Label: "子任务 A"},
		{Name: "escaped-label", ID: "unicode/引号\"/slash\\/line\n", Label: `源\会话]中文🙂`},
		{Name: "json-stringify", ID: "<>&\u2028\u2029\\u2028\\u003c\b\f\n\r\t\x00", Label: `JSON\]标题`},
		{Name: "fallback-label", ID: `无标题\会话]🙂`},
	}
	for i := range cases {
		item := &cases[i]
		ref := composerReference{Kind: composerReferenceSession, ID: item.ID, Title: item.Label}
		if item.Label == "" {
			item.Label = item.ID
		}
		item.URI = composerReferenceAttachment(ref).URL
		item.Mention = composerReferenceMention(ref)
		a := &desktop{}
		a.insertComposerDraftText("比较 ")
		a.insertComposerReference(ref)
		a.insertComposerDraftText(" 后续")
		item.Prompt = a.composerPromptText()
	}
	return cases
}

// The oracle imports the fixed alpha2 implementation, not a copy of its parser.
// It is opt-in because an ordinary checkout need not contain the reference tree.
func TestComposerSessionReferenceAlpha2Oracle(t *testing.T) {
	oracle := os.Getenv("DSH_MYGO_ALPHA2_SESSION_URI")
	if oracle == "" {
		t.Skip("set DSH_MYGO_ALPHA2_SESSION_URI to fixed alpha2 session-reference/lib/types/uri.js")
	}
	oracle, err := filepath.Abs(oracle)
	if err != nil {
		t.Fatal(err)
	}
	cases := sessionURIOracleCases()
	input, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	const script = `
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
const moduleURL = pathToFileURL(process.argv[2]);
const manifest = JSON.parse(readFileSync(new URL('../../package.json', moduleURL), 'utf8'));
assert.equal(manifest.name, '@deepseek-ai/dsh-session-reference');
assert.equal(manifest.version, '0.2.3-alpha.2');
const { encodeSessionReferenceUri, decodeSessionReferenceUri, formatSessionReferenceMention, parseSessionReferenceText } = await import(moduleURL.href);
const cases = JSON.parse(readFileSync(0, 'utf8'));
const results = [];
for (const item of cases) {
  assert.equal(item.uri, encodeSessionReferenceUri(item.id), item.name + ': chip URI');
  assert.equal(decodeSessionReferenceUri(item.uri), item.id, item.name + ': decoded string identity');
  const parsed = parseSessionReferenceText(item.prompt);
  assert.equal(item.mention, formatSessionReferenceMention({sessionId:item.id,label:item.label}), item.name + ': canonical spelling');
  assert.deepEqual(parsed, {text:'比较 @' + item.label + ' 后续', references:[{sessionId:item.id,label:item.label}]}, item.name + ': sent prompt scanner');
  results.push({name:item.name, decoded:parsed, uri:item.uri});
}
assert.throws(() => parseSessionReferenceText('@[旧标题](dsh-session:session-child)'), /invalid session reference URI/);
const structured = 'dsh-session:' + Buffer.from(JSON.stringify({id:'session-child'})).toString('base64url');
assert.throws(() => decodeSessionReferenceUri(structured), /invalid session reference URI/);
console.log(JSON.stringify({oracle:moduleURL.href, version:manifest.version, node:process.versions.node, passed:results.length, legacyRawRejected:true, structuredIdRejected:true, results}, null, 2));
`
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := sessionURIEvidenceDir(t)
	carrier := filepath.Join(dir, "alpha2-oracle.mjs")
	if err := os.WriteFile(carrier, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	node := os.Getenv("DSH_MYGO_NODE_PATH")
	if node == "" {
		node, err = exec.LookPath("node.exe")
		if err != nil {
			node, err = exec.LookPath("node")
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	command := exec.CommandContext(ctx, node, carrier, oracle)
	command.Stdin = bytes.NewReader(input)
	output, err := command.CombinedOutput()
	if writeErr := os.WriteFile(filepath.Join(dir, "oracle-input.json"), input, 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	if writeErr := os.WriteFile(filepath.Join(dir, "oracle-result.log"), output, 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	if err != nil {
		t.Fatalf("alpha2 rejected composer Session reference: %v\n%s", err, output)
	}
	var result struct {
		Passed               int
		Version              string
		LegacyRawRejected    bool
		StructuredIdRejected bool
	}
	if decodeErr := json.Unmarshal(output, &result); decodeErr != nil || result.Passed != len(cases) || result.Version != "0.2.3-alpha.2" || !result.LegacyRawRejected || !result.StructuredIdRejected {
		t.Fatalf("alpha2 oracle returned no complete verification: decode=%v result=%+v\n%s", decodeErr, result, output)
	}
	t.Logf("actual alpha2 scanner accepted all %d send prompts: %s\n%s", len(cases), oracle, output)
}

func TestComposerSessionReferenceEscapedLabelsRoundTrip(t *testing.T) {
	for _, item := range sessionURIOracleCases() {
		t.Run(item.Name, func(t *testing.T) {
			refs := scanUserInlineRefs(item.Prompt)
			if len(refs) != 1 || refs[0].Kind != "session" || refs[0].Label != item.Label {
				t.Fatalf("sent Session chip lost its decoded label: %+v; want %q", refs, item.Label)
			}
			if got := referenceLabels(item.Prompt); !reflect.DeepEqual(got, []string{item.Label}) {
				t.Fatalf("reference summary=%q; want original label %q", got, item.Label)
			}
			if strings.Contains(item.URI, item.ID) {
				t.Fatalf("Session URI exposed raw ID instead of a canonical payload: %q", item.URI)
			}
		})
	}
}

// Exercise the same semantic prompt, immediate echo and accepted-draft cleanup
// used by sendWithGesture, without opening a window or contacting a model.
func TestComposerSessionReferenceHeadlessCanonicalSend(t *testing.T) {
	const label = `源\会话]中文🙂`
	a := &desktop{focusInput: true}
	a.insertComposerDraftText("请参考 ")
	a.insertComposerReference(composerReference{Kind: composerReferenceSession, ID: "源-session/🙂", Title: label})
	a.insertComposerDraftText(" 继续分析")
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(24).Gap(12).Children(func() {
			for _, message := range a.transcript.rows {
				a.userTextView(c, message)
				a.referenceSummaryView(c, message)
			}
			ui.Spacer(c)
			a.composerCard(c)
		})
	}, 900, 500)
	view.SetLocale("zh-CN")
	view.Frame()
	sessionURIScreenshot(t, view, "composer-special.png")
	display, prompt := a.draft, a.composerPromptText()
	if got := a.composerDraftReferences(); len(got) != 1 || got[0].Title != label || got[0].ID != "源-session/🙂" {
		t.Fatalf("headless composer changed semantic reference identity: %+v", got)
	}
	if a.transcript.echo(prompt, nil) == "" || !a.clearAcceptedComposerDraft(display, prompt) {
		t.Fatal("canonical Session send did not echo and clear its accepted draft")
	}
	view.Frame()
	if len(a.transcript.rows) != 1 || a.transcript.rows[0].Text != prompt || a.composerPromptText() != "" {
		t.Fatalf("send echo/cleanup mismatch: rows=%+v draft=%q", a.transcript.rows, a.composerPromptText())
	}
	if !view.HasText("引用了 " + label) {
		t.Fatalf("decoded Session reference summary is missing: %v", view.Texts())
	}
	refs := scanUserInlineRefs(a.transcript.rows[0].Text)
	if len(refs) != 1 || refs[0].Label != label || refs[0].Kind != "session" {
		t.Fatalf("sent bubble did not retain one unescaped Session chip: %+v", refs)
	}
	sessionURIScreenshot(t, view, "sent-special.png")
	t.Logf("headless canonical send prompt: %s", prompt)
}

func sessionURIEvidenceDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_SESSION_REFERENCE_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func sessionURIScreenshot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	path := filepath.Join(sessionURIEvidenceDir(t), name)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("Session reference frame: %s", path)
}
