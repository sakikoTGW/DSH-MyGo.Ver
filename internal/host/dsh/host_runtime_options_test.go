package dsh

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHostRuntimeOptionsValidation(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		heap                 int
		proxy, want, problem string
	}{
		{name: "auto"},
		{name: "minimum and HTTP", heap: 1024, proxy: " http://127.0.0.1:8123/ ", want: "http://127.0.0.1:8123/"},
		{name: "maximum and HTTPS", heap: 32768, proxy: "https://[::1]:9443", want: "https://[::1]:9443"},
		{name: "negative heap", heap: -1, problem: "HeapMB"},
		{name: "small heap", heap: 1023, problem: "HeapMB"},
		{name: "large heap", heap: 32769, problem: "HeapMB"},
		{name: "SOCKS", proxy: "socks5://fixture-user:fixture-password@127.0.0.1:1080", problem: "SOCKS"},
		{name: "malformed", proxy: "http://fixture-user:fixture-password@[::1:8123", problem: "HTTP(S)"},
		{name: "bad scheme", proxy: "ftp://fixture-user:fixture-password@127.0.0.1", problem: "HTTP or HTTPS"},
		{name: "zero port", proxy: "https://fixture-user:fixture-password@127.0.0.1:0", problem: "port"},
		{name: "non-root path", proxy: "https://fixture-user:fixture-password@127.0.0.1/a", problem: "path"},
		{name: "empty query", proxy: "https://fixture-user:fixture-password@127.0.0.1?", problem: "query"},
		{name: "empty fragment", proxy: "https://fixture-user:fixture-password@127.0.0.1#", problem: "fragment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{HeapMB: tc.heap, ProxyURL: tc.proxy}
			if tc.problem == "" {
				got, err := normalizeHostRuntimeOptions(cfg)
				if err != nil || got.HeapMB != tc.heap || got.ProxyURL != tc.want {
					t.Fatalf("runtime options did not accept %s: %v", tc.name, err)
				}
				return
			}
			client, err := New(t.Context(), cfg)
			if client != nil {
				_ = client.Close()
				t.Fatal("invalid runtime options launched a child")
			}
			if err == nil || !strings.Contains(err.Error(), tc.problem) {
				t.Fatalf("expected validation error about %s", tc.problem)
			}
			if strings.Contains(err.Error(), "fixture-user") || strings.Contains(err.Error(), "fixture-password") {
				t.Fatal("validation error exposed a proxy credential")
			}
		})
	}
}

func writeHostRuntimeFixture(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPrepareBridgeKeepsIdenticalSourcesAndRepairsEdits(t *testing.T) {
	state := t.TempDir()
	path := filepath.Join(state, "adapter", "bridge.mjs")
	cfg := Config{StateDir: state, AgentsDir: filepath.Join(state, "agents"), BridgePath: path}
	prepare := func() {
		t.Helper()
		if err := prepareBridge(cfg); err != nil {
			t.Fatal(err)
		}
	}
	prepare()
	stamp := time.Unix(1600000000, 0)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	prepare()
	if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(stamp) {
		t.Fatalf("unchanged adapter was rewritten: %v %v", info, err)
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeHostRuntimeFixture(t, path, []byte(strings.Repeat("x", len(want))))
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	prepare()
	if got, err := os.ReadFile(path); err != nil || string(got) != string(want) {
		t.Fatalf("adapter edit was not repaired: %v", err)
	}
}

func TestHostRuntimeOptionsManagementState(t *testing.T) {
	fixtures := map[string]string{"host-config.json": `{"heapMB":2048}`, "host-display.json": `{"palette":"nord"}`}
	prepare := func(state, management string, admin bool) error {
		return prepareBridge(Config{
			StateDir: state, ManagementStateDir: management, Administration: admin,
			AgentsDir: filepath.Join(state, "agents"), BridgePath: filepath.Join(state, "adapter", "bridge.mjs"),
		})
	}
	for _, admin := range []bool{false, true} {
		t.Run(fmt.Sprintf("administration=%t", admin), func(t *testing.T) {
			management := t.TempDir()
			state := management
			if !admin {
				state = t.TempDir()
			}
			for name, content := range fixtures {
				writeHostRuntimeFixture(t, filepath.Join(management, name), []byte(content))
			}
			if err := prepare(state, management, admin); err != nil {
				t.Fatalf("first boot with native preferences: %v", err)
			}
			// Marked homes can subsequently contain normal SDK state.
			writeHostRuntimeFixture(t, filepath.Join(management, "sdk-owned.fixture"), []byte("keep"))
			if err := prepare(state, management, admin); err != nil {
				t.Fatalf("second boot of marked home: %v", err)
			}
			for name, want := range fixtures {
				got, err := os.ReadFile(filepath.Join(management, name))
				if err != nil || string(got) != want {
					t.Fatalf("boot changed %s: %v", name, err)
				}
			}
		})
	}
	for _, name := range []string{"ordinary project", "old unmarked SDK state", "directory named as config", "symlink named as config"} {
		t.Run(name, func(t *testing.T) {
			state := t.TempDir()
			writeHostRuntimeFixture(t, filepath.Join(state, "host-display.json"), []byte(fixtures["host-display.json"]))
			path := filepath.Join(state, "host-config.json")
			switch name {
			case "old unmarked SDK state":
				writeHostRuntimeFixture(t, filepath.Join(state, "settings.json"), []byte("{}"))
			case "directory named as config":
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
			case "symlink named as config":
				target := filepath.Join(t.TempDir(), "real-config.json")
				writeHostRuntimeFixture(t, target, []byte(fixtures["host-config.json"]))
				if err := os.Symlink(target, path); err != nil {
					t.Skipf("cannot create symlink: %v", err)
				}
			}
			if err := prepare(state, state, name != "ordinary project"); err == nil {
				t.Fatal("boot accepted an unrelated or non-regular unmarked entry")
			}
			if _, err := os.Stat(filepath.Join(state, ".dsh-mygo-owned")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("rejected directory was marked as owned")
			}
		})
	}
}

const (
	hostProxyUser     = "mygo-fixture-proxy-user"
	hostProxyPassword = "mygo-fixture-p@ss:word"
	hostProxyOrigin   = "mygo-proxy-probe.example.com"
	hostProxyDenied   = "mygo-proxy-denied.example.com"
)

func fixtureProxyAuthorization() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(hostProxyUser+":"+hostProxyPassword))
}

// Run the embedded bridge as shipped. Only the test certificate, DNS guard,
// and process diagnostics are installed ahead of the real profile boot.
func hostRuntimeProbeBridge(t *testing.T, certificate []byte) (bridge, report string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range bridgeSourceNames {
		data, err := bridgeSources.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		writeHostRuntimeFixture(t, filepath.Join(dir, name), data)
	}
	report = filepath.Join(dir, "runtime-probe.json")
	bridge = filepath.Join(dir, "probe.mjs")
	probeArgs, err := json.Marshal([]string{report, string(certificate)})
	if err != nil {
		t.Fatal(err)
	}
	source := `import dns from 'node:dns';
import tls from 'node:tls';
import { syncBuiltinESMExports } from 'node:module';
import { writeFileSync } from 'node:fs';
import { getHeapStatistics } from 'node:v8';
const [report, ca] = ` + string(probeArgs) + `;
dns.lookup = (hostname, ...args) => {
  queueMicrotask(() => args.at(-1)(Object.assign(new Error('fixture does not use network DNS'), { code: 'ENOTFOUND' })));
};
syncBuiltinESMExports();
if (ca) tls.setDefaultCACertificates([ca]);
const proxy = process.env.HTTPS_PROXY;
writeFileSync(report, JSON.stringify({ execArgv: process.execArgv, heapBytes: getHeapStatistics().heap_size_limit,
  proxySet: !!proxy, isolatedEnv: !process.env.NODE_OPTIONS && !process.env.NODE_USE_ENV_PROXY && !process.env.ALL_PROXY && !process.env.NO_PROXY }));
if (proxy) {
  const url = new URL(proxy);
  const user = decodeURIComponent(url.username), password = decodeURIComponent(url.password);
  const token = Buffer.from(user + ':' + password).toString('base64');
  console.error('fixture proxy diagnostic: ' + url.href + ' ' + user + ' ' + password + ' Basic ' + token);
}
await import('./bridge.mjs');
`
	writeHostRuntimeFixture(t, bridge, []byte(source))
	return bridge, report
}

func startHostRuntimeHTTPServer(t *testing.T, secure bool, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewUnstartedServer(handler)
	if secure {
		s.StartTLS()
	} else {
		s.Start()
	}
	t.Cleanup(s.Close)
	return s
}

func startHostRuntimeModelOrigin(t *testing.T, secure bool) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	calls := new(atomic.Int32)
	return startHostRuntimeHTTPServer(t, secure, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer local-model-fixture" || r.Header.Get("Proxy-Authorization") != "" {
			t.Error("origin did not receive the expected SDK request without proxy credentials")
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"local-proxy-probe"}]}`)
	}), calls
}

type hostProxyTraffic struct {
	connects, denials, forwards atomic.Int32
}

func hostRuntimeTestProxy(t *testing.T, secure bool, tlsTarget string, httpOrigin *httptest.Server) (string, *hostProxyTraffic) {
	t.Helper()
	_, port, err := net.SplitHostPort(tlsTarget)
	if err != nil {
		t.Fatal(err)
	}
	okHost, deniedHost := net.JoinHostPort(hostProxyOrigin, port), net.JoinHostPort(hostProxyDenied, port)
	forwardTarget, err := url.Parse(httpOrigin.URL)
	if err != nil {
		t.Fatal(err)
	}
	absoluteURI := "http://" + net.JoinHostPort(hostProxyOrigin, forwardTarget.Port()) + "/v1/models"
	transport := &http.Transport{}
	t.Cleanup(transport.CloseIdleConnections)
	forward := &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(forwardTarget)
			r.Out.Header.Del("Proxy-Authorization")
		},
	}
	traffic := new(hostProxyTraffic)
	s := startHostRuntimeHTTPServer(t, secure, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != fixtureProxyAuthorization() {
			http.Error(w, "proxy authentication required", http.StatusProxyAuthRequired)
			return
		}
		if r.Method == http.MethodGet && r.RequestURI == absoluteURI {
			traffic.forwards.Add(1)
			forward.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodConnect || r.Host != okHost {
			if r.Method == http.MethodConnect && r.Host == deniedHost {
				traffic.denials.Add(1)
			}
			http.Error(w, "fixture refused proxy target", http.StatusForbidden)
			return
		}
		// Never dial the supplied CONNECT authority: this fixture can only
		// reach the one test listener on loopback.
		upstream, err := net.DialTimeout("tcp", tlsTarget, 3*time.Second)
		if err != nil {
			http.Error(w, "fixture origin unavailable", http.StatusBadGateway)
			return
		}
		defer upstream.Close()
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		deadline := time.Now().Add(10 * time.Second)
		_ = conn.SetDeadline(deadline)
		_ = upstream.SetDeadline(deadline)
		if _, err := rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			return
		}
		if err := rw.Flush(); err != nil {
			return
		}
		traffic.connects.Add(1)
		done := make(chan struct{})
		go func() {
			_, _ = io.Copy(upstream, rw.Reader)
			_ = upstream.(*net.TCPConn).CloseWrite()
			close(done)
		}()
		_, _ = io.Copy(conn, upstream)
		_ = conn.Close()
		<-done
	})
	proxy, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy.User = url.UserPassword(hostProxyUser, hostProxyPassword)
	return proxy.String(), traffic
}

func TestHostRuntimeOptionsInstalledSDK(t *testing.T) {
	ctx, cfg := sdkTestConfig(t)
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		t.Setenv(name, "http://127.0.0.1:1")
	}
	t.Setenv("NO_PROXY", "*")
	t.Setenv("NODE_USE_ENV_PROXY", "1")
	t.Setenv("NODE_OPTIONS", "--mygo-invalid-node-option")
	const heapArg = "--max-old-space-size=1024"
	node := cfg.NodePath
	if node == "" {
		node = "node"
	}
	baseline := exec.CommandContext(ctx, node, heapArg, "-p", "require('node:v8').getHeapStatistics().heap_size_limit")
	baseline.Env = childEnvironment(cfg)
	output, err := baseline.Output()
	if err != nil {
		t.Fatalf("measure V8 heap in the same Node executable: %v", err)
	}
	expectedHeap, err := strconv.ParseUint(strings.TrimSpace(string(output)), 10, 64)
	if err != nil || expectedHeap < 1024<<20 {
		t.Fatalf("invalid V8 heap baseline: %q", output)
	}
	for _, name := range []string{"direct", "HTTP", "HTTPS"} {
		t.Run(name, func(t *testing.T) {
			origin, originCalls := startHostRuntimeModelOrigin(t, name != "direct")
			var httpOrigin *httptest.Server
			var httpCalls *atomic.Int32
			var certificate []byte
			if name != "direct" {
				httpOrigin, httpCalls = startHostRuntimeModelOrigin(t, false)
				if err := origin.Certificate().VerifyHostname(hostProxyOrigin); err != nil {
					t.Fatal(err)
				}
				certificate = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: origin.Certificate().Raw})
			}
			bridge, report := hostRuntimeProbeBridge(t, certificate)
			local := cfg
			local.StateDir = t.TempDir()
			local.ManagementStateDir, local.BridgePath = local.StateDir, bridge
			var traffic *hostProxyTraffic
			if name != "direct" {
				local.ProxyURL, traffic = hostRuntimeTestProxy(t, name == "HTTPS", origin.Listener.Addr().String(), httpOrigin)
				local.HeapMB = 1024
			}
			client := sdkTestClient(t, ctx, local)
			var process struct {
				ExecArgv              []string
				HeapBytes             uint64
				IsolatedEnv, ProxySet bool
			}
			data, err := os.ReadFile(report)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, &process); err != nil {
				t.Fatal(err)
			}
			if !process.IsolatedEnv || process.ProxySet != (local.ProxyURL != "") {
				t.Fatal("Node inherited ambient proxy or Node options")
			}
			if local.HeapMB != 0 {
				if len(process.ExecArgv) != 1 || process.ExecArgv[0] != heapArg || process.HeapBytes != expectedHeap {
					t.Fatalf("Node heap argv %v; V8 heap size limit %d bytes, want %d bytes", process.ExecArgv, process.HeapBytes, expectedHeap)
				}
				assertHostProxyLogRedacted(t, client, local.ProxyURL)
			} else if len(process.ExecArgv) != 0 || process.HeapBytes == 0 {
				t.Fatal("Auto did not leave Node's heap selection untouched")
			}
			t.Logf("Node execArgv %v; V8 heap size limit %d MiB", process.ExecArgv, process.HeapBytes>>20)
			models := func(address string) (json.RawMessage, error) {
				return client.Call(ctx, "llm", "discoverModels", "llm-pi-ai", map[string]string{
					"baseURL": address + "/v1", "api": "openai-completions", "apiKey": "local-model-fixture",
				})
			}
			if data, err := models(origin.URL); err != nil || !strings.Contains(string(data), "local-proxy-probe") || originCalls.Load() != 1 {
				t.Fatalf("direct loopback model discovery failed: %v", err)
			}
			if name == "direct" {
				return
			}
			if traffic.connects.Load()+traffic.denials.Load()+traffic.forwards.Load() != 0 {
				t.Fatal("official loopback bypass was not preserved")
			}
			target, err := url.Parse(origin.URL)
			if err != nil {
				t.Fatal(err)
			}
			target.Host = net.JoinHostPort(hostProxyOrigin, target.Port())
			if data, err := models(target.String()); err != nil || !strings.Contains(string(data), "local-proxy-probe") {
				t.Fatalf("HTTPS model discovery through the local proxy failed: %v", err)
			}
			if traffic.connects.Load() != 1 || originCalls.Load() != 2 {
				t.Fatalf("wanted one CONNECT and a relayed SDK request, got %d CONNECT(s), %d origin requests", traffic.connects.Load(), originCalls.Load())
			}
			plain, err := url.Parse(httpOrigin.URL)
			if err != nil {
				t.Fatal(err)
			}
			plain.Host = net.JoinHostPort(hostProxyOrigin, plain.Port())
			if data, err := models(plain.String()); err != nil || !strings.Contains(string(data), "local-proxy-probe") {
				t.Fatalf("HTTP model discovery through the local proxy failed: %v", err)
			}
			if traffic.forwards.Load() != 1 || httpCalls.Load() != 1 || traffic.connects.Load() != 1 {
				t.Fatalf("wanted one absolute-form HTTP request and no new tunnel, got forwards=%d origin=%d CONNECTs=%d", traffic.forwards.Load(), httpCalls.Load(), traffic.connects.Load())
			}
			target.Host = net.JoinHostPort(hostProxyDenied, target.Port())
			_, err = models(target.String())
			if err == nil || traffic.denials.Load() != 1 {
				t.Fatalf("refused CONNECT did not surface as an SDK failure (denials=%d)", traffic.denials.Load())
			}
			assertHostProxySecretAbsent(t, err.Error(), local.ProxyURL)
			var request *RequestError
			if errors.As(err, &request) {
				assertHostProxySecretAbsent(t, string(request.Details), local.ProxyURL)
			}
			t.Logf("%s proxy: authenticated HTTP absolute-form and HTTPS CONNECT relayed, CONNECT failure redacted, literal loopback bypassed", name)
		})
	}
}

func assertHostProxySecretAbsent(t *testing.T, diagnostic, proxy string) {
	t.Helper()
	for _, secret := range []string{proxy, hostProxyUser, hostProxyPassword, strings.TrimPrefix(fixtureProxyAuthorization(), "Basic ")} {
		if strings.Contains(diagnostic, secret) {
			t.Fatal("a proxy credential escaped into diagnostics")
		}
	}
}

func assertHostProxyLogRedacted(t *testing.T, client *Client, proxy string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		select {
		case event, open := <-client.Events():
			if !open {
				t.Fatal("runtime closed before emitting the test diagnostic")
			}
			if event.Type == "runtime-log" {
				assertHostProxySecretAbsent(t, event.Text, proxy)
				if strings.Contains(event.Text, "fixture proxy diagnostic:") {
					return
				}
			}
		case <-ctx.Done():
			t.Fatal("did not observe the proxy diagnostic on the real bridge stderr stream")
		}
	}
}
