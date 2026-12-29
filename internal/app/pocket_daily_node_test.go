package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func pocketNodeFixture(t *testing.T) (node, root string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil || !filepath.IsAbs(node) {
		t.Skip("Node required for the isolated Pocket worker test")
	}
	root = t.TempDir()
	for _, name := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(name, root)
	}
	t.Setenv("NODE_OPTIONS", "--not-a-real-option")
	t.Setenv("MYGO_TEST_PRIVATE", "test-only-secret")
	return node, root
}

func pocketNodeFixtureScript(t *testing.T, code string) []byte {
	t.Helper()
	var compressed bytes.Buffer
	z := gzip.NewWriter(&compressed)
	if _, err := z.Write([]byte(code)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return compressed.Bytes()
}

func TestPocketDailyNodeIsolatedRequest(t *testing.T) {
	node, root := pocketNodeFixture(t)
	script := pocketNodeFixtureScript(t, `
		const path = require("node:path");
		const fs = require("node:fs");
		const input = globalThis.mygoRequest;
		const work = process.cwd();
		const isolated = ["HOME", "TMP", "TEMP", "TMPDIR", "USERPROFILE", "APPDATA",
			"LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"].every(k =>
				process.env[k] && fs.realpathSync(process.env[k]) === fs.realpathSync(work));
		const clean = !process.env.MYGO_TEST_PRIVATE && !process.env.NODE_OPTIONS &&
			![...process.argv,...process.execArgv,...Object.values(process.env)].some(s => s.includes(input.key));
		const commonJS = module.exports === exports && this === exports &&
			__dirname === work && path.basename(__filename) === "provider.cjs";
		if (fs.readdirSync(work).length !== 0) throw new Error("unexpected files");
		fs.writeFileSync("fixture.tmp", "scratch");
		process.stdout.write(JSON.stringify({isolated, clean, commonJS, work, label: "回执 " + input.label}));
	`)
	payload := []byte(`{"key":"test-only-secret","label":"跨平台测试 🎧"}`)
	body, err := runPocketDailyNode(t.Context(), node, payload, script)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Isolated, Clean, CommonJS bool
		Work, Label               string
	}
	if json.Unmarshal(body, &got) != nil || !got.Isolated || !got.Clean || !got.CommonJS || got.Label != "回执 跨平台测试 🎧" {
		t.Fatalf("worker isolation or framing failed: %+v", got)
	}
	parent, err := os.Stat(filepath.Dir(got.Work))
	want, rootErr := os.Stat(root)
	if err != nil || rootErr != nil || !os.SameFile(parent, want) {
		t.Fatal("worker did not use the isolated temp root")
	}
	if _, err := os.Stat(got.Work); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("worker left a directory behind")
	}
}

// The SDK converts a dummy key to a QR locally. This checks the actual
// compressed asset, without initiating login or allowing network I/O.
func TestPocketDailyEmbeddedQR(t *testing.T) {
	node, _ := pocketNodeFixture(t)
	reader, err := gzip.NewReader(bytes.NewReader(pocketDailyProviderGzip))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var source bytes.Buffer
	source.WriteString(`"use strict";
const deny = () => { throw Error("offline test") };
globalThis.fetch = require("node:net").Socket.prototype.connect = deny;
require("node:https").request = require("node:http").request = deny;
`)
	if _, err := source.ReadFrom(reader); err != nil {
		t.Fatal(err)
	}
	script := pocketNodeFixtureScript(t, source.String())
	got, err := runPocketDailyNode(t.Context(), node, []byte(`{"method":"login_qr_create","params":{"key":"test-only"}}`), script)
	if err != nil || !bytes.Contains(got, []byte("data:image/png;base64,")) {
		t.Fatal("standalone worker could not generate the test QR", err)
	}
}

func TestPocketDailyNodeFailureIsolation(t *testing.T) {
	node, root := pocketNodeFixture(t)
	for _, tc := range []struct{ name, code string }{
		{"stderr", `console.error(globalThis.mygoRequest.key); process.exitCode = 5;`},
		{"not json", `process.stdout.write(globalThis.mygoRequest.key)`},
		{"excess output", `process.stdout.write(JSON.stringify("x".repeat(2 << 20)))`},
		{"throw", `throw new Error(globalThis.mygoRequest.key)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runPocketDailyNode(t.Context(), node, []byte(`{"key":"test-only-secret"}`), pocketNodeFixtureScript(t, tc.code))
			if err != errPocketDailyUnavailable || got != nil {
				t.Fatal("worker failure was not sanitized")
			}
		})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	got, err := runPocketDailyNode(ctx, node, []byte("{}"), pocketNodeFixtureScript(t, "setInterval(() => {}, 1000)"))
	if err != errPocketDailyUnavailable || got != nil || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("worker did not honor the request deadline")
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatal("worker left state behind after failure")
	}
}

func TestPocketDailyNodeRejectsInvalidInput(t *testing.T) {
	script := pocketNodeFixtureScript(t, "process.stdout.write('{}')")
	if got, err := runPocketDailyNode(t.Context(), "node", []byte("{}"), script); got != nil || err != errPocketDailyUnavailable {
		t.Fatal("worker accepted a relative executable")
	}
	node, _ := pocketNodeFixture(t)
	if got, err := runPocketDailyNode(t.Context(), node, []byte("{}"), []byte("invalid gzip")); got != nil || err != errPocketDailyUnavailable {
		t.Fatal("worker accepted a malformed script")
	}
	if got, err := runPocketDailyNode(t.Context(), node, []byte("{"), script); got != nil || err != errPocketDailyUnavailable {
		t.Fatal("worker accepted an invalid request")
	}
}
