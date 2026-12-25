package dsh

import (
	"io"
	"testing"
	"time"
)

// TestClientModulesHandshakeAndChange keeps the module-graph bridge contract:
// the ready line seeds the active client modules and a client-modules/changed
// event replaces them, so the desktop gates plugin client halves on the real
// Host graph instead of a compiled-in list.
func TestClientModulesHandshakeAndChange(t *testing.T) {
	stdout, output := io.Pipe()
	input, stdin := io.Pipe()
	defer stdout.Close()
	defer output.Close()
	defer input.Close()
	defer stdin.Close()
	c := &Client{stdin: stdin, stdout: stdout, done: make(chan struct{}), pending: make(map[string]chan response), maxLine: 128}
	ready := make(chan error, 1)
	go c.readStdout(ready)
	if _, err := io.WriteString(output, "{\"kind\":\"ready\",\"clientModules\":[\"@scope/a\",\"b\"]}\n"); err != nil {
		t.Fatal(err)
	}
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	if !c.HasClientModule("@scope/a") || !c.HasClientModule("b") || c.HasClientModule("x") {
		t.Fatalf("ready handshake lost active modules: %v", c.ClientModules())
	}
	if _, err := io.WriteString(output, "{\"kind\":\"event\",\"event\":{\"type\":\"client-modules/changed\",\"raw\":{\"entries\":[\"b\"]}}}\n"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for c.HasClientModule("@scope/a") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if c.HasClientModule("@scope/a") || !c.HasClientModule("b") {
		t.Fatalf("graph change did not replace the active modules: %v", c.ClientModules())
	}
}
