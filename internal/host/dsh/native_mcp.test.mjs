import assert from "node:assert/strict";
import test from "node:test";
import { createRequire } from "node:module";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { nativeMCPImport } from "./native_mcp_runtime.mjs";
import { installNativeMCPManager } from "./native_mcp.mjs";
import { stdioFixture, loopbackOAuth } from "./native_mcp_fixture.mjs";
import { installNativeConnectors } from "./native_connectors.mjs";
import { registerNativeMCPAccounts } from "./native_connectors_mcp.mjs";

const runtimeRoot = process.env.DSH_MYGO_RUNTIME_ROOT ?? process.env.DSH_RUNTIME_ROOT;
const options = { skip: !runtimeRoot, timeout: 20000 };

async function host() {
  const load = nativeMCPImport(runtimeRoot);
  const { Context } = await load("@deepseek-ai/cordis");
  const root = new Context();
  const home = await mkdtemp(join(tmpdir(), "native-mcp-"));
  try {
  const { createRuntimeResolution, PluginPackages } = await load("@deepseek-ai/dsh-app-boot");
  const resolution = await createRuntimeResolution({ installAnchor: join(runtimeRoot, "node_modules/@deepseek-ai/dsh/package.json"), home });
  await root.plugin(PluginPackages, { resolution }).await();
  const systemPrompt = (await load("@deepseek-ai/dsh-system-prompt")).default;
  // Newer Hosts build the system prompt on the projection registry.
  if (systemPrompt.inject?.includes("sessionProjections")) {
    await root.plugin((await load("@deepseek-ai/dsh-session-data")).SessionDataService).await();
    await root.plugin((await load("@deepseek-ai/dsh-session-projection")).default).await();
  }
  await root.plugin(systemPrompt).await();
  await root.plugin((await load("@deepseek-ai/dsh-tools")).default).await();
  if (typeof root.get("tools", false)?.setRoot === "function") {
    await root.plugin(await load("@deepseek-ai/dsh-tool-registry-native")).await();
  } else if (typeof root.get("tools", false)?.setExecutor === "function") {
    await root.plugin(await load("@deepseek-ai/dsh-tool-executor-native")).await();
  }
  await root.plugin((await load("@deepseek-ai/dsh-credentials-local")).default, { path: join(home, "credentials.yaml"), watch: false }).await();
  await root.plugin((await load("@deepseek-ai/dsh-authorization")).default).await();
  await root.plugin((await load("@deepseek-ai/dsh-host-webserver")).default, { host: "127.0.0.1", port: 0 }).await();
  const manager = await installNativeMCPManager(root, { runtimeRoot });
  const connectors = installNativeConnectors(root);
  await root.plugin({ name: "connector-registry", apply(ctx) { ctx.provide("connectorAccounts", connectors); ctx.effect(() => () => connectors.close(), "connector-registry.close"); } }).await();
  const { Service } = await load("@deepseek-ai/cordis");
  await registerNativeMCPAccounts(root, { Service });
  return { root, manager, home, connectors, close: async () => { await root.fiber.dispose(); await rm(home, { recursive: true, force: true }); } };
  } catch (error) {
    console.error(error);
    await root.fiber.dispose();
    await rm(home, { recursive: true, force: true });
    throw error;
  }
}

async function viewWhen(manager, name, predicate) {
  const signal = AbortSignal.timeout(8000);
  for await (const views of manager.watch(signal)) {
    const view = views.find(item => item.name === name);
    if (predicate(view)) return view;
  }
  assert.fail("Timed out waiting for " + name + ": " + JSON.stringify(manager.list()));
}

async function runEcho(root, text) {
  const tools = root.get("tools", false);
  const signal = AbortSignal.timeout(3000);
  const name = "mcp__local__echo";
  if (!tools.setRoot && !tools.setExecutor) return tools.execute({ callId: text, name, arguments: { text }, signal });
  const { results } = await tools.execute({ calls: [{ id: text, name, arguments: JSON.stringify({ text }) }], signal });
  return results[0].result;
}

async function echo(root, text) {
  const result = await runEcho(root, text);
  assert.equal(result.isError, false, JSON.stringify(result));
  return JSON.parse(result.content[0].text);
}

test("empty MCP registry can be inspected before the first transport is loaded", options, async t => {
  const require = createRequire(join(runtimeRoot, "node_modules/@deepseek-ai/dsh-mcp-client/lib/index.js"));
  const transport = require.resolve("@modelcontextprotocol/client/stdio");
  if (!transport.endsWith(".cjs") || require.cache[transport]) return t.skip("transport isn't a fresh CommonJS module");
  const env = await host();
  try {
    const service = env.root.get("mcpClientHost", false);
    assert.deepEqual(env.manager.list(), []);
    assert.equal(require.cache[transport], undefined);
    assert.throws(() => service.validate({ serverName: "not valid" }, ["servers", "example"]), /server name/);
    assert(require.cache[transport]);
    assert.equal(service.validate({ serverName: "local", transport: "stdio", command: process.execPath }, ["servers", "local"]).serverName, "local");
  } finally { await env.close(); }
});

test("stdio connection reconnects, restarts and withdraws tools with its registering plugin", options, async () => {
  const env = await host();
  const statuses = [];
  env.root.on("mcp-manager/status", (name, status) => statuses.push([name, status.state]));
  try {
    const plugin = env.root.plugin({ name: "stdio-connector", inject: ["mcpManager"], apply(ctx) {
      ctx.mcpManager.register("local", { transport: "stdio", command: process.execPath, args: [stdioFixture, "--stdio"], cwd: env.home, startupTimeoutMs: 3000, closeTimeoutMs: 2000, reconnect: { initialDelayMs: 30, maxDelayMs: 100, maxAttempts: 3 } });
    } });
    await plugin.await();
    await viewWhen(env.manager, "local", view => view?.status.state === "connected");
    const first = await echo(env.root, "first");
    assert.equal(first.text, "first");
    const reconnecting = viewWhen(env.manager, "local", view => view?.status.state === "reconnecting");
    process.kill(first.pid);
    await reconnecting;
    await viewWhen(env.manager, "local", view => view?.status.state === "connected");
    const second = await echo(env.root, "reconnected");
    assert.notEqual(first.pid, second.pid);
    await env.manager.restart("local");
    await viewWhen(env.manager, "local", view => view?.status.state === "connected");
    const third = await echo(env.root, "restarted");
    assert.notEqual(second.pid, third.pid);
    const probe = await env.manager.probe("local", { timeoutMs: 3000 });
    assert.equal(probe.closeConfirmed, true, JSON.stringify(probe));
    await plugin.dispose();
    assert.equal(env.manager.list().some(view => view.name === "local"), false);
    assert.equal(env.root.get("tools", false).get("mcp__local__echo"), undefined);
    assert.throws(() => process.kill(third.pid, 0), { code: "ESRCH" });
    assert.ok(statuses.some(([name, state]) => name === "local" && state === "reconnecting"));
  } finally { await env.close(); }
});


const copy = {
  title: "Loopback MCP", connect: "Connect loopback", activation: { title: "Connect?", body: "Local test only" },
  detail: { disconnected: "Disconnected", waitingBrowser: "Continue locally", authorizing: "Authorizing", connecting: "Connecting", connected: "Connected", rejected: "Rejected", scope: "Missing scope" },
  signOut: { title: "Sign out?", body: "Delete local grant" }, notice: { connected: "Connected", signedOut: "Signed out" },
};

test("OAuth account actions use actual PKCE exchange, cancellation, sign-out and plugin teardown", { ...options, timeout: 30000 }, async () => {
  const env = await host();
  const peer = await loopbackOAuth();
  const credentials = env.root.get("credentials", false);
  const authorization = env.root.get("authorization", false);
  const key = "mcp-client/local";
  const events = [];
  env.root.on("mcp-manager/status", (name, status) => events.push([name, status.state]));
  try {
    const plugin = env.root.plugin({ name: "oauth-connector", inject: ["mcpManager", "mcpAccounts"], apply(ctx) {
      ctx.get("mcpManager").register("local", { transport: "streamable-http", url: peer.origin + "/mcp", oauth: { credentialKey: key, scope: "tools", requestTimeoutMs: 2000, authorizationTimeoutMs: 10000 }, startupTimeoutMs: 3000, closeTimeoutMs: 2000, reconnect: { initialDelayMs: 30, maxDelayMs: 100, maxAttempts: 2 } });
      ctx.effect(() => ctx.get("mcpAccounts").register({ server: "local", packageName: "@local/oauth", copy }), "oauth-account");
    } });
    await plugin.await();
    await viewWhen(env.manager, "local", view => view?.status.state === "waiting-authorization");
    assert.equal(peer.requests.length, 0, "Passive startup must not contact the issuer or start authorization");
    assert.equal(authorization.list().length, 0);
    const frames = env.connectors.watch(new AbortController().signal)[Symbol.asyncIterator]();
    const frame = (await frames.next()).value;
    assert.equal(frame.accounts[0].key, "mcp:local");
    assert.equal(frame.accounts[0].display.phase, "disconnected");
    await frames.return();

    const first = await env.connectors.start("mcp:local", "connect");
    const waiting = await viewWhen(env.manager, "local", view => view?.authorization?.phase === "waiting-browser");
    assert.equal(waiting.authorization.id, first);
    const authURL = new URL(waiting.authorization.authorizationUrl);
    const callback = new URL(authURL.searchParams.get("redirect_uri"));
    callback.searchParams.set("state", "wrong-state");
    callback.searchParams.set("code", "unused");
    assert.equal((await fetch(callback)).status, 400);
    await env.connectors.cancel("mcp:local", "stale-attempt");
    assert.equal(env.manager.list()[0].authorization.phase, "waiting-browser");
    await env.connectors.cancel("mcp:local", first);
    assert.equal(env.manager.list()[0].authorization.phase, "cancelled");
    assert.equal(await credentials.readRecord(key), undefined);
    assert.equal(authorization.list().length, 0);
    callback.searchParams.set("state", authURL.searchParams.get("state"));
    assert.equal((await fetch(callback)).status, 404, "Cancelled authorization removes the callback route");

    const second = await env.connectors.start("mcp:local", "connect");
    const retry = await viewWhen(env.manager, "local", view => view?.authorization?.id === second && view.authorization.phase === "waiting-browser");
    assert.equal(peer.registrations, 1, "A cancelled authorization retains reusable client registration");
    assert.equal((await fetch(retry.authorization.authorizationUrl)).status, 200);
    await viewWhen(env.manager, "local", view => view?.status.state === "connected" && view.authorization?.phase === "authorized");
    assert.deepEqual(await echo(env.root, "oauth"), { text: "oauth", authenticated: true });
    assert.equal((await credentials.readRecord(key)).kind, "grant");
    assert.equal(authorization.list().length, 0);

    peer.revoke();
    const denied = await runEcho(env.root, "revoked");
    assert.equal(denied.isError, true);
    await viewWhen(env.manager, "local", view => view?.status.state === "waiting-authorization" && view.status.reason === "rejected");
    assert.equal(authorization.list().length, 0, "Revoked token must not launch a browser flow");
    await env.connectors.start("mcp:local", "sign-out");
    await viewWhen(env.manager, "local", view => view?.status.state === "waiting-authorization" && view.status.reason === "missing");
    assert.equal(await credentials.readRecord(key), undefined);
    assert.ok((await credentials.listRecords()).some(record => record.key.startsWith(key + "-client-")));
    const third = await env.connectors.start("mcp:local", "connect");
    const reauthorize = await viewWhen(env.manager, "local", view => view?.authorization?.id === third && view.authorization.phase === "waiting-browser");
    assert.equal((await fetch(reauthorize.authorization.authorizationUrl)).status, 200);
    await viewWhen(env.manager, "local", view => view?.status.state === "connected");
    assert.equal(peer.registrations, 1);
    assert.equal(peer.exchanges, 2);

    const last = await env.connectors.start("mcp:local", "connect");
    const retiring = await viewWhen(env.manager, "local", view => view?.authorization?.id === last && view.authorization.phase === "waiting-browser");
    const retiredCallback = new URL(new URL(retiring.authorization.authorizationUrl).searchParams.get("redirect_uri"));
    retiredCallback.searchParams.set("state", new URL(retiring.authorization.authorizationUrl).searchParams.get("state"));
    retiredCallback.searchParams.set("code", "retired");
    await plugin.dispose();
    assert.deepEqual(env.manager.list(), []);
    assert.equal(env.root.get("tools", false).get("mcp__local__echo"), undefined);
    assert.equal(authorization.list().length, 0);
    assert.equal((await fetch(retiredCallback)).status, 404);
    const after = env.connectors.watch(new AbortController().signal)[Symbol.asyncIterator]();
    assert.deepEqual((await after.next()).value.accounts, []);
    await after.return();
    assert.ok(events.some(([name, state]) => name === "local" && state === "connected"));
  } finally { await env.close(); await peer.close(); }
});

test("official rc5 services activate the real manager and its client Host", options, async () => {
  const env = await host();
  try {
    assert.deepEqual(env.manager.list(), []);
    assert.equal(typeof env.root.get("mcpClientHost", false).mount, "function");
    assert.deepEqual(env.root.get("authorization", false).list(), []);
  } finally { await env.close(); }
});
