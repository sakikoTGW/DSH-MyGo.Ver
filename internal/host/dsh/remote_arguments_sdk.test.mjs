import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { officialModule, resolveNativeProfile } from "./native_profile.mjs";
import { createAdministration } from "./administration.mjs";

const runtime = process.env.DSH_MYGO_RUNTIME_ROOT;

test("managed recommendations describe a card with the owning Agent", { skip: !runtime, timeout: 90_000 }, async t => {
  const scratch = mkdtempSync(join(tmpdir(), "mygo-recommendations-"));
  const project = join(scratch, "project");
  mkdirSync(project);
  let root, admin;
  t.after(async () => {
    try { await admin?.close(); }
    finally { await root?.fiber.dispose(); rmSync(scratch, { recursive: true, force: true }); }
  });
  Object.assign(process.env, { DSH_HOME: join(scratch, "home"), DSH_AGENTS_HOME: join(scratch, "agents"),
    DSH_TELEMETRY_DISABLED: "1", DSH_PERMISSION_MODE: "read-only" });
  for (const key of Object.keys(process.env)) {
    if (/(_API_KEY|_AUTH_TOKEN|_ACCESS_TOKEN|_SECRET|_CREDENTIALS?|^GH_TOKEN$|^GITHUB_TOKEN$)/i.test(key)) delete process.env[key];
  }
  const environment = {
    get(name) { const value = process.env[name]; return value === undefined ? undefined : { value, source: "process" }; },
    getFrom(name, sources) { return sources.includes("process") ? this.get(name) : undefined; },
  };
  const { runProfile } = await import(officialModule(runtime, "dsh", "lib/profile-boot.js"));
  const launch = await resolveNativeProfile(runtime, process.env.DSH_HOME, join(scratch, "admin"));
  globalThis.__DSH_NATIVE_INTERACTIONS = { approval: (_request, next) => next(), question: (_request, next) => next() };
  ({ ctx: root } = await runProfile({ ...launch, environment, args: [] }));
  if (![...root.loader.entries()].some(row => row.options.name === "@deepseek-ai/dsh-plugin-recommendations")) {
    return t.skip("SDK without official plugin recommendations");
  }
  assert.ok(root.get("pluginRecommendations"));
  const { sessionId } = await root.sessionController.create({ cwd: project });
  const resolved = await root.sessionController.resolveAgent(sessionId);
  if (resolved.error) throw resolved.error;
  admin = await createAdministration(root, {
    runtimeRoot: runtime, administration: false, managed: true,
    assertSession: async id => { assert.equal(id, sessionId); return resolved.agent.session; }, emitEvent() {},
  });
  assert.deepEqual(await admin.call("pluginRecommendations", "describe", [sessionId, "missing-card"]),
    { status: "refused", reason: "unknown" });
});

test("installed ActionCards dedicated and generic routes resolve a real Agent and validate payload", { skip: !runtime, timeout: 90_000 }, async (t) => {
  const scratch = mkdtempSync(join(tmpdir(), "mygo-action-route-"));
  const project = join(scratch, "project");
  mkdirSync(project);
  process.env.DSH_HOME = join(scratch, "state");
  process.env.DSH_AGENTS_HOME = join(scratch, "agents");
  process.env.DSH_TELEMETRY_DISABLED = "1";
  process.env.DSH_PERMISSION_MODE = "read-only";
  for (const key of Object.keys(process.env)) {
    if (/(_API_KEY|_AUTH_TOKEN|_ACCESS_TOKEN|_SECRET|_CREDENTIALS?|^GH_TOKEN$|^GITHUB_TOKEN$)/i.test(key)) delete process.env[key];
  }
  const environment = {
    get(name) { const value = process.env[name]; return value === undefined ? undefined : { value, source: "process" }; },
    getFrom(name, sources) { return sources.includes("process") ? this.get(name) : undefined; },
  };
  const { runProfile } = await import(officialModule(runtime, "dsh", "lib/profile-boot.js"));
  const launch = await resolveNativeProfile(runtime, process.env.DSH_HOME);
  globalThis.__DSH_NATIVE_INTERACTIONS = { approval: (_request, next) => next(), question: (_request, next) => next() };
  const { ctx: root } = await runProfile({ ...launch, environment, args: [] });
  let admin;
  t.after(async () => {
    try { await admin?.close(); }
    finally { await root.fiber.dispose(); rmSync(scratch, { recursive: true, force: true }); }
  });
  // Compose the official Host explicitly: the minimal installed profile may
  // leave this optional UI service unmounted until a client requests it.
  const { default: ActionCards } = await import(officialModule(runtime, "dsh-action-cards"));
  await root.plugin(ActionCards);
  const { default: WorkspaceFiles } = await import(officialModule(runtime, "dsh-api-workspace-files"));
  await root.plugin(WorkspaceFiles, { search: {} });
  // Direct Cordis composition has no Loader entry from which TypertLoader can
  // discover generated Host definitions. Register those official artifacts.
  for (const pkg of ["dsh-action-cards", "dsh-api-workspace-files"]) {
    const { TYPERT } = await import(officialModule(runtime, pkg, "lib/typert.host.js"));
    root.typert.register(TYPERT);
  }
  const { sessionId } = await root.sessionController.create({ cwd: project });
  const resolved = await root.sessionController.resolveAgent(sessionId);
  if (resolved.error) throw resolved.error;
  assert.ok(root.typertGateway.resolveDescriptor("actionCards", "act", "actionCards/act"));
  const asserted = [];
  admin = await createAdministration(root, {
    runtimeRoot: runtime, administration: false, managed: false,
    assertSession: async id => { asserted.push(id); assert.equal(id, sessionId); return resolved.agent.session; }, emitEvent() {},
  });
  writeFileSync(join(project, "fixture.bin"), Uint8Array.of(0, 127, 255));
  const bytes = await admin.call("remote", "invoke", [{ namespace: "workspaceFiles", method: "readBytes", args: [sessionId, "fixture.bin", {}] }]);
  assert.ok(bytes.data instanceof Uint8Array);
  assert.deepEqual([...bytes.data], [0, 127, 255]);
  const expected = { status: "refused", reason: "unknown" };
  assert.deepEqual(await admin.call("actionCards", "act", [sessionId, "missing-call", "accept"]), expected);
  assert.deepEqual(asserted, [sessionId]);
  const description = await admin.call("remote", "describe", [{ namespace: "actionCards", method: "act" }]);
  assert.equal(description.argumentCount, 3);
  assert.equal(description.minimumArgumentCount, 2);
  const envelope = { namespace: "actionCards", method: "act", context: { name: "agent", identity: sessionId }, args: ["missing-call", "accept"] };
  assert.deepEqual(await admin.call("remote", "invoke", [envelope]), expected);
  await assert.rejects(admin.call("actionCards", "act", [sessionId, "missing-call", "accept", null]), { code: "gateway/input-invalid" });
  await assert.rejects(admin.call("remote", "invoke", [{ ...envelope, args: ["missing-call", "accept", null] }]), { code: "gateway/input-invalid" });
  await assert.rejects(admin.call("actionCards", "act", [sessionId, "missing-call"]), { code: "native/bad-request" });
  await assert.rejects(admin.call("remote", "invoke", [{ ...envelope, args: ["missing-call"] }]), { code: "gateway/arguments-invalid" });
  await assert.rejects(admin.call("remote", "invoke", [{ ...envelope, context: { name: "agent", identity: "missing-agent" } }]), error => Boolean(error.code));
  t.diagnostic("isolated real Session/Agent; omitted payload reaches official unknown-card result; null and missing required arguments remain rejected");
});
