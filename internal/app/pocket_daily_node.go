package app

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"time"
)

//go:embed dailyhelper/provider.cjs.gz
var pocketDailyProviderGzip []byte

// Only this fixed bootstrap appears in the process arguments. The module
// and JSON request are separate fields in a single frame on the input pipe.
const pocketDailyBootstrap = `
const frame = require('node:fs').readFileSync(0);
const end = 4 + frame.readUInt32BE(0);
globalThis.mygoRequest = JSON.parse(frame.toString('utf8', end));
const filename = require('node:path').join(process.cwd(), 'provider.cjs');
const {wrap,isBuiltin} = require('node:module');
const code = wrap(frame.toString('utf8', 4, end));
const run = require('node:vm').runInThisContext(code, {filename});
function builtin(id) {
  if (!isBuiltin(id)) throw Error('Unexpected external module');
  return require(id);
}
run.call(module.exports, module.exports, builtin, module, filename, process.cwd());
`

func pocketDailyNode(ctx context.Context, node string, payload []byte) ([]byte, error) {
	return runPocketDailyNode(ctx, node, payload, pocketDailyProviderGzip)
}

func runPocketDailyNode(ctx context.Context, node string, payload, compressed []byte) ([]byte, error) {
	if ctx.Err() != nil || !pocketLocalPath(node) || !json.Valid(payload) {
		return nil, errPocketDailyUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	z, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, errPocketDailyUnavailable
	}
	const maxScript = 16 << 20
	source, err := io.ReadAll(io.LimitReader(z, maxScript+1))
	if z.Close() != nil || err != nil || len(source) == 0 || len(source) > maxScript {
		return nil, errPocketDailyUnavailable
	}
	work, err := os.MkdirTemp("", "mygo-pocket-daily-*")
	if err != nil {
		return nil, errPocketDailyUnavailable
	}
	defer os.RemoveAll(work)

	cmd := exec.CommandContext(ctx, node, "--input-type=commonjs", "-e", pocketDailyBootstrap)
	cmd.Dir = work
	cmd.SysProcAttr = hiddenCommandAttr()
	cmd.WaitDelay = time.Second
	// Do not inherit project settings, credentials, proxies or NODE_OPTIONS.
	cmd.Env = []string{
		"HOME=" + work, "USERPROFILE=" + work, "TEMP=" + work, "TMP=" + work, "TMPDIR=" + work,
		"APPDATA=" + work, "LOCALAPPDATA=" + work, "XDG_CONFIG_HOME=" + work, "XDG_CACHE_HOME=" + work,
	}
	for _, key := range []string{"SystemRoot", "WINDIR"} {
		if value := os.Getenv(key); value != "" {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(source)))
	cmd.Stdin = io.MultiReader(bytes.NewReader(size[:]), bytes.NewReader(source), bytes.NewReader(payload))
	var out pocketDailyNodeOutput
	cmd.Stdout = &out
	// A nil Stderr sends diagnostics directly to the null device.
	if err := cmd.Run(); err != nil || ctx.Err() != nil || !json.Valid(out.body.Bytes()) {
		return nil, errPocketDailyUnavailable
	}
	return out.body.Bytes(), nil
}

type pocketDailyNodeOutput struct{ body bytes.Buffer }

func (o *pocketDailyNodeOutput) Write(p []byte) (int, error) {
	if len(p) > (2<<20)-o.body.Len() {
		return 0, errPocketDailyUnavailable
	}
	return o.body.Write(p)
}
