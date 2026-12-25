// Run from a trusted checkout: node scripts/check-dsh-compat.mjs <base-root> <candidate-root> [...]
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { createInterface } from "node:readline";
import { fileURLToPath, pathToFileURL } from "node:url";
import { installedPackageDir, runtimeHas } from "../internal/host/dsh/native_profile.mjs";

const bridge = fileURLToPath(new URL("../internal/host/dsh/bridge.mjs", import.meta.url));
const read = path => JSON.parse(readFileSync(path, "utf8"));
const requiredTools = ["read", "write", "edit", "glob", "grep", "pwsh", "present"];

async function describe(root) {
  const dsh = installedPackageDir(root, "@deepseek-ai/dsh");
  const version = read(join(dsh, "package.json")).version;
  const methods = new Map(), clients = new Map();
  const scopes = new Set([dirname(dsh), join(dsh, "node_modules", "@deepseek-ai")]);
  const names = new Set([...scopes].filter(existsSync).flatMap(dir => readdirSync(dir)));
  for (const name of names) {
    const dir = installedPackageDir(root, "@deepseek-ai/" + name);
    const path = join(dir, "package.json");
    if (!existsSync(path)) continue;
    const client = read(path).dsh?.client;
    if (client) clients.set(name, JSON.stringify(client));
    const source = join(dir, "lib", "typert.remote-client.js");
    if (!existsSync(source)) continue;
    const { descriptors } = (await import(pathToFileURL(source))).default;
    for (const d of descriptors) {
      const key = d.namespace + "/" + d.method;
      assert(!methods.has(key), "duplicate Remote " + key);
      methods.set(key, JSON.stringify({
        mode: d.mode ?? "unary", invocation: d.invocation, scope: d.scope,
        parameters: d.parameters.map(p => [p.wire ?? p.name, p.source, p.lookup, !!p.acceptsUndefined]),
        cancellation: !!d.cancellation,
      }));
    }
  }
  assert(methods.size && clients.size, "no Remote or client declarations in " + root);
  console.log(version, methods.size, "Remote methods,", clients.size, "client manifests");
  return { root, version, methods, clients };
}

function changes(before, after) {
  return {
    added: [...after.keys()].filter(k => !before.has(k)),
    removed: [...before.keys()].filter(k => !after.has(k)),
    changed: [...before.keys()].filter(k => after.has(k) && before.get(k) !== after.get(k)),
  };
}

// Observe the actual model envelope, including preset and permission filtering.
// The root tool registry alone can return a definition missing from the Agent.
async function localProvider() {
  const requests = [];
  const server = createServer(async (req, res) => {
    if (req.method !== "POST" || req.url !== "/v1/messages") return res.writeHead(404).end();
    let body = "";
    req.setEncoding("utf8");
    for await (const chunk of req) body += chunk;
    const { model, tools } = JSON.parse(body);
    requests.push(tools ?? []);
    res.writeHead(200, { "Content-Type": "text/event-stream" });
    function emit(type, fields) {
      res.write("event: " + type + "\ndata: " + JSON.stringify({ type, ...fields }) + "\n\n");
    }
    emit("message_start", { message: { id: "msg_compat", type: "message", role: "assistant", model,
      content: [], stop_reason: null, stop_sequence: null, usage: { input_tokens: 25, output_tokens: 0 } } });
    emit("content_block_start", { index: 0, content_block: { type: "text", text: "" } });
    emit("content_block_delta", { index: 0, delta: { type: "text_delta", text: "Compatibility reply." } });
    emit("content_block_stop", { index: 0 });
    emit("message_delta", { delta: { stop_reason: "end_turn", stop_sequence: null }, usage: { output_tokens: 5 } });
    emit("message_stop", {});
    res.end();
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  return { server, requests, url: "http://127.0.0.1:" + server.address().port };
}

export async function runHost(runtime, dir, admin, provider, previous, {
  unified = false, verify, adapter = bridge, cwd = join(dir, "work"), primaryRuntime,
} = {}) {
  const management = join(dir, "management");
  const env = Object.fromEntries(Object.entries(process.env).filter(([k]) =>
    /^(path|pathext|systemroot|windir|comspec|programfiles.*|os|systemdrive|processor_architecture|number_of_processors)$/i.test(k)));
  Object.assign(env, {
    HOME: dir, USERPROFILE: dir, APPDATA: join(dir, "appdata"), LOCALAPPDATA: join(dir, "local"),
    TEMP: join(dir, "temp"), TMP: join(dir, "temp"),
    ...(!unified || process.platform !== "win32" ? { NODE_COMPILE_CACHE: join(dirname(dir), "cache") } : {}),
    DSH_RUNTIME_ROOT: runtime.root, DSH_RUNTIME_ADMINISTRATION: admin ? "1" : "0",
    DSH_RUNTIME_UNIFIED: unified ? "1" : "0",
    DSH_RUNTIME_HOME: admin ? management : join(dir, "workspace"),
    DSH_RUNTIME_MANAGEMENT_HOME: management, DSH_RUNTIME_CWD: cwd,
    ...(primaryRuntime && { DSH_PRIMARY_RUNTIME: primaryRuntime }),
    DSH_TELEMETRY_DISABLED: "1", DSH_PERMISSION_MODE: "read-only",
    DSH_RUNTIME_INHERIT_CREDENTIALS: admin ? "0" : "1",
    ...(!admin && { DEEPSEEK_API_KEY: "local-compat-fixture", DEEPSEEK_BASE_URL: provider.url }),
  });
  const tag = runtime.version + (admin ? " admin" : unified ? " unified" : " workspace");
  const started = performance.now();
  const child = spawn(process.execPath, [adapter], { cwd, env, windowsHide: true, stdio: "pipe" });
  const pending = new Map();
  let errors = "", id = 0, sessionId, timedOut = false, clientModules;
  child.stderr.setEncoding("utf8").on("data", chunk => { errors = (errors + chunk).slice(-4096); });
  const wait = key => new Promise((ok, fail) => pending.set(key, { ok, fail }));
  const ready = wait("ready");
  const failPending = error => {
    for (const p of pending.values()) p.fail(error);
    pending.clear();
  };
  child.stdin.on("error", failPending);
  child.on("error", failPending);
  const closed = new Promise(done => child.on("close", code => {
    failPending(Error(tag + " closed: " + code + " " + errors));
    done(code);
  }));
  // Bound each finite phase separately. Never renew on arbitrary Host output:
  // a stalled check that still emits events must eventually fail.
  let phase = "startup", phaseStart = started;
  const timer = setTimeout(() => { timedOut = phase; child.kill(); }, 150000);
  function advance(next) {
    if (timedOut) return;
    const now = performance.now();
    if (unified) console.log(tag, phase, Math.round(now - phaseStart) + "ms");
    phase = next;
    phaseStart = now;
    if (next) timer.refresh();
  }
  // Large bundle catalogs use the same contiguous frames as desktop history.
  let multipart;
  createInterface({ input: child.stdout }).on("line", line => {
    let r;
    try { r = JSON.parse(line); } catch { return; }
    if (r.kind === "multipart") {
      multipart ??= { id: r.id, parts: [] };
      assert.equal(r.id, multipart.id);
      assert.equal(r.index, multipart.parts.length);
      assert.equal(typeof r.data, "string");
      multipart.parts.push(r.data);
      if (!r.last) return;
      r = JSON.parse(multipart.parts.join(""));
      multipart = undefined;
    } else assert(!multipart, "interrupted multipart response");
    if (r.kind === "ready") clientModules = r.clientModules;
    if (r.kind === "event" && r.event.type === "client-modules/changed") clientModules = r.event.raw.entries;
    if (r.kind === "event" && sessionId && r.event.sessionId === sessionId) {
      if (r.event.type === "turn/end" || r.event.type === "error") {
        pending.get("turn")?.ok(r.event);
        pending.delete("turn");
      }
      return;
    }
    const key = r.kind === "ready" ? "ready" : r.id;
    const p = pending.get(key);
    if (!p) return;
    pending.delete(key);
    if (r.kind === "ready") p.ok(r);
    else if (r.ok) p.ok(r.value);
    else p.fail(Object.assign(Error(tag + ": " + r.error?.message), { code: r.error?.code }));
  });
  function request(op, params = {}) {
    const requestId = String(++id);
    const reply = wait(requestId);
    child.stdin.write(JSON.stringify({ op, requestId, ...params }) + "\n");
    return reply;
  }
  const call = (service, method, ...args) => request("call", { service, method, args });
  let summary;
  try {
    const boot = await ready;
    const readyMs = Math.round(performance.now() - started);
    advance(admin ? "account" : "session and forks");
    assert.equal(boot.moduleRelease.version, runtime.version, tag);
    assert(boot.clientModules.includes("@deepseek-ai/dsh-client-ui-chat"), tag + " missing chat");
    const { entries } = await call("pluginInventory", "list");
    const failures = entries.filter(e => e.enabled && e.fiberPhase === "failed");
    assert.deepEqual(failures.map(e => e.entryId), [], tag + " failed plugins");
    for (const name of ["dsh-api-account-controller", "dsh-tool-cordis/host", "dsh-client-ui-account-notifications"]) {
      const pkg = "@deepseek-ai/" + name;
      const active = entries.filter(e => e.moduleName === pkg && e.enabled && e.fiberPhase === "active");
      assert.equal(active.length, Number(runtimeHas(runtime.root, pkg)), tag + " " + pkg);
    }
    if (admin) {
      assert.equal((await call("account", "getState")).status, "signed-out", tag);
      summary = "account/getState and plugins";
      return;
    }
    const { presets } = await call("agentPresets", "list");
    for (const name of ["standard", "ptc", "minimal", "cordis"]) {
      assert(presets.some(p => p.id === name && !p.broken), tag + " missing preset " + name);
    }
    // Retain the single-ID form for callers with an existing fixture. The
    // upgrade chains also know exactly which prompt each fork inherited.
    const priorForks = typeof previous === "string" ? [{ id: previous }] : previous ?? [];
    const checkHistory = async ({ id, prompt }) => {
      const history = await request("open", { sessionId: id, cwd });
      assert.equal(history.id, id);
      if (prompt !== undefined) {
        const prompts = history.messages.filter(m => m.type === "user/message" && m.role === "user").map(m => m.text);
        assert.deepEqual(prompts, [prompt], tag + " wrong inherited prompt for fork " + id);
      }
      assert(history.messages.some(m => m.role === "assistant" && m.text.includes("Compatibility reply.")), tag + " missing reply for fork " + id);
    };
    for (const fork of priorForks) await checkHistory(fork);
    const session = await request("create", { cwd });
    sessionId = session.id;
    assert.equal(session.agentPreset, "standard", tag);
    const prompt = "Reply once without using tools. Compatibility session " + sessionId;
    provider.requests.length = 0;
    const [, end] = await Promise.all([request("send", { sessionId, prompt }), wait("turn")]);
    assert.equal(end.type, "turn/end", tag + " " + JSON.stringify(end).slice(0, 240));
    const names = list => list.map(tool => tool.name);
    const definitions = provider.requests.find(list => requiredTools.every(name => names(list).includes(name)));
    assert(definitions, tag + " missing tools in model request: " + JSON.stringify(provider.requests.map(names)));
    const tools = names(definitions);
    if (runtime.version === "0.2.1-rc.5" && runtimeHas(runtime.root, "@deepseek-ai/dsh-experimental-agent-team-profile")) {
      for (const name of ["spawn_teammate", "team_task_create", "team_task_get", "team_task_list", "team_task_update", "wait_agent"]) {
        assert(tools.includes(name), tag + " missing Team tool " + name);
      }
    }
    const { childId } = await request("session-fork", { sessionId });
    assert(childId && childId !== sessionId);
    assert(!priorForks.some(f => f.id === childId || f.prompt === prompt), tag + " reused a compatibility session");
    await checkHistory({ id: childId, prompt });
    if (verify) {
      advance("desktop and plugin checks");
      await verify({ pid: child.pid, readyMs, request, call, modules: () => clientModules, definitions });
    }
    summary = "presets, plugins, " + tools.length + " model tools, fork" + (priorForks.length ? ", restored history x" + priorForks.length : "");
    return { session: childId, prompt, tools };
  } finally {
    advance("shutdown");
    child.stdin.end();
    const code = await closed;
    clearTimeout(timer);
    advance(null);
    assert(!timedOut, tag + " timed out during " + timedOut + " " + errors);
    assert.equal(code, 0, tag + " " + errors);
    assert.doesNotMatch(errors, /entry did not activate|entries did not activate|failed to import/i);
    if (summary) console.log("PASS", tag, summary);
  }
}

export async function withProfile(root, check) {
  const dir = mkdtempSync(join(root, "profile-"));
  for (const name of ["work", "management", "workspace", "appdata", "local", "temp"]) mkdirSync(join(dir, name));
  const provider = await localProvider();
  try {
    return await check(dir, provider);
  } finally {
    provider.server.close();
  }
}

async function chain(root, versions) {
  return withProfile(root, async (dir, provider) => {
    const priorForks = [];
    const samples = [];
    for (const runtime of versions) {
      await runHost(runtime, dir, true, provider);
      const { session, prompt, tools } = await runHost(runtime, dir, false, provider, priorForks);
      priorForks.push({ id: session, prompt });
      samples.push({ runtime, tools });
    }
    return samples;
  });
}

// Compare a switched profile with a clean profile on the SAME installed runtime.
// All samples use the standard preset. Report additions, but fail if a switch
// loses even a tool outside the minimum set checked on each individual run.
function reportToolChanges(chains) {
  const fresh = new Map(chains.map(([sample]) => [sample.runtime, sample.tools]));
  const losses = [];
  for (const samples of chains) {
    for (const [i, { runtime, tools }] of samples.entries()) {
      if (!i) continue;
      const baseline = fresh.get(runtime);
      const missing = baseline.filter(name => !tools.includes(name));
      const added = tools.filter(name => !baseline.includes(name));
      if (missing.length || added.length) {
        const path = samples.slice(0, i + 1).map(s => s.runtime.version);
        console.log(JSON.stringify({ path, modelToolsVsClean: { missing, added } }));
        if (missing.length) losses.push({ path, missing });
      }
    }
  }
  assert.deepEqual(losses, [], "model tools lost after switching DSH versions");
}

if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) {
  const paths = process.argv.slice(2).map(p => resolve(p));
  assert(paths.length, "supply one or more installed DSH roots");
  const runtimes = await Promise.all(paths.map(describe));
  const scratch = mkdtempSync(join(tmpdir(), "mygo-compat-"));
  try {
    if (runtimes.length === 1) await chain(scratch, runtimes);
    for (let i = 1; i < runtimes.length; i++) {
      const a = runtimes[i - 1], b = runtimes[i];
      if (a.version === b.version) console.warn("Same DSH version, checking profile restarts only:", a.version);
      console.log(JSON.stringify({ from: a.version, to: b.version, remote: changes(a.methods, b.methods),
        client: changes(a.clients, b.clients) }));
      // Start each direction with a clean profile. Settle both before deleting their homes.
      const results = await Promise.allSettled([chain(scratch, [a, b, a]), chain(scratch, [b, a, b])]);
      for (const r of results) if (r.status === "rejected") console.error(r.reason);
      assert(results.every(r => r.status === "fulfilled"), "cross-version checks failed");
      reportToolChanges(results.map(r => r.value));
    }
  } finally {
    rmSync(scratch, { recursive: true, force: true, maxRetries: 3 });
  }
}
