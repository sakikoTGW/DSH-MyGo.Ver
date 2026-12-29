import assert from "node:assert/strict";
import { installNativeSessionStatus } from "./native_status.mjs";

function host(allowed = () => true, stat = async () => ({})) {
  const listeners = new Map();
  const services = new Map();
  return {
    on(name, listener) { listeners.set(name, listener); return () => listeners.delete(name); },
    provide(name, service) { services.set(name, service); },
    get(name) {
      if (name === "remoteAccess") return { allows: ({ id }) => allowed(id) };
      if (name === "sessions") return { get: () => undefined };
      if (name === "sessionPersistence") return { stat };
      return services.get(name);
    },
    emit(name, ...args) { listeners.get(name)?.(...args); },
    listenerCount() { return listeners.size; },
  };
}
function turn(root, sessionId, number, reason = { kind: "completed" }, type = "turn/end") {
  root.emit("session/event", { id: sessionId }, { type, data: { turn: number, reason } });
}
async function next(iterator) {
  const result = await iterator.next();
  assert.equal(result.done, false);
  return result.value;
}

async function testReadSemantics() {
  const root = host();
  const status = installNativeSessionStatus(root);
  assert.deepEqual(status.snapshot(), { items: [] });
  turn(root, "s", 7, { kind: "error" }, "turn/start");
  assert.deepEqual(status.snapshot(), { items: [] });
  turn(root, "s", 1, { kind: "error" });
  assert.deepEqual(status.snapshot().items, [{ sessionId: "s", completedTurn: 1, failed: true, readTurn: 0, manualUnread: false }]);
  await status.mark("s", { type: "unread" });
  await status.mark("s", { type: "acknowledge", throughTurn: 1 });
  assert.equal(status.snapshot().items[0].manualUnread, true, "acknowledgement retains manual unread");
  await status.mark("s", { type: "read", throughTurn: 99 });
  assert.equal(status.snapshot().items[0].manualUnread, false);
  assert.equal(status.snapshot().items[0].readTurn, 1, "read position clamps to completed turn");
  turn(root, "s", 2);
  assert.deepEqual(status.snapshot().items[0], { sessionId: "s", completedTurn: 2, failed: false, readTurn: 1, manualUnread: false });
  await status.mark("s", { type: "read", throughTurn: 0 });
  assert.equal(status.snapshot().items[0].readTurn, 1, "read positions never move backwards");
  await assert.rejects(status.mark("s", { type: "read", throughTurn: -1 }), { code: "native/bad-request" });
}

async function testMarkFailures() {
  const root = host(() => true, async (id) => {
    if (id === "disk-failure") throw new Error("metadata unavailable");
    return undefined;
  });
  const status = installNativeSessionStatus(root);
  await assert.rejects(status.mark("missing", { type: "unread" }), { code: "session-status/not-found" });
  await assert.rejects(status.mark("disk-failure", { type: "unread" }), { code: "session-status/unavailable" });
  assert.deepEqual(status.snapshot(), { items: [] }, "failed marks are not published as success");
}

async function testFollow() {
  const root = host((id) => id === "allowed");
  const status = installNativeSessionStatus(root);
  turn(root, "allowed", 1);
  turn(root, "hidden", 1);
  const abort = new AbortController();
  const iterator = status.follow(abort.signal)[Symbol.asyncIterator]();
  try {
    assert.deepEqual(await next(iterator), { type: "baseline", items: [{ sessionId: "allowed", completedTurn: 1, failed: false, readTurn: 0, manualUnread: false }] });
    await status.mark("allowed", { type: "unread" });
    assert.deepEqual(await next(iterator), { type: "changed", state: { sessionId: "allowed", completedTurn: 1, failed: false, readTurn: 0, manualUnread: true } });
    await status.mark("hidden", { type: "unread" });
    const pending = iterator.next();
    abort.abort();
    assert.deepEqual(await pending, { done: true, value: undefined });
  } finally { abort.abort(); await iterator.return?.(); }
}

async function testClose() {
  const root = host();
  const status = installNativeSessionStatus(root);
  turn(root, "s", 1);
  const abort = new AbortController();
  const iterator = status.follow(abort.signal)[Symbol.asyncIterator]();
  await next(iterator);
  const pending = iterator.next();
  status.close();
  assert.deepEqual(await pending, { done: true, value: undefined });
  assert.equal(root.listenerCount(), 0);
  assert.throws(() => status.snapshot(), { code: "session-status/unavailable" });
  await assert.rejects(status.mark("s", { type: "unread" }), { code: "session-status/unavailable" });
  assert.deepEqual(installNativeSessionStatus(host()).snapshot(), { items: [] }, "reloading starts with empty in-memory state");
  abort.abort();
}

function testLiveOutcomes() {
  const root = host(id => id !== "private");
  const events = [];
  const followers = new Map([["open", {}]]);
  const status = installNativeSessionStatus(root, { followers, emitEvent: e => events.push(e) });
  for (const id of ["open", "private", "scheduled"]) turn(root, id, 1, undefined, "turn/start");
  assert.deepEqual(events.splice(0), [{ type: "native/session-start", sessionId: "scheduled", raw: { data: { turn: 1 } } }]);
  assert.deepEqual(status.snapshot(), { items: [] });
  turn(root, "open", 1);
  turn(root, "private", 1);
  turn(root, "scheduled", 1, { kind: "error", error: { message: "private detail" } });
  turn(root, "scheduled", 2, { kind: "aborted", reason: "user" });
  assert.deepEqual(events, ["error", "aborted"].map((kind, i) => ({
    type: "native/session-result", sessionId: "scheduled", raw: { data: { turn: i + 1, reason: { kind } } },
  })));
  assert.equal(status.read("scheduled").completedTurn, 2);
  assert.equal(status.read("scheduled").failed, false);
  assert.equal(status.read("open").completedTurn, 1);
  status.close();
}

testLiveOutcomes();
await testReadSemantics();
await testMarkFailures();
await testFollow();
await testClose();
console.log("sessionStatus Node behavior: 5 passed, 0 failed");
