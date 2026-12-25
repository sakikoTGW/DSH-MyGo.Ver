/** Real installed SDK composition, Gateway, Agent, Session log and restart. No model or credentials. */
import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createAdministration } from "./administration.mjs";
import { createSessionInspector } from "./native_compat.mjs";
import { installNativeActionCards } from "./native_actions.mjs";
import { installedPackageDir, officialModule, resolveNativeProfile } from "./native_profile.mjs";

const runtime = process.env.DSH_MYGO_RUNTIME_ROOT;
const native = process.env.DSH_ACTION_CARDS_NATIVE === "1";
const evidence = process.env.DSH_ACTION_CARDS_EVIDENCE_DIR;
const fence = "`".repeat(3);

test("known Host card dismisses durably and survives an actual profile restart", { skip: !runtime, timeout: 150_000 }, async (t) => {
  const scratch = mkdtempSync(join(tmpdir(), "mygo-action-lifecycle-"));
  const project = join(scratch, "project");
  mkdirSync(project);
  Object.assign(process.env, { DSH_HOME: join(scratch, "state"), DSH_AGENTS_HOME: join(scratch, "agents"),
    DSH_TELEMETRY_DISABLED: "1", DSH_PERMISSION_MODE: "read-only" });
  for (const key of Object.keys(process.env)) {
    if (/(_API_KEY|_AUTH_TOKEN|_ACCESS_TOKEN|_SECRET|_CREDENTIALS?|^GH_TOKEN$|^GITHUB_TOKEN$)/i.test(key)) delete process.env[key];
  }
  const environment = {
    get(name) { const value = process.env[name]; return value === undefined ? undefined : { value, source: "process" }; },
    getFrom(name, sources) { return sources.includes("process") ? this.get(name) : undefined; },
  };
  const version = JSON.parse(readFileSync(join(installedPackageDir(runtime, "@deepseek-ai/dsh"), "package.json"), "utf8")).version;
  const { runProfile } = await import(officialModule(runtime, "dsh", "lib/profile-boot.js"));
  const sessionModule = await import(officialModule(runtime, "dsh-session"));
  const launch = await resolveNativeProfile(runtime, process.env.DSH_HOME);
  globalThis.__DSH_NATIVE_INTERACTIONS = { approval: (_request, next) => next(), question: (_request, next) => next() };
  let root, admin, cards;
  async function stop() {
    await admin?.close(); admin = undefined;
    if (native) await cards?.close();
    cards = undefined;
    await root?.fiber.dispose(); root = undefined;
  }
  t.after(async () => { try { await stop(); } finally { rmSync(scratch, { recursive: true, force: true }); } });
  async function boot() {
    ({ ctx: root } = await runProfile({ ...launch, environment, args: [] }));
    if (native) {
      assert.equal(root.get("actionCards", false), undefined, "native branch must own the receiver");
      cards = installNativeActionCards(root, { inspect: await createSessionInspector(root, runtime), sessionModule });
      await root.plugin({ name: "action-lifecycle-native", apply(ctx) { ctx.effect(() => { ctx.provide("actionCards", cards); }); } });
    } else {
      const { default: ActionCards } = await import(officialModule(runtime, "dsh-action-cards"));
      await root.plugin(ActionCards);
      const { TYPERT } = await import(officialModule(runtime, "dsh-action-cards", "lib/typert.host.js"));
      root.typert.register(TYPERT);
      cards = root.actionCards;
    }
    admin = await createAdministration(root, { runtimeRoot: runtime, administration: false, managed: false,
      assertSession: async id => {
        const resolved = await root.sessionController.resolveAgent(id);
        if (resolved.error) throw resolved.error;
        return resolved.agent.session;
      }, emitEvent() {} });
  }
  await boot();
  const descriptor = native ? undefined : root.typertGateway.resolveDescriptor("actionCards", "act", "actionCards/act");
  const identityField = native ? "cardId" : descriptor.parameters.find(parameter => ["cardId", "callId"].includes(parameter.name))?.name;
  assert.ok(identityField, "installed descriptor declares the native identity contract");
  const { sessionId } = await root.sessionController.create({ cwd: project });
  const resolved = await root.sessionController.resolveAgent(sessionId);
  if (resolved.error) throw resolved.error;
  const session = resolved.agent.session;
  const messageId = "fixture-assistant-card";
  const callId = "fixture-propose-tool";
  const fields = { action: "lifecycle_unknown_kind", title: "真实 Host 卡片", brief: "验证忽略操作写入会话并可在重启后恢复。", details: {} };
  const content = [
    { type: "text", text: fence + "action-card\n" + JSON.stringify(fields) + "\n" + fence },
    { type: "tool-call", id: callId, name: "propose_action", arguments: JSON.stringify(fields) },
  ];
  const stream = content.flatMap((block, index) => [
    { type: "chunk", time: 1, chunk: { type: "block-start", index, blockType: block.type } },
    { type: "chunk", time: 1, chunk: { type: "block-end", index, block } },
  ]);
  stream.push({ type: "chunk", time: 1, chunk: { type: "finish", reason: { kind: "tool-calls" } } });
  session.append("turn/start", { turn: 1 });
  session.append("step/start", { turn: 1, step: 1 });
  session.append("assistant/message", { turn: 1, step: 1, stream, message: { id: messageId, role: "assistant",
    source: { kind: "model", provider: "fixture", model: "fixture" }, content } }, { surfaceOp: "append" });
  session.append("tool/call", { turn: 1, step: 1, callId, name: "propose_action", arguments: JSON.stringify(fields) });
  session.append("tool/result", { turn: 1, step: 1, message: { id: "fixture-tool-result", role: "tool", toolCallId: callId, source: { kind: "tool", callId },
    content: [{ type: "text", text: "Action offered." }] } }, { surfaceOp: "append" });
  session.append("step/end", { turn: 1, step: 1 });
  session.append("turn/end", { turn: 1, reason: { kind: "completed" } });
  const id = identityField === "cardId" ? messageId : callId;
  const wrongId = identityField === "cardId" ? callId : messageId;
  const before = await admin.call("actionCards", "view", [sessionId]);
  assert.deepEqual(Object.keys(before.proposals), [id]);
  assert.equal(before.proposals[id][identityField], id);
  assert.equal(before.proposals[wrongId], undefined, "message and tool identities are not aliases");
  const beforeRefusal = session.seq;
  assert.deepEqual(await admin.call("actionCards", "act", [sessionId, wrongId, "dismiss"]), { status: "refused", reason: "unknown" });
  assert.equal(session.seq, beforeRefusal, "wrong identity must not write a decision");
  const decision = { [identityField]: id, action: fields.action, phase: "dismissed" };
  assert.deepEqual(await admin.call("actionCards", "act", [sessionId, id, "dismiss"]), { status: "settled", decision });
  const after = await admin.call("actionCards", "view", [sessionId]);
  assert.deepEqual(after.decisions[id], decision);
  const decisionsOf = events => events.filter(event => event.type === "action-cards/decision" || sessionModule.pluginRecordOf(event)?.type === "plugin:action-cards/decision");
  const receipt = decisionsOf(session.snapshotEvents());
  assert.equal(receipt.length, 1);
  assert.ok(await root.sessions.flush(session), "official durability listener must participate");
  await stop();
  await boot();
  const inspect = await createSessionInspector(root, runtime);
  const persisted = await inspect(sessionId);
  const durableReceipts = decisionsOf(persisted.events);
  assert.deepEqual(durableReceipts, receipt, "new profile reads the actual disk receipt before activating an Agent");
  const restored = await root.sessionController.resolveAgent(sessionId);
  if (restored.error) throw restored.error;
  const replayed = await admin.call("actionCards", "view", [sessionId]);
  assert.deepEqual(replayed, after, "projection replays the original proposal and entire decision");
  assert.deepEqual(await admin.call("actionCards", "act", [sessionId, id, "dismiss"]), { status: "settled", decision });
  assert.equal(decisionsOf(restored.agent.session.snapshotEvents()).length, 1, "repeat dismiss after restart is idempotent");
  if (evidence) {
    mkdirSync(evidence, { recursive: true });
    writeFileSync(join(evidence, `${native ? "native" : "official"}-${version}-lifecycle.json`), JSON.stringify({ version,
      receiver: native ? "MyGo native compatibility on installed SDK" : "official installed ActionCards", identityField,
      proposalOrigin: "test appends identified model/tool events to a real durable Session; no model execution", before, after, replayed, durableReceipts }, null, 2) + "\n", "utf8");
  }
  t.diagnostic(`${version}; ${native ? "native fallback" : "official Gateway"}; ${identityField}=${id}; known proposal -> settled -> disk receipt -> new profile replay -> idempotent dismiss`);
});
