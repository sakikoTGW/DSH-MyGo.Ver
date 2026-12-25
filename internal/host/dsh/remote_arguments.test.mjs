import test from "node:test";
import assert from "node:assert/strict";
import { remoteArgumentDescription, projectRemoteArguments } from "./remote_arguments.mjs";
import { officialModule } from "./native_profile.mjs";

const runtime = process.env.DSH_MYGO_RUNTIME_ROOT;
const fixture = {
  invocation: { kind: "direct" },
  parameters: [
    { name: "name", wire: "name" },
    { name: "options", wire: "options", acceptsUndefined: true },
  ],
};
const envelope = (args, extra = {}) => ({ namespace: "fixture", method: "read", args, ...extra });
const plain = value => JSON.parse(JSON.stringify(value));

test("Remote argument bounds admit optional tails while retaining null and required checks", () => {
  assert.deepEqual(remoteArgumentDescription(fixture), { context: null, mode: null, argumentCount: 2, minimumArgumentCount: 1, cancellation: false });
  for (const args of [["item"], ["item", undefined]]) {
    assert.deepEqual(plain(projectRemoteArguments(fixture, envelope(args))).args, { name: "item" });
  }
  assert.deepEqual(plain(projectRemoteArguments(fixture, envelope(["item", null]))).args, { name: "item", options: null });
  for (const args of [[], [undefined], ["item", {}, "extra"]]) {
    assert.throws(() => projectRemoteArguments(fixture, envelope(args)), { code: "gateway/arguments-invalid" });
  }
  assert.throws(() => projectRemoteArguments(fixture, envelope(["item"], { context: { name: "agent", identity: "a" } })), { code: "gateway/signature-invalid" });
  assert.throws(() => projectRemoteArguments({ ...fixture, mode: "stream" }, envelope(["item"])), { code: "gateway/signature-invalid" });
});

test("Context invocation and scoped lookup exclude only the projected parameter", () => {
  const scoped = {
    ...fixture,
    scope: { context: "agent", wire: "agentId" },
    parameters: [{ name: "agent", wire: "agentId" }, ...fixture.parameters],
    cancellation: { name: "signal" },
  };
  assert.deepEqual(remoteArgumentDescription(scoped), { context: "agent", mode: null, argumentCount: 2, minimumArgumentCount: 1, cancellation: true });
  const context = { name: "agent", identity: "agent-1" };
  assert.deepEqual(plain(projectRemoteArguments(scoped, envelope(["item"], { context }))).args, { agentId: "agent-1", name: "item" });
  assert.throws(() => projectRemoteArguments(scoped, envelope(["item"])), { code: "gateway/context-unavailable" });
  const contextual = { invocation: { kind: "context", context: "agent", wire: "agentId" }, parameters: [{ name: "input" }] };
  assert.equal(remoteArgumentDescription(contextual).argumentCount, 1);
  assert.deepEqual(plain(projectRemoteArguments(contextual, envelope(["text"], { context }))).args, { input: "text", agentId: "agent-1" });
});

test("installed descriptors preserve omission and null semantics for all five optional options methods", { skip: !runtime }, async () => {
  const cases = [
    ["dsh-plugin-manager", "pluginManager", "listVersions", ["fixture"]],
    ["dsh-plugin-manager", "pluginManager", "readBundleDetail", ["fixture", "en"]],
    ["dsh-plugin-manager", "pluginManager", "updateBundle", ["fixture", "1.0.0"]],
    ["dsh-plugin-market", "pluginMarket", "readEntryDetail", ["https://example.invalid/index.json", "fixture", "1.0.0", "en"]],
    ["dsh-experimental-api-speech-to-text", "speech", "prepare", ["fixture-recognizer"]],
  ];
  for (const [pkg, namespace, method, args] of cases) {
    const { default: info } = await import(officialModule(runtime, pkg, "lib/typert.remote-client.js"));
    const descriptor = info.descriptors.find(row => row.namespace === namespace && row.method === method);
    assert.ok(descriptor, `${namespace}/${method} descriptor`);
    const description = remoteArgumentDescription(descriptor);
    assert.equal(description.minimumArgumentCount, args.length, `${namespace}/${method} minimum`);
    assert.equal(description.argumentCount, args.length + 1);
    const optional = descriptor.parameters.at(-1);
    const codec = optional.codec.create();
    const wireName = optional.wire ?? optional.name;
    const base = { namespace, method };
    for (const supplied of [args, [...args, undefined]]) {
      const { args: wire } = projectRemoteArguments(descriptor, { ...base, args: supplied });
      assert.equal(Object.hasOwn(wire, wireName), false);
      assert.equal(codec.safeParse(wire[wireName]).success, true);
    }
    const { args: wire } = projectRemoteArguments(descriptor, { ...base, args: [...args, null] });
    assert.equal(wire[wireName], null);
    assert.equal(codec.safeParse(wire[wireName]).success, false, `${namespace}/${method}: explicit null must reach official rejection`);
    assert.throws(() => projectRemoteArguments(descriptor, { ...base, args: [...args, {}, "extra"] }), { code: "gateway/arguments-invalid" });
    if (args.length) assert.throws(() => projectRemoteArguments(descriptor, { ...base, args: args.slice(0, -1) }), { code: "gateway/arguments-invalid" });
  }
});

test("installed ActionCards descriptor resolves Agent scope and preserves kind-defined absent payload", { skip: !runtime }, async () => {
  const { default: info } = await import(officialModule(runtime, "dsh-action-cards", "lib/typert.remote-client.js"));
  const descriptor = info.descriptors.find(row => row.namespace === "actionCards" && row.method === "act");
  assert.deepEqual(remoteArgumentDescription(descriptor), { context: "agent", mode: null, argumentCount: 3, minimumArgumentCount: 2, cancellation: false });
  const base = { namespace: "actionCards", method: "act", context: { name: "agent", identity: "fixture-session" } };
  const omitted = projectRemoteArguments(descriptor, { ...base, args: ["fixture-call", "accept"] });
  assert.deepEqual(plain(omitted.args), { agentId: "fixture-session", callId: "fixture-call", verb: "accept" });
  const codec = descriptor.parameters.find(row => row.name === "payload").codec.create();
  assert.ok(codec.safeParse(omitted.args.payload).success);
  assert.equal(codec.safeParse(projectRemoteArguments(descriptor, { ...base, args: ["fixture-call", "accept", null] }).args.payload).success, false);
  const { ActionCards } = await import(officialModule(runtime, "dsh-action-cards"));
  const receiver = { reconciled: async () => undefined, projection: { stateOf: () => ({ view: { decisions: {} } }) } };
  const kind = { act: async (_agent, _proposal, _verb, payload) => payload === undefined ? { status: "accepted" } : { status: "refused", reason: "fixture-payload-present" } };
  const perform = payload => ActionCards.prototype.perform.call(receiver, { id: "fixture-session", session: {} }, kind, { callId: "fixture-call" }, "accept", { writes: false }, payload);
  assert.deepEqual(await perform(omitted.args.payload), { status: "accepted" });
  assert.deepEqual(await perform({}), { status: "refused", reason: "fixture-payload-present" });
});
