package dsh

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestBridgeBinaryNodeRoundTrip(t *testing.T) {
	node, err := exec.LookPath("node.exe")
	if err != nil {
		node, err = exec.LookPath("node")
	}
	if err != nil {
		t.Fatal(err)
	}
	module, err := filepath.Abs("bridge_output.mjs")
	if err != nil {
		t.Fatal(err)
	}
	const script = `
import readline from 'node:readline';
import { pathToFileURL } from 'node:url';
const { createBridgeOutput } = await import(pathToFileURL(process.argv[1]));
const emit = createBridgeOutput(process.stdout, {fragmentChars:31});
await emit({kind:'ready'});
for await (const line of readline.createInterface({input:process.stdin,crlfDelay:Infinity})) {
 const request=JSON.parse(line);
 if(request.method==='invalid') {
  process.stdout.write(JSON.stringify({kind:'response',id:request.requestId,ok:true,value:'AA==',binary:[{path:['value'],type:'Uint8Array',encoding:'base64',byteLength:2}]})+'\n');
  continue;
 }
 const bytes=Uint8Array.of(9,0,127,255,8).subarray(1,4);
 const value=request.method==='readBytes' ? bytes : request.method==='streamNext' ? {done:false,value:{bytes}} : {pages:[{image:bytes},{image:Buffer.from([4,5])},{image:new Uint8Array()}],ordinary:'AH//',marker:{type:'Uint8Array',encoding:'base64',data:'AH//'}};
 await emit({kind:'response',id:request.requestId,ok:true,value});
}
`
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--input-type=module", "-e", script, module)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("isolated Node emitter: %v (%s)", err, stderr.String())
		}
	}()
	client := &Client{stdin: stdin, stdout: stdout, done: make(chan struct{}), pending: make(map[string]chan response), maxLine: 1 << 20}
	ready := make(chan error, 1)
	go client.readStdout(ready)
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	value, err := client.CallValue(ctx, "workspaceFiles", "readBytes")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(value, []byte{0, 127, 255}) {
		t.Fatalf("top-level bytes = %#v", value)
	}
	value, err = client.CallValue(ctx, "officeKit", "render")
	if err != nil {
		t.Fatal(err)
	}
	object := value.(map[string]any)
	pages := object["pages"].([]any)
	for index, want := range [][]byte{{0, 127, 255}, {4, 5}, {}} {
		if got := pages[index].(map[string]any)["image"]; !reflect.DeepEqual(got, want) {
			t.Fatalf("page %d bytes = %#v, want %#v", index, got, want)
		}
	}
	if object["ordinary"] != "AH//" || object["marker"].(map[string]any)["data"] != "AH//" {
		t.Fatal("ordinary base64 or marker-shaped object was interpreted as bytes")
	}
	raw, err := client.Call(ctx, "officeKit", "render")
	if err != nil {
		t.Fatal(err)
	}
	var typed struct {
		Pages []struct{ Image []byte } `json:"pages"`
	}
	if err := json.Unmarshal(raw, &typed); err != nil {
		t.Fatal(err)
	}
	if len(typed.Pages) != 3 || !bytes.Equal(typed.Pages[0].Image, []byte{0, 127, 255}) {
		t.Fatalf("existing Call typed byte contract: %#v", typed.Pages)
	}
	stream := &RemoteStream{client: client, id: "binary-fixture", ctx: ctx}
	item, done, err := stream.Next(ctx)
	if err != nil || done {
		t.Fatalf("binary stream item: done=%v, err=%v", done, err)
	}
	if got := item.(map[string]any)["bytes"]; !reflect.DeepEqual(got, []byte{0, 127, 255}) {
		t.Fatalf("RemoteStream discarded byte identity: %#v", got)
	}
	if _, err := client.CallValue(ctx, "fixture", "invalid"); err == nil || !strings.Contains(err.Error(), "decode binary response") {
		t.Fatalf("invalid metadata escaped CallValue: %v", err)
	}
	if _, err := client.Call(ctx, "fixture", "invalid"); err == nil || !strings.Contains(err.Error(), "decode binary response") {
		t.Fatalf("invalid metadata escaped existing Call: %v", err)
	}
}

func TestBridgeBinaryRejectsMalformedMetadata(t *testing.T) {
	length := 1
	valid := bridgeBinaryReference{Path: []string{"value", "items", "0", "bytes"}, Type: "Uint8Array", Encoding: "base64", ByteLength: &length}
	for _, tc := range []struct {
		name      string
		raw       string
		modify    func(*bridgeBinaryReference)
		duplicate bool
	}{
		{"wrong-root", `{"items":[{"bytes":"AA=="}]}`, func(r *bridgeBinaryReference) { r.Path[0] = "event" }, false},
		{"empty-path", `null`, func(r *bridgeBinaryReference) { r.Path = nil }, false},
		{"wrong-type", `{"items":[{"bytes":"AA=="}]}`, func(r *bridgeBinaryReference) { r.Type = "Buffer" }, false},
		{"wrong-encoding", `{"items":[{"bytes":"AA=="}]}`, func(r *bridgeBinaryReference) { r.Encoding = "hex" }, false},
		{"missing-length", `{"items":[{"bytes":"AA=="}]}`, func(r *bridgeBinaryReference) { r.ByteLength = nil }, false},
		{"negative-length", `{"items":[{"bytes":"AA=="}]}`, func(r *bridgeBinaryReference) { n := -1; r.ByteLength = &n }, false},
		{"wrong-length", `{"items":[{"bytes":"AAA="}]}`, nil, false},
		{"bad-base64", `{"items":[{"bytes":"???="}]}`, nil, false},
		{"noncanonical-base64", `{"items":[{"bytes":"AB=="}]}`, nil, false},
		{"missing-member", `{"items":[{}]}`, nil, false},
		{"non-string", `{"items":[{"bytes":[0]}]}`, nil, false},
		{"scalar-parent", `{"items":4}`, nil, false},
		{"out-of-range", `{"items":[]}`, nil, false},
		{"noncanonical-index", `{"items":[{"bytes":"AA=="}]}`, func(r *bridgeBinaryReference) { r.Path[2] = "00" }, false},
		{"duplicate", `{"items":[{"bytes":"AA=="}]}`, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reference := valid
			reference.Path = append([]string{}, valid.Path...)
			if tc.modify != nil {
				tc.modify(&reference)
			}
			metadata := []bridgeBinaryReference{reference}
			if tc.duplicate {
				metadata = append(metadata, reference)
			}
			if _, err := decodeBridgeValue(json.RawMessage(tc.raw), metadata); err == nil {
				t.Fatal("malformed binary response was accepted")
			}
		})
	}
}

func TestBridgeSourcesStageEveryRelativeModule(t *testing.T) {
	staged := make(map[string]bool, len(bridgeSourceNames))
	for _, name := range bridgeSourceNames {
		staged[name] = true
	}
	imports := regexp.MustCompile(`(?:from\s*|import\s*\()\s*["']\./([^"']+\.mjs)["']`)
	for _, name := range bridgeSourceNames {
		source, err := bridgeSources.ReadFile(name)
		if err != nil {
			t.Fatalf("embedded source %s: %v", name, err)
		}
		for _, match := range imports.FindAllSubmatch(source, -1) {
			if imported := string(match[1]); !staged[imported] {
				t.Errorf("%s imports %s, missing from embedded staging list", name, imported)
			}
		}
	}
}
