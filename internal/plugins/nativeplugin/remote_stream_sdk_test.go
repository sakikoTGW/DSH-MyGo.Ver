package nativeplugin

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
)

// Execute the installed Gateway RemoteStream consumer and the installed jobs
// opener against the real native profile, registry and job controller.
func TestInstalledSDKRemoteStreamConsumer(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT for installed SDK proof")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	state, cwd := t.TempDir(), t.TempDir()
	client, err := dsh.New(ctx, dsh.Config{RuntimeRoot: root, NodePath: os.Getenv("DSH_MYGO_TEST_NODE"), StateDir: state, WorkingDirectory: cwd})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	session, err := client.Create(ctx, cwd)
	if err != nil {
		t.Fatal(err)
	}
	hostCall := func(method string, payload any) (any, error) {
		parts := strings.SplitN(method, ".", 2)
		raw, err := client.Call(ctx, parts[0], parts[1], payload)
		if err != nil {
			return nil, err
		}
		var value any
		err = json.Unmarshal(raw, &value)
		return value, err
	}
	runtime := newHandRuntime(t, commandCopyDocument, installedRemoteStreamConsumer(t, root)+
		"globalThis.__np={apply:function(ctx){globalThis.ctx=ctx;globalThis.sessionId="+string(mustRemoteJSON(t, session.ID))+";}}", Options{Host: HostServices{HostCall: hostCall, HostCallContext: func(callCtx context.Context, method string, payload any) (any, error) {
		parts := strings.SplitN(method, ".", 2)
		raw, err := client.Call(callCtx, parts[0], parts[1], payload)
		if err != nil {
			return nil, err
		}
		var value any
		err = json.Unmarshal(raw, &value)
		return value, err
	}, OpenRemoteStream: func(callCtx context.Context, envelope map[string]any) (RemoteStream, error) {
		return client.Stream(callCtx, envelope)
	}}})
	defer runtime.Close()
	host := runtime.logic.(*gojaHost)
	if p := runtime.Problems(); len(p) != 0 {
		t.Fatal(p)
	}
	commandMenuJS(t, host,
		`globalThis.callerAbort=new AbortController();globalThis.handle=openInstalledJobList(ctx.remote,sessionId,callerAbort.signal);globalThis.handleShape=!!handle&&typeof handle[Symbol.asyncIterator]==='function'&&typeof handle.dispose==='function'&&typeof handle.send==='function'&&typeof handle.end==='function'&&typeof handle.then==='undefined';`)
	if !commandMenuJS(t, host, "handleShape").ToBoolean() {
		t.Fatalf("installed job/list signature must return immediate RemoteStreamHandle; got %s", commandMenuJS(t, host, "Object.prototype.toString.call(handle)").String())
	}
	commandMenuJS(t, host,
		`globalThis.consumer=new RemoteStream(undefined,{name:'installed jobs rows',open:()=>handle,ended:()=>Error('job rows ended')});globalThis.iteration=consumer[Symbol.asyncIterator]();globalThis.firstDone=false;iteration.next().then(function(item){globalThis.first=item;firstDone=true},function(error){globalThis.consumerError=error;firstDone=true});`)
	waitSessionsQueued(t, host)
	if commandMenuJS(t, host, "firstDone").ToBoolean() {
		t.Fatal("worker settled consumer before owner pump")
	}
	remotePumpUntil(t, host, "firstDone")
	if !commandMenuJS(t, host, "!globalThis.consumerError&&first.done===false&&first.value.value.type==='rows'&&Array.isArray(first.value.value.jobs)&&!('ok' in first.value.value)").ToBoolean() {
		t.Fatalf("actual installed consumer: %s", commandMenuJS(t, host, "JSON.stringify({first,error:String(globalThis.consumerError)})").String())
	}
	commandMenuJS(t, host, "globalThis.stopDone=false;consumer.dispose().then(function(){stopDone=true})")
	remotePumpUntil(t, host, "stopDone")
	t.Log("installed RemoteStream consumed real job/list rows; immediate non-thenable handle; supplied AbortSignal; quiet dispose")
}

func mustRemoteJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func remotePumpUntil(t *testing.T, host *gojaHost, predicate string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		host.PumpHostCalls()
		if commandMenuJS(t, host, predicate).ToBoolean() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("owner pump did not settle %s", predicate)
}
func installedRemoteStreamConsumer(t *testing.T, root string) string {
	t.Helper()
	read := func(name string) string {
		// Resolve the copy used by the kernel in both npm global (nested)
		// and local (hoisted) installations.
		for _, directory := range []string{
			filepath.Join(root, "node_modules/@deepseek-ai/dsh/node_modules/@deepseek-ai"),
			filepath.Join(root, "node_modules/@deepseek-ai"),
		} {
			raw, err := os.ReadFile(filepath.Join(directory, name))
			if err == nil {
				return string(raw)
			}
			if !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
		t.Fatalf("installed SDK source not found: %s", name)
		return ""
	}
	span := func(source, start, end string) string {
		a := strings.Index(source, start)
		if a < 0 {
			t.Fatal(start)
		}
		b := strings.Index(source[a:], end)
		if b < 0 {
			t.Fatal(end)
		}
		return source[a : a+b]
	}
	gateway := read("dsh-api-gateway/lib/client.node.js")
	remoteError := strings.ReplaceAll(read("dsh-typert-protocol/lib/types/remote-error.js"), "export ", "")
	// 0.3's RemoteError inherits the installed HarnessError. The fixture runs
	// as a script, so inline that module's definitions just like RemoteError.
	const harnessImport = `import { HarnessError } from '@deepseek-ai/dsh-error';`
	if strings.Contains(remoteError, harnessImport) {
		base, _, ok := strings.Cut(read("dsh-error/lib/index.js"), "export {")
		if !ok {
			t.Fatal("installed HarnessError export not found")
		}
		remoteError = strings.Replace(remoteError, harnessImport, base, 1)
	}
	source := remoteError + "\n" + span(gateway, "var RemoteStreamCarrierError =", "//#endregion") + "\n" + span(gateway, "//#region lib/types/client/remote-stream.js", "//#endregion")
	jobs := read("dsh-api-job-controller/lib/client.js")
	// Published rc5 clients may be compacted onto one line. Extract the exact
	// installed arrow expression independently of whitespace or sibling options.
	openerMatch := regexp.MustCompile(`\bopen\s*:\s*((?:\(\s*signal\s*\)|signal)\s*=>\s*this\.remote\.job\.list\(\s*\{\s*sessionId\s*\}\s*,\s*signal\s*\))`).FindStringSubmatch(jobs)
	if len(openerMatch) != 2 {
		t.Fatal("installed job/list opener expression not found")
	}
	opener := openerMatch[1]
	source += "\nfunction openInstalledJobList(remote, sessionId, signal) { return (function() {return (" + opener + ")}).call({remote})(signal); }\n"
	// Lower async-iterator syntax with the already installed native compiler.
	// The SDK statements and control flow are unchanged.
	sourcePath, outputPath := filepath.Join(t.TempDir(), "consumer.js"), filepath.Join(t.TempDir(), "consumer.lowered.js")
	if err := os.WriteFile(sourcePath, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	compilerRoot, err := filepath.Abs("../../../tools/native-plugin-compiler")
	if err != nil {
		t.Fatal(err)
	}
	resolver := `const{createRequire}=require('node:module');const r=createRequire(process.argv[1]);const q=createRequire(r.resolve('esbuild/package.json'));console.log(q.resolve('@esbuild/win32-x64/esbuild.exe'));`
	resolved, err := exec.Command(os.Getenv("DSH_MYGO_TEST_NODE"), "-e", resolver, filepath.Join(compilerRoot, "package.json")).CombinedOutput()
	if err != nil {
		t.Fatalf("resolve installed compiler: %v %s", err, resolved)
	}
	command := exec.Command(strings.TrimSpace(string(resolved)), sourcePath, "--target=es2017", "--outfile="+outputPath)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("lower installed consumer: %v %s", err, output)
	}
	output, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(output)
}
