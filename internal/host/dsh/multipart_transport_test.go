package dsh

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBridgeMultipartMalformedFailsPending(t *testing.T) {
	part := func(id string, index int, last bool, data string) string {
		frame, err := json.Marshal(map[string]any{"kind": "multipart", "id": id, "index": index, "last": last, "data": data})
		if err != nil {
			t.Fatal(err)
		}
		return string(frame) + "\n"
	}
	first := part("group", 0, false, `{"kind":"response",`)
	for _, tc := range []struct{ name, wire, want string }{
		{"starts-at-one", part("group", 1, true, `{}`), "out of order"},
		{"skipped-index", first + part("group", 2, true, `"ok":true}`), "out of order"},
		{"crossed-group", first + part("other", 1, true, `"ok":true}`), "interleaved"},
		{"ordinary-interruption", first + "{\"kind\":\"event\"}\n", "interrupted"},
		{"missing-last", "{\"kind\":\"multipart\",\"id\":\"group\",\"index\":0,\"data\":\"x\"}\n", "invalid multipart"},
		{"wrong-data", "{\"kind\":\"multipart\",\"id\":\"group\",\"index\":0,\"last\":true,\"data\":3}\n", "invalid multipart"},
		{"bad-reassembled-json", part("group", 0, true, "invalid"), "invalid reassembled"},
		{"nested", part("group", 0, true, `{"kind":"multipart"}`), "nested multipart"},
		{"incomplete-eof", first, "incomplete multipart"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, output := io.Pipe()
			input, stdin := io.Pipe()
			defer stdout.Close()
			defer output.Close()
			defer input.Close()
			defer stdin.Close()
			c := &Client{stdin: stdin, stdout: stdout, done: make(chan struct{}), pending: make(map[string]chan response), maxLine: 1 << 20}
			ready := make(chan error, 1)
			go c.readStdout(ready)
			_, _ = io.WriteString(output, "{\"kind\":\"ready\"}\n")
			if err := <-ready; err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- c.call(ctx, command{Op: "open"}, nil) }()
			if _, err := bufio.NewReader(input).ReadString('\n'); err != nil {
				t.Fatal(err)
			}
			go func() { _, _ = io.WriteString(output, tc.wire); _ = output.Close() }()
			select {
			case err := <-result:
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("got %v, want %q", err, tc.want)
				}
			case <-time.After(time.Second):
				t.Fatal("malformed multipart left RPC waiting")
			}
		})
	}
}

func TestBridgeTransportFailureReleasesBlockedWriter(t *testing.T) {
	stdout, output := io.Pipe()
	input, stdin := io.Pipe()
	defer stdout.Close()
	defer output.Close()
	defer input.Close()
	defer stdin.Close()
	c := &Client{stdin: stdin, stdout: stdout, done: make(chan struct{}), pending: make(map[string]chan response), maxLine: 128}
	ready := make(chan error, 1)
	go c.readStdout(ready)
	_, _ = io.WriteString(output, "{\"kind\":\"ready\"}\n")
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- c.call(ctx, command{Op: "open"}, nil) }()
	// Read only the first byte: the request writer is now demonstrably stuck
	// in its real io.Pipe.Write, rather than just waiting for a response.
	if _, err := io.ReadFull(input, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("stdout failed during stdin write")
	_ = output.CloseWithError(cause)
	select {
	case err := <-result:
		if !errors.Is(err, cause) {
			t.Fatalf("blocked writer lost reader cause: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("transport failure left stdin writer blocked")
	}
}

func TestBridgeMultipartNodeRoundTrip(t *testing.T) {
	node, err := exec.LookPath("node.exe")
	if err != nil {
		node, err = exec.LookPath("node")
	}
	if err != nil {
		t.Fatal("node is required for bridge protocol integration: ", err)
	}
	module, err := filepath.Abs("bridge_output.mjs")
	if err != nil {
		t.Fatal(err)
	}
	// Run only the isolated output module, never the user application or profile.
	script := `
import readline from 'node:readline';
import { pathToFileURL } from 'node:url';
const { createBridgeOutput } = await import(pathToFileURL(process.argv[1]).href);
const emit = createBridgeOutput(process.stdout);
await emit({kind:'ready'});
const text = ('边界中文😀\\\"\n').repeat(1200000);
for await (const line of readline.createInterface({input:process.stdin,crlfDelay:Infinity})) {
 const request=JSON.parse(line);
 const work=[emit({kind:'response',id:request.requestId,ok:true,value:{text}}),emit({kind:'event',event:{type:'after-large',text:'完整😀'}})];
 await Promise.all(work);
}
`
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
			t.Errorf("isolated Node output module: %v (%s)", err, stderr.String())
		}
	}()
	c := &Client{stdin: stdin, stdout: stdout, done: make(chan struct{}), pending: make(map[string]chan response), maxLine: 16 << 20, eventWake: make(chan struct{}, 1)}
	ready := make(chan error, 1)
	readerDone := make(chan struct{})
	go func() { defer close(readerDone); c.readStdout(ready) }()
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	var got struct {
		Text string `json:"text"`
	}
	if err := c.call(ctx, command{Op: "open", SessionID: "existing"}, &got); err != nil {
		t.Fatal(err)
	}
	want := strings.Repeat("边界中文😀\\\"\n", 1200000)
	if len(want) <= 16<<20 {
		t.Fatal("fixture no longer crosses old line bound")
	}
	if got.Text != want {
		t.Fatalf("large history changed: got %d bytes, want %d", len(got.Text), len(want))
	}
	// A second large response queued after a small event proves reassembly is
	// reset between logical messages and ordinary frames still pass through.
	if err := c.call(ctx, command{Op: "open", SessionID: "second"}, &got); err != nil {
		t.Fatal(err)
	}
	if got.Text != want {
		t.Fatal("second large history changed")
	}
	_ = stdin.Close()
	select {
	case <-readerDone:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	c.eventMu.Lock()
	defer c.eventMu.Unlock()
	if len(c.eventQ) != 2 || c.eventQ[0].Type != "after-large" || c.eventQ[1].Text != "完整😀" {
		t.Fatalf("small events interleaved incorrectly: %s", fmt.Sprint(c.eventQ))
	}
}
