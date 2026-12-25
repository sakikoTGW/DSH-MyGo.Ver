import assert from "node:assert/strict";
import test from "node:test";
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { officialModule, resolveNativeProfile } from "./native_profile.mjs";
import { createAdministration } from "./administration.mjs";

const runtime = process.env.DSH_MYGO_RUNTIME_ROOT;
test("a complete isolated native Host exposes the added Remotes, imports through the real official route and unloads optional providers", { skip: !runtime, timeout: 90_000 }, async t => {
  const scratch = mkdtempSync(join(tmpdir(), "mygo-optional-runtime-"));
  const state = join(scratch, "state"), project = join(scratch, "project");
  mkdirSync(project);
  process.env.DSH_HOME = state;
  process.env.DSH_AGENTS_HOME = join(scratch, "agents");
  process.env.DSH_TELEMETRY_DISABLED = "1";
  process.env.DSH_PERMISSION_MODE = "read-only";
  for (const key of Object.keys(process.env)) if (/(_API_KEY|_AUTH_TOKEN|_ACCESS_TOKEN|_SECRET|_CREDENTIALS?|^GH_TOKEN$|^GITHUB_TOKEN$)/i.test(key)) delete process.env[key];
  const environment = {
    get(name) { const value = process.env[name]; return value === undefined ? undefined : { value, source: "process" }; },
    getFrom(name, sources) { return sources.includes("process") ? this.get(name) : undefined; },
  };
  const first = await resolveNativeProfile(runtime, state, state);
  const profilePath = first.resolvedProfile.profile.patchPath;
  writeFileSync(profilePath, readFileSync(profilePath, "utf8") + '\n- insert:\n    - id: fixture-live\n      name: "@deepseek-ai/dsh-experimental-liveshare"\n      config: {}\n    - id: fixture-import\n      name: "@deepseek-ai/dsh-deepseek-chat-import"\n');
  const launch = await resolveNativeProfile(runtime, state, state);
  globalThis.__DSH_NATIVE_INTERACTIONS = { approval: (_request, next) => next(), question: (_request, next) => next() };
  const { runProfile } = await import(officialModule(runtime, "dsh", "lib/profile-boot.js"));
  let root, admin;
  t.after(async () => {
    try { await admin?.close(); }
    finally { await root?.fiber.dispose(); rmSync(scratch, { recursive: true, force: true }); }
  });
  ({ ctx: root } = await runProfile({ ...launch, environment, args: [] }));
  admin = await createAdministration(root, { runtimeRoot: runtime, administration: false, managed: true, assertSession() { throw new Error("unexpected session assertion"); }, emitEvent() {} });
  const refreshed = await admin.call("nativeOptional", "refresh", []);
  assert.equal(refreshed.refreshed, true);
  const endpoints = [
    ["fileReferences", "list"], ["toolResults", "watch"], ["pluginRegistryProbe", "fastest"],
    ["sessionReferenceResolver", "candidates"], ["officeKit", "generation"], ["workspace", "follow"],
    ...["changes", "list", "read", "search", "stat"].map(method => ["workspaceFiles", method]),
    ["deepseekChatImport", "limits"],
    ...["addSessions", "audit", "capabilities", "create", "identity", "list", "relay", "setCapabilities", "setRelay", "stop", "testPublish", "testRelay", "updatePermissions"].map(method => ["liveshareShares", method]),
  ];
  for (const [namespace, method] of endpoints) assert.ok(root.typertGateway.resolveDescriptor(namespace, method, `${namespace}/${method}`));
  const call = (namespace, method, args = []) => admin.call("remote", "invoke", [{ namespace, method, args }]);
  const workspace = await call("workspace", "create", [{ path: project }]);
  const workspaceId = workspace.workspace.workspaceId;
  assert.ok(workspaceId);
  const require = createRequire(new URL(officialModule(runtime, "dsh-deepseek-chat-import")));
  const { zipSync, strToU8 } = require("fflate");
  const time = "2026-12-01T00:00:00Z", id = "runtime-conversation";
  const conversation = { id, title: "Native runtime import", inserted_at: time, current_message_id: 2, messages: [
    { id: 1, parent_id: null, role: "USER", status: "FINISHED", inserted_at: time, fragments: [{ type: "REQUEST", content: "actual route question" }] },
    { id: 2, parent_id: 1, role: "ASSISTANT", status: "FINISHED", inserted_at: time, fragments: [{ type: "RESPONSE", content: "actual route stored answer" }] },
  ] };
  const filePath = join(scratch, "archive.zip");
  writeFileSync(filePath, zipSync({
    "manifest.json": strToU8(JSON.stringify({ export_format_version: 3 })),
    "chat_session_index.json": strToU8(JSON.stringify([{ id, inserted_at: time, updated_at: time }])),
    [`chat_sessions/${id}.json`]: strToU8(JSON.stringify(conversation)),
  }));
  const started = await admin.call("nativeOptional", "importStart", [{ filePath, workspaceId }]);
  const frames = [];
  for (;;) {
    const next = await admin.call("nativeOptional", "importNext", [{ importId: started.importId }]);
    frames.push(...next.frames);
    if (next.closed) break;
  }
  const outcome = frames.find(frame => frame.type === "outcome")?.outcome;
  assert.equal(outcome?.ok, true, JSON.stringify(frames));
  assert.equal(outcome.value.sessionIds.length, 1);
  const stored = await root.sessionPersistence.open(outcome.value.sessionIds[0], { access: "read" });
  try {
    const serialized = JSON.stringify(await stored.read());
    assert.match(serialized, /actual route question/);
    assert.match(serialized, /actual route stored answer/);
  } finally { await stored.close(); }
  const peer = root.connection.createPeer({ principal: { kind: "owner" } });
  const index = await root.webServer.readResource(new Request("http://viewer.invalid/"), peer);
  assert.equal(index.status, 200);
  const html = await index.text();
  assert.match(html, /__DSH_BOOT__/);
  assert.match(html, /dsh-client-ui-chat/);
  await peer.dispose();
  const { FileUploads } = await import(officialModule(runtime, "dsh-client-file-upload"));
  assert.equal(root.fileUploads instanceof FileUploads, true);
  for (const id of ["fixture-live", "fixture-import"]) {
    const entry = [...root.loader.entries()].find(row => row.options.id === id);
    assert.ok(entry);
    // The actual application administrator changes this shared profile in a
    // separate Host. Exercise the same official write, then the project sync.
    const changed = await root.pluginManager.setPluginEnabled(entry.id, false);
    assert.notEqual(changed.application, "failed", JSON.stringify(changed));
    assert.equal((await admin.call("nativeOptional", "refresh", [])).refreshed, true);
  }
  assert.equal(root.get("connection"), undefined);
  assert.equal(root.get("webServer"), undefined);
  assert.equal(root.fileUploads instanceof FileUploads, false);
  assert.equal(typeof root.fileUploads.uploadStream, "function");
  t.diagnostic("all 25 added basic/optional Remotes resolve; actual upload route, parser, workspace, persistence, browser boot roster and native-only unload are exercised");
});
