package dsh

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBridgeUnconnectedClientRejectsCall(t *testing.T) {
	client := &Client{}
	if _, err := client.Call(context.Background(), "plugins", "list"); err == nil {
		t.Fatal("an unconnected client accepted a request")
	}
}

// Exercise the real line reader and request writer without starting a runtime.
func TestBridgeOpenCancellationWire(t *testing.T) {
	for _, op := range []string{"open", "open-subagent"} {
		t.Run(op, func(t *testing.T) {
			input, stdin := io.Pipe()
			defer input.Close()
			defer stdin.Close()
			c := &Client{stdin: stdin, done: make(chan struct{}), pending: make(map[string]chan response)}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- c.call(ctx, command{Op: op, SessionID: "existing"}, nil) }()
			frames := make(chan map[string]any, 2)
			go func() {
				decoder := json.NewDecoder(input)
				for i := 0; i < 2; i++ {
					var frame map[string]any
					if err := decoder.Decode(&frame); err != nil {
						return
					}
					frames <- frame
				}
			}()
			var original map[string]any
			select {
			case original = <-frames:
			case <-time.After(time.Second):
				t.Fatal("open request was not sent")
			}
			cancel()
			select {
			case frame := <-frames:
				if frame["op"] != "request-cancel" || frame["targetRequestId"] != original["requestId"] {
					t.Fatalf("wrong cancellation frame: %+v", frame)
				}
			case <-time.After(time.Second):
				t.Fatal("open cancellation did not reach bridge stdin")
			}
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("open cancellation returned %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("cancelled open did not return")
			}
		})
	}
}

func TestBridgeTransportFailureAfterReady(t *testing.T) {
	for _, fault := range []string{"oversize", "bad-json", "eof", "read-error"} {
		t.Run(fault, func(t *testing.T) {
			stdout, output := io.Pipe()
			input, stdin := io.Pipe()
			defer stdout.Close()
			defer output.Close()
			defer input.Close()
			defer stdin.Close()
			c := &Client{stdin: stdin, stdout: stdout, done: make(chan struct{}), pending: make(map[string]chan response), maxLine: 128}
			ready := make(chan error, 1)
			readerDone := make(chan struct{})
			go func() { defer close(readerDone); c.readStdout(ready) }()
			if _, err := io.WriteString(output, "{\"kind\":\"ready\"}\n"); err != nil {
				t.Fatal(err)
			}
			if err := <-ready; err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			const callers = 8
			results := make(chan error, callers)
			for i := 0; i < callers; i++ {
				go func() { results <- c.call(ctx, command{Op: "open", SessionID: "existing"}, nil) }()
			}
			requests := bufio.NewReader(input)
			for i := 0; i < callers; i++ {
				if _, err := requests.ReadString('\n'); err != nil {
					t.Fatal(err)
				}
			}
			want := ""
			sentinel := errors.New("injected stdout read failure")
			switch fault {
			case "oversize":
				want = "bridge line exceeds 128 bytes"
				_, _ = io.WriteString(output, strings.Repeat("x", 129)+"\n")
			case "bad-json":
				want = "invalid bridge output"
				_, _ = io.WriteString(output, "not-json\n")
			case "eof":
				want = "EOF"
				_ = output.Close()
			case "read-error":
				want = sentinel.Error()
				_ = output.CloseWithError(sentinel)
			}
			select {
			case <-readerDone:
			case <-time.After(time.Second):
				t.Fatal("stdout reader did not observe pipe fault")
			}
			assertCause := func(err error) {
				t.Helper()
				if err == nil || !strings.Contains(err.Error(), want) || errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("transport fault lost its original cause: got %v, want %q", err, want)
				}
				if fault == "eof" && !errors.Is(err, io.EOF) {
					t.Fatalf("EOF cause not wrapped: %v", err)
				}
				if fault == "read-error" && !errors.Is(err, sentinel) {
					t.Fatalf("read cause not wrapped: %v", err)
				}
			}
			for i := 0; i < callers; i++ {
				select {
				case err := <-results:
					assertCause(err)
				case <-time.After(250 * time.Millisecond):
					t.Fatal("pending call was not woken immediately by stdout failure")
				}
			}
			// A process exit competing with the failed reader must neither close
			// waiters twice nor replace the diagnostic used by future requests.
			var exits sync.WaitGroup
			for i := 0; i < 8; i++ {
				exits.Add(1)
				go func() { defer exits.Done(); c.failTransport(errRuntimeExited) }()
			}
			exits.Wait()
			future := make(chan error, 1)
			go func() { future <- c.call(ctx, command{Op: "open", SessionID: "next"}, nil) }()
			select {
			case err := <-future:
				assertCause(err)
			case <-time.After(250 * time.Millisecond):
				t.Fatal("future call tried to use failed transport")
			}
		})
	}
}
