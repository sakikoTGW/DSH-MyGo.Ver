import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";

const source = readFileSync(new URL("./bridge.mjs", import.meta.url), "utf8");
const interactionsSource = source.slice(
  source.indexOf("function watchComputerUse(ctx) {"),
  source.indexOf("function dismissQuestion(command) {"),
);
const dismissSource = source.slice(
  source.indexOf("function dismissQuestion(command) {"),
  source.indexOf("async function handle(command"),
);

function questionBridge() {
  const pendingApprovals = new Map();
  const pendingQuestions = new Map();
  const events = [];
  const sandbox = {
    pendingApprovals,
    pendingQuestions,
    restoredQuestionCalls: new Map(),
    emitEvent: event => events.push(event),
    interactionEvent: (type, request) => ({
      type,
      sessionId: request.agent?.session?.id ?? "",
      callId: request.callId,
      questions: request.questions,
    }),
    randomUUID: () => "bridge-generated-question-id",
    AbortController,
  };
  sandbox.globalThis = sandbox;
  runInNewContext(`${interactionsSource}; installInteractions();`, sandbox);
  const dismiss = runInNewContext(`${dismissSource}; dismissQuestion`, sandbox);
  return { sandbox, pendingQuestions, events, dismiss };
}

test("an unkeyed Host question gets a bridge-only id and dismissal rejects its waterfall", async () => {
  const bridge = questionBridge();
  const questionResult = bridge.sandbox.__DSH_NATIVE_INTERACTIONS.question({
    agent: { session: { id: "session-1" } },
    questions: [{ id: "plan-review", question: "Approve?" }],
  }, () => { throw new Error("question should use the installed native interaction"); });
  const settled = questionResult.then(
    value => ({ value }),
    error => ({ error }),
  );

  const requestEvent = bridge.events.find(event => event.type === "question");
  assert.equal(requestEvent.callId, "bridge-generated-question-id");
  assert.equal(bridge.pendingQuestions.get(requestEvent.callId).keyed, false);

  const result = bridge.dismiss({ sessionId: "session-1", callId: requestEvent.callId });
  assert.deepEqual(JSON.parse(JSON.stringify(result)), { accepted: true, dismissal: "cancel" });
  assert.equal(bridge.pendingQuestions.has(requestEvent.callId), false, "Host bridge pending entry must be removed");
  assert.equal(bridge.events.at(-1).type, "question-resolved");
  const rejection = (await settled).error;
  assert.equal(rejection.name, "UserQuestionError");
  assert.equal(rejection.code, "ASK_CANCELLED");
  assert.equal(rejection.message, "the user cancelled ask_user_question");
});

test("blocking computer approvals use the Host deadline and expire without a late answer", async () => {
  const bridge = questionBridge();
  const agent = { session: { id: "session-1" } };
  const controller = new AbortController();
  let watchSignal;
  bridge.sandbox.root = { userQuestions: {
    async *watchTimeout(owner, id, signal) {
      assert.equal(owner, agent);
      assert.equal(id, "timeout-1");
      watchSignal = signal;
      yield { remainingMs: 4200 };
    },
  } };
  const pending = bridge.sandbox.__DSH_NATIVE_INTERACTIONS.question({
    agent, signal: controller.signal, timeout: { id: "timeout-1" },
    questions: [{ id: "cua-system-input" }],
  });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(bridge.events.at(-1).status, "auto-reject");
  assert.equal(bridge.events.at(-1).remainingMs, 4200);
  const err = Object.assign(new Error("expired"), { code: "ASK_TIMED_OUT" });
  controller.abort(err);
  await assert.rejects(pending, { code: "ASK_TIMED_OUT" });
  assert.equal(watchSignal.aborted, true);
  assert.equal(bridge.pendingQuestions.size, 0);
  assert.equal(bridge.events.at(-1).type, "question-resolved");
  assert.equal(bridge.events.some(event => event.status === "continued"), false);
});

test("an officially keyed question is hidden without rejecting or removing Host pending state", () => {
  const bridge = questionBridge();
  const questionResult = bridge.sandbox.__DSH_NATIVE_INTERACTIONS.question({
    callId: "official-call-id",
    agent: { session: { id: "session-1" } },
    questions: [{ id: "timed", question: "Continue?" }],
  }, () => { throw new Error("question should use the installed native interaction"); });
  void questionResult.catch(() => {});

  assert.equal(bridge.pendingQuestions.get("official-call-id").keyed, true);
  const result = bridge.dismiss({ sessionId: "session-1", callId: "official-call-id" });
  assert.deepEqual(JSON.parse(JSON.stringify(result)), { accepted: true, dismissal: "hide" });
  assert.equal(bridge.pendingQuestions.has("official-call-id"), true, "keyed request remains pending for the tool-call row");
  assert.equal(bridge.events.some(event => event.type === "question-resolved"), false);
});

test("unknown, cross-session and continued questions reject dismissal visibly", () => {
  const bridge = questionBridge();
  assert.throws(() => bridge.dismiss({ sessionId: "session-1", callId: "missing" }), /unknown or no longer pending/);

  const keyedRequest = bridge.sandbox.__DSH_NATIVE_INTERACTIONS.question({
    callId: "keyed-call",
    agent: { session: { id: "session-1" } },
    questions: [{ id: "timed", question: "Continue?" }],
  }, () => Promise.resolve());
  void keyedRequest.catch(() => {});
  assert.throws(() => bridge.dismiss({ sessionId: "other-session", callId: "keyed-call" }), /different session/);

  const entry = bridge.pendingQuestions.get("keyed-call");
  entry.keyed = false;
  entry.continued = true;
  assert.throws(() => bridge.dismiss({ sessionId: "session-1", callId: "keyed-call" }), /no longer has a cancellable waterfall/);
  assert.equal(bridge.pendingQuestions.has("keyed-call"), true);
});
