import assert from "node:assert/strict";
import test from "node:test";
import { mkdtemp, writeFile, readFile, rm, mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { createRequire } from "node:module";
import { pathToFileURL } from "node:url";
import { randomUUID } from "node:crypto";
import { createNativeOptionalTransport } from "./native_optional_transport.mjs";
import { installedPackageDir, officialModule, runtimeHas } from "./native_profile.mjs";

const peer = { id: "native-fixture", principal: { kind: "owner" } };
const encoder = new TextEncoder();
const outcome = { type: "outcome", outcome: { ok: true, value: { sessionIds: ["fixture-stored-session"] } } };
function ndjson(...frames) {
  return new Response(frames.map(frame => JSON.stringify(frame) + "\n").join(""), { headers: { "content-type": "application/x-ndjson" } });
}
async function fixture(t, route, maximum = 1024 * 1024) {
  const directory = await mkdtemp(join(tmpdir(), "mygo-optional-carrier-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const filePath = join(directory, "export.zip");
  const bytes = Uint8Array.of(0, 1, 127, 128, 255);
  await writeFile(filePath, bytes);
  const lifetime = new AbortController();
  const root = {
    get(name) { return name === "connection" ? { createSharedFetchHandler(channel) { assert.equal(channel, "/api"); return { fetch: route }; } } : undefined; },
    typertGateway: { async invoke(request) { assert.equal(request.peer, peer); assert.equal(request.namespace, "deepseekChatImport"); assert.equal(request.method, "limits"); return { maxUploadBytes: maximum }; } },
  };
  const transport = createNativeOptionalTransport(root, { peer, signal: lifetime.signal });
  t.after(() => transport.dispose());
  return { directory, filePath, bytes, transport, lifetime, root };
}
async function collect(transport, importId) {
  const frames = [];
  for (;;) {
    const next = await transport.handle("importNext", { importId });
    frames.push(...next.frames);
    if (next.closed) return { frames, cancelled: next.cancelled };
  }
}

test("native import sends the selected bytes to the official route and preserves its final outcome", async t => {
  let received = false;
  const f = await fixture(t, async (request, owner) => {
    assert.equal(owner, peer);
    assert.equal(request.method, "POST");
    assert.equal(new URL(request.url).pathname, "/api/deepseek-chat-import/archive");
    assert.equal(new URL(request.url).searchParams.get("workspaceId"), "workspace with spaces");
    assert.equal(request.headers.get("content-type"), "application/octet-stream");
    assert.equal(request.headers.get("content-length"), "5");
    assert.deepEqual(new Uint8Array(await request.arrayBuffer()), Uint8Array.of(0, 1, 127, 128, 255));
    received = true;
    return ndjson({ type: "progress", done: 0, total: 1 }, { type: "progress", done: 1, total: 1 }, outcome);
  });
  const started = await f.transport.handle("importStart", { filePath: f.filePath, workspaceId: "workspace with spaces" });
  const completed = await collect(f.transport, started.importId);
  assert.equal(received, true);
  assert.deepEqual(completed.frames.at(-1), outcome);
  assert.equal(completed.cancelled, false);
});

test("account export needs an enabled service, uses its own route and reports progress", async t => {
  let calls = 0;
  const client = { locale: "zh-CN" };
  const input = { workspaceId: "project", account: true, client };
  const f = await fixture(t, async (request, owner) => {
    calls++;
    assert.equal(owner, peer);
    assert.equal(new URL(request.url).pathname, "/api/deepseek-chat-import/account");
    assert.equal(request.headers.get("content-type"), "application/json");
    assert.deepEqual(await request.json(), { workspaceId: "project", client });
    return ndjson({ type: "export", state: "waiting" }, { type: "download", received: 4, total: null },
      { type: "progress", done: 1, total: 1 }, outcome);
  });
  await assert.rejects(f.transport.handle("importStart", input), { code: "native/feature-disabled" });
  f.root.typertGateway.invoke = async () => ({ maxUploadBytes: 10, account: true });
  await assert.rejects(f.transport.handle("importStart", { ...input, filePath: f.filePath }), { code: "native/bad-request" });
  assert.equal(calls, 0);
  const { importId } = await f.transport.handle("importStart", input);
  const result = await collect(f.transport, importId);
  assert.deepEqual(result.frames.map(f => f.type), ["export", "download", "progress", "outcome"]);
  assert.equal(calls, 1);
});

test("official configured archive limits reject a file before invoking the route", async t => {
  let calls = 0;
  const f = await fixture(t, () => { calls++; }, 4);
  await assert.rejects(f.transport.handle("importStart", { filePath: f.filePath, workspaceId: "workspace" }), { code: "native/import-too-large" });
  assert.equal(calls, 0);
});

test("an HTTP error and a stream without an outcome remain failures", async t => {
  for (const response of [new Response("not available", { status: 404 }), ndjson({ type: "progress", done: 0, total: 1 })]) {
    const f = await fixture(t, async request => { await request.arrayBuffer(); return response; });
    const started = await f.transport.handle("importStart", { filePath: f.filePath, workspaceId: "workspace" });
    const completed = await collect(f.transport, started.importId);
    assert.equal(completed.frames.at(-1).type, "failure");
    assert.equal(completed.frames.some(frame => frame.type === "outcome"), false);
  }
});

test("cancellation stops the official response stream and permits another import", async t => {
  let ready;
  const opened = new Promise(resolve => { ready = resolve; });
  let cancelled = false;
  const f = await fixture(t, async request => {
    await request.arrayBuffer();
    return new Response(new ReadableStream({ start() { ready(); }, cancel() { cancelled = true; } }), { headers: { "content-type": "application/x-ndjson" } });
  });
  const started = await f.transport.handle("importStart", { filePath: f.filePath, workspaceId: "workspace" });
  await opened;
  await assert.rejects(f.transport.handle("importStart", { filePath: f.filePath, workspaceId: "workspace" }), { code: "native/import-busy" });
  const result = await f.transport.handle("importCancel", { importId: started.importId });
  assert.equal(result.cancelled, true);
  assert.equal(cancelled, true);
  const again = await f.transport.handle("importStart", { filePath: f.filePath, workspaceId: "workspace" });
  await f.transport.handle("importCancel", { importId: again.importId });
});

test("a cancelled progress read does not consume the import or permit concurrent readers", async t => {
  const f = await fixture(t, async request => {
    await request.arrayBuffer();
    return new Response(new ReadableStream({}), { headers: { "content-type": "application/x-ndjson" } });
  });
  const started = await f.transport.handle("importStart", { filePath: f.filePath, workspaceId: "workspace" });
  const read = new AbortController();
  const pending = f.transport.handle("importNext", { importId: started.importId }, read.signal);
  await assert.rejects(f.transport.handle("importNext", { importId: started.importId }), { code: "native/import-reader" });
  read.abort(new Error("read cancelled"));
  await assert.rejects(pending, /read cancelled/);
  await f.transport.handle("importCancel", { importId: started.importId });
});

test("Host disposal aborts a pending import and rejects subsequent starts", async t => {
  const f = await fixture(t, async request => {
    await request.arrayBuffer();
    return new Response(new ReadableStream({}), { headers: { "content-type": "application/x-ndjson" } });
  });
  await f.transport.handle("importStart", { filePath: f.filePath, workspaceId: "workspace" });
  f.lifetime.abort();
  await f.transport.dispose();
  await assert.rejects(f.transport.handle("importStart", { filePath: f.filePath, workspaceId: "workspace" }), { code: "native/closed" });
});

test("concurrent starts cannot pass the limit check together or revive a disposed Host", async t => {
  let calls = 0;
  const f = await fixture(t, async () => { calls++; return ndjson(outcome); });
  const limits = Promise.withResolvers();
  f.root.typertGateway.invoke = () => limits.promise;
  const pending = f.transport.handle("importStart", { filePath: f.filePath, workspaceId: "workspace" });
  await assert.rejects(f.transport.handle("importStart", { filePath: f.filePath, workspaceId: "workspace" }), { code: "native/import-busy" });
  await f.transport.dispose();
  limits.resolve({ maxUploadBytes: 1024 });
  await assert.rejects(pending, { code: "native/closed" });
  assert.equal(calls, 0);
});

// The installed official importer keeps its upload/parser functions private.
// Evaluate that published module with its real imported dependencies, exposing
// only two private functions to this fixture. No parser or persistence substitute.
async function officialImporter(runtimeRoot) {
  const filename = new URL(officialModule(runtimeRoot, "dsh-deepseek-chat-import"));
  const source = await readFile(filename, "utf8");
  const require = createRequire(filename);
  const names = [], values = [];
  const body = source.replace(/^import (.+) from "([^"]+)";$/gm, (_line, clause, specifier) => {
    names.push({ clause, specifier }); return "";
  }).replace(/^export \{[^\n]+\};\s*$/m, "");
  const identifiers = [];
  for (const { clause, specifier } of names) {
    const module = await import(specifier.startsWith("node:") ? specifier : pathToFileURL(require.resolve(specifier)).href);
    if (!clause.startsWith("{")) { identifiers.push(clause); values.push(module.default); continue; }
    for (const item of clause.slice(1, -1).split(",")) {
      const [exported, local = exported] = item.trim().split(/\s+as\s+/);
      identifiers.push(local); values.push(module[exported]);
    }
  }
  return Function(...identifiers, body + "\nreturn {createUploadRoute,importDeepseekChatExport};")(...values);
}

const runtimeRoot = process.env.DSH_MYGO_RUNTIME_ROOT;
test("the native carrier imports a real DeepSeek archive through the official parser and reopens its persisted Session", { skip: !runtimeRoot }, async t => {
  const f = await fixture(t, () => { throw new Error("route not installed"); });
  const require = createRequire(new URL(officialModule(runtimeRoot, "dsh-deepseek-chat-import")));
  const { zipSync, strToU8 } = require("fflate");
  const time = "2026-12-01T00:00:00Z", conversationId = "fixture-conversation";
  const conversation = { id: conversationId, title: "Native imported conversation", inserted_at: time, current_message_id: 2, messages: [
    { id: 1, parent_id: null, role: "USER", status: "FINISHED", inserted_at: time, fragments: [{ type: "REQUEST", content: "native import question" }] },
    { id: 2, parent_id: 1, role: "ASSISTANT", status: "FINISHED", inserted_at: time, fragments: [{ type: "RESPONSE", content: "official persistence answer" }] },
  ] };
  await writeFile(f.filePath, zipSync({
    "manifest.json": strToU8(JSON.stringify({ export_format_version: 3 })),
    "chat_session_index.json": strToU8(JSON.stringify([{ id: conversationId, inserted_at: time, updated_at: time }])),
    [`chat_sessions/${conversationId}.json`]: strToU8(JSON.stringify(conversation)),
  }));
  if (runtimeHas(runtimeRoot, "@deepseek-ai/dsh-session-data-persisted")) {
    // 0.3 stages a file descriptor, then stores through SessionData and the
    // Agent factory. Exercise the installed stack, including the default row.
    const { withProfile, runHost } = await import("../../../scripts/check-dsh-compat.mjs");
    const { version } = JSON.parse(await readFile(join(installedPackageDir(runtimeRoot, "@deepseek-ai/dsh"), "package.json")));
    await withProfile(f.directory, (dir, provider) => runHost({ version, root: runtimeRoot }, dir, false, provider, undefined, {
      unified: true,
      async verify({ request, call }) {
        const path = join(dir, "work");
        const { workspace } = await call("remote", "invoke", { namespace: "workspace", method: "create", args: [{ path }] });
        const { importId } = await call("nativeOptional", "importStart", { filePath: f.filePath, workspaceId: workspace.workspaceId });
        const { frames } = await collect({ handle: (method, input) => call("nativeOptional", method, input) }, importId);
        const result = frames.find(frame => frame.type === "outcome")?.outcome;
        assert.equal(result?.ok, true, JSON.stringify(frames));
        assert.deepEqual(result.value.skipped, []);
        assert.equal(result.value.sessionIds.length, 1);
        const history = await request("open", { sessionId: result.value.sessionIds[0], cwd: path });
        assert.equal(history.cwd, path);
        assert(history.messages.some(m => m.role === "user" && m.text === "native import question"));
        assert(history.messages.some(m => m.role === "assistant" && m.text === "official persistence answer"));
      },
    }));
    return;
  }
  const { Context } = await import(officialModule(runtimeRoot, "cordis"));
  const persistenceModule = await import(officialModule(runtimeRoot, "dsh-session-persistence-jsonl"));
  const context = new Context();
  t.after(() => context.fiber.dispose());
  const persistenceRoot = join(f.directory, "sessions");
  await context.plugin(persistenceModule, { root: persistenceRoot, compression: "none" }).await();
  const persistence = context.get("sessionPersistence");
  assert.ok(persistence);
  const { createUploadRoute, importDeepseekChatExport } = await officialImporter(runtimeRoot);
  const attached = [];
  const workspace = { id: "fixture-workspace", path: f.directory, async attachSession(id) { attached.push(id); } };
  let active = false;
  const route = createUploadRoute({
    maxUploadBytes: 1024 * 1024,
    workspace(id) { return id === workspace.id ? workspace : undefined; },
    claim() { if (active) return; active = true; return { signal: f.lifetime.signal, release() { active = false; } }; },
    async import(archive, target, onProgress, signal) {
      return importDeepseekChatExport({ persistence, createId: randomUUID, workspaceRegistered: id => id === workspace.id, warn: message => t.diagnostic(message) }, {
        archive, workspace: target, onProgress, limits: { maxSessions: 1000, maxEntryBytes: 1024 * 1024, maxTitleBytes: 80 },
      }, signal);
    },
    failed(error) { t.diagnostic(String(error)); },
  });
  f.root.get = name => name === "connection" ? { createSharedFetchHandler: () => ({ fetch: route }) } : undefined;
  const started = await f.transport.handle("importStart", { filePath: f.filePath, workspaceId: workspace.id });
  const completed = await collect(f.transport, started.importId);
  const result = completed.frames.find(frame => frame.type === "outcome")?.outcome;
  assert.equal(result?.ok, true, JSON.stringify(completed.frames));
  assert.equal(result.value.sessionIds.length, 1);
  assert.deepEqual(attached, result.value.sessionIds);
  assert.deepEqual(result.value.skipped, []);
  const stored = await persistence.open(result.value.sessionIds[0], { access: "read" });
  try {
    const events = await stored.read();
    const serialized = JSON.stringify(events);
    assert.match(serialized, /native import question/);
    assert.match(serialized, /official persistence answer/);
    assert.equal(stored.header.cwd, workspace.path);
  } finally { await stored.close(); }
});
