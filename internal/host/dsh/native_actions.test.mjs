/**
 * Behavior of the native actionCards and pluginRecommendations Host services.
 *
 * The fake Host below carries the field names the installed runtime uses
 * (sessionController.inspect -> { meta, inheritedEventCount, events },
 * pluginManager.listBundles -> BundleInfo rows, agents.get -> live Agent), so every
 * assertion runs the adapter's own fold, registration and refusal paths. No test
 * here reaches the installed SDK.
 */
import assert from "node:assert/strict";
import test from "node:test";
import { actionCardFences, installNativeActionCards as createActionCards, installNativePluginRecommendations } from "./native_actions.mjs";

// Inject the declared vocabulary for unit fixtures without changing process-wide SDK settings.
const installNativeActionCards = (root, options = {}) => createActionCards(root, {
  sessionModule: { KNOWN_SESSION_EVENT_TYPES: new Set(["action-cards/decision"]) }, ...options,
});

/** The three-backtick fence marker, escaped so this file carries no literal run. */
const FENCE = "\x60\x60\x60";
const DECISION_EVENT = "action-cards/decision";
const DECISION_RECORD = "plugin:action-cards/decision";

function cardBlock(fields) {
  return "\n\n" + FENCE + "action-card\n" + JSON.stringify(fields) + "\n" + FENCE;
}

function pluginCard(name) {
  return { action: "enable_official_plugin", title: "Official plugin", brief: "Add web search", details: { name } };
}

function card(fields) {
  return { action: "create_personalized_page", title: "Add a page", brief: "Put it in the sidebar", details: { slot: "sidebar-right" }, ...fields };
}

function makeSession(id, options = {}) {
  const events = [];
  return {
    id,
    header: { id, ...(options.origin === undefined ? {} : { origin: options.origin }) },
    inheritedEventCount: options.inheritedEventCount ?? 0,
    events,
    append(type, data) {
      events.push({ type, seq: events.length, time: 1700000000000, data: structuredClone(data) });
    },
  };
}

function logged(session, event) {
  session.events.push({ seq: session.events.length, time: 1700000000000, ...event });
}

function answer(session, id, turn, text, extra = {}) {
  logged(session, {
    type: "assistant/message",
    data: { turn, step: 0, message: { id, role: "assistant", content: [{ type: "text", text }] }, ...extra },
  });
}

function textBlockAnswer(session, id, turn, blocks) {
  logged(session, {
    type: "assistant/message",
    data: { turn, step: 0, message: { id, role: "assistant", content: blocks } },
  });
}

function host({ sessions = [], live = [], bundles = [], remoteAccess, sandboxPolicy } = {}) {
  const known = new Map(sessions.map((session) => [session.id, session]));
  const agents = new Map(live.map((session) => [session.id, { id: session.id, session }]));
  return {
    sessionController: {
      async inspect(id) {
        const session = known.get(id);
        if (session === undefined) throw Object.assign(new Error('session "' + id + '" not found'), { code: "session/not-found" });
        return { meta: session.header, inheritedEventCount: session.inheritedEventCount, events: session.events };
      },
    },
    agents: { get: (id) => agents.get(id) },
    pluginManager: { async listBundles() { return bundles; } },
    listeners: new Map(),
    on(event, listener) {
      this.listeners.set(event, listener);
      return () => this.listeners.delete(event);
    },
    get(name) {
      if (name === "remoteAccess") return remoteAccess;
      if (name === "sandboxPolicy") return sandboxPolicy;
      if (name === "sessions") return { get: (id) => known.get(id) };
      return undefined;
    },
  };
}

function installed(options) {
  const sessions = options.sessions ?? [];
  const root = host({ ...options, sessions });
  return { root, cards: installNativeActionCards(root) };
}

/** Events this Session logged of one type. */
function eventsOf(session, type) {
  return session.events.filter((event) => event.type === type);
}

test("fence reader matches the official block rules", () => {
  assert.deepEqual(actionCardFences(FENCE + "action-card\n{\"a\":1}\n" + FENCE), ['{"a":1}']);
  assert.deepEqual(actionCardFences(FENCE + " action-card js\nline\n" + FENCE + "  "), ["line"]);
  assert.deepEqual(actionCardFences(FENCE + "json\n{}\n" + FENCE), []);
  assert.deepEqual(actionCardFences(FENCE + "action-cardx\n{}\n" + FENCE), []);
  assert.deepEqual(actionCardFences(FENCE + "a\x60b\n{}\n" + FENCE), [], "a backtick in the info string opens no fence");
  assert.deepEqual(actionCardFences("    " + FENCE + "action-card\n{}\n    " + FENCE), [], "four spaces open no fence");
  assert.deepEqual(actionCardFences("- " + FENCE + "action-card\n  {\"a\":1}\n  " + FENCE), ['{"a":1}'], "a list item's fence outdents");
  assert.deepEqual(actionCardFences(FENCE + "action-card\n{\"a\":1}"), ['{"a":1}'], "an unclosed fence runs to the end");
  assert.deepEqual(actionCardFences("~~~action-card\r\n{\"a\":1}\r\n~~~"), ['{"a":1}']);
});

test("view admits one card per turn, from the first valid block", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, "Done." + cardBlock(card({ title: "  First  " })));
  answer(session, "m2", 1, "More." + cardBlock(card({ title: "Same turn" })));
  answer(session, "m3", 2, "Two blocks." + cardBlock(card({ title: "Chosen" })) + cardBlock(card({ title: "Ignored" })));
  answer(session, "m4", 3, "Cut off." + cardBlock(card({ title: "Interrupted" })), { interrupted: true });
  answer(session, "m5", 4, FENCE + "action-card\n{\"action\":\"create_personalized_page\",\"title\":\"Broken\"" + "\n" + FENCE);
  answer(session, "m6", 4, "After the broken block." + cardBlock(card({ title: "Admitted after" })));
  textBlockAnswer(session, "m7", 5, [{ type: "reasoning", text: cardBlock(card({ title: "Reasoning" })) }]);
  const { cards } = installed({ sessions: [session] });

  const view = await cards.view("s");
  assert.deepEqual(Object.keys(view.proposals).sort(), ["m1", "m3", "m6"]);
  assert.deepEqual(view.proposals.m1, {
    cardId: "m1", turn: 1, action: "create_personalized_page", title: "First", brief: "Put it in the sidebar",
    details: { slot: "sidebar-right" },
  });
  assert.deepEqual(Object.keys(view.decisions), [], "no decision is recorded yet");
});

test("a blank title, a non-object details and a missing fence create no card", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, cardBlock({ action: "create_personalized_page", title: "   ", brief: "b", details: {} }));
  answer(session, "m2", 2, cardBlock({ action: "create_personalized_page", title: "t", brief: "b", details: [1] }));
  answer(session, "m3", 3, cardBlock({ action: "", title: "t", brief: "b", details: {} }));
  answer(session, "m4", 4, "No fence here at all.");
  const { cards } = installed({ sessions: [session] });
  assert.deepEqual(await cards.view("s"), { proposals: {}, decisions: {} });
});

test("a subagent Session and a fork-inherited prefix offer no cards", async () => {
  const child = makeSession("child", { origin: "subagent" });
  answer(child, "m1", 1, "Done." + cardBlock(card()));
  const forked = makeSession("forked", { inheritedEventCount: 2 });
  logged(forked, { type: "assistant/message", data: { turn: 1, message: { id: "inherited", content: [{ type: "text", text: cardBlock(card()) }] } } });
  logged(forked, { type: "assistant/message", data: { turn: 2, message: { id: "inherited-2", content: [{ type: "text", text: "plain" }] } } });
  answer(forked, "own", 3, "Own answer." + cardBlock(card()));
  const { cards } = installed({ sessions: [child, forked] });
  assert.deepEqual((await cards.view("child")).proposals, {}, "only a live root offers a card");
  assert.deepEqual(Object.keys((await cards.view("forked")).proposals), ["own"]);
});

test("decisions fold the latest record of one card and skip malformed payloads", async () => {
  const session = makeSession("s");
  logged(session, { type: DECISION_EVENT, data: { cardId: "m1", action: "create_personalized_page", phase: "placed", data: { slot: "page" } } });
  logged(session, { type: DECISION_EVENT, data: { cardId: "m1", action: "create_personalized_page", phase: "removed" } });
  logged(session, { type: DECISION_EVENT, data: { cardId: "m2", action: "create_personalized_page", phase: "placed", extra: true } });
  logged(session, { type: DECISION_EVENT, data: { cardId: "", action: "create_personalized_page", phase: "placed" } });
  logged(session, { type: DECISION_RECORD, ignorable: true, data: { cardId: "m3", action: "create_personalized_page", phase: "placed" } });
  logged(session, { type: DECISION_RECORD, data: { cardId: "m4", action: "create_personalized_page", phase: "placed" } });
  logged(session, { type: DECISION_EVENT, data: { cardId: "__proto__", action: "create_personalized_page", phase: "placed" } });
  const { cards } = installed({ sessions: [session] });

  const view = await cards.view("s");
  assert.deepEqual(view.decisions, {
    m1: { cardId: "m1", action: "create_personalized_page", phase: "removed" },
    m3: { cardId: "m3", action: "create_personalized_page", phase: "placed" },
    ["__proto__"]: { cardId: "__proto__", action: "create_personalized_page", phase: "placed" },
  }, "the last record wins, a strict schema rejects extra keys, and an ignorable record without the flag is not a decision");
  assert.equal(Object.getPrototypeOf(view.decisions), Object.prototype, "a logged id never becomes the prototype");
});

test("act dismiss records the decision and view reads it back", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, "Ready." + cardBlock(card()));
  const { cards } = installed({ sessions: [session], live: [session] });
  cards.register({
    action: "create_personalized_page",
    verbs: {},
    dismissal: (proposal, payload) => ({ reason: "not-now", slot: proposal.details.slot, ...(payload ?? {}) }),
  });

  const result = await cards.act("s", "m1", "dismiss", { from: "test" });
  assert.deepEqual(result, {
    status: "settled",
    decision: { cardId: "m1", action: "create_personalized_page", phase: "dismissed", data: { reason: "not-now", slot: "sidebar-right", from: "test" } },
  });
  const written = eventsOf(session, DECISION_EVENT);
  assert.equal(written.length, 1, "one decision event reaches the Session log");
  assert.deepEqual(written[0].data, result.decision);
  assert.deepEqual((await cards.view("s")).decisions.m1, result.decision);

  const again = await cards.act("s", "m1", "dismiss");
  assert.deepEqual(again, result, "a dismissed card settles with the decision in effect");
  assert.equal(eventsOf(session, DECISION_EVENT).length, 1, "a second dismissal records nothing");
});

test("register rejects a duplicate and record rejects an unregistered action", async () => {
  const session = makeSession("s");
  const { cards } = installed({ sessions: [session], live: [session] });
  const dispose = cards.register({ action: "create_personalized_page", verbs: {} });
  assert.throws(() => cards.register({ action: "create_personalized_page", verbs: {} }), { code: "action-cards/duplicate-kind" });

  await assert.rejects(
    () => cards.record("s", { cardId: "m1", action: "enable_official_plugin", phase: "enabled" }),
    { code: "action-cards/unregistered-action" },
  );
  assert.equal(session.events.length, 0, "a refused record writes nothing");

  dispose();
  await cards.record("s", { cardId: "m1", action: "create_personalized_page", phase: "placed" });
  assert.equal(eventsOf(session, DECISION_EVENT).length, 1, "a kind that unregistered may still record its in-flight outcome");
});

test("record accepts the registered kind of a live Session only", async () => {
  const session = makeSession("s");
  const { cards } = installed({ sessions: [session], live: [session] });
  cards.register({ action: "create_personalized_page", verbs: {} });
  await cards.record("s", { cardId: "m1", action: "create_personalized_page", phase: "placed", data: { slot: "page" } });
  assert.deepEqual((await cards.view("s")).decisions.m1, {
    cardId: "m1", action: "create_personalized_page", phase: "placed", data: { slot: "page" },
  });

  const cold = makeSession("cold");
  answer(cold, "m1", 1, "Ready." + cardBlock(card()));
  const other = installed({ sessions: [cold] });
  other.cards.register({ action: "create_personalized_page", verbs: {} });
  await assert.rejects(
    () => other.cards.record("cold", { cardId: "m1", action: "create_personalized_page", phase: "placed" }),
    { code: "action-cards/not-live-root" },
  );
  assert.equal(cold.events.length, 1, "no decision is appended for a Session with no live root Agent");
});

test("act refuses instead of throwing for an unknown card or verb", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, "Ready." + cardBlock(card()));
  const { cards } = installed({ sessions: [session], live: [session] });
  cards.register({ action: "create_personalized_page", verbs: { place: {} } });

  assert.deepEqual(await cards.act("s", "nope", "dismiss"), { status: "refused", reason: "unknown" });
  assert.deepEqual(await cards.act("s", "m1", "travel"), { status: "refused", reason: "unavailable" });
  assert.deepEqual(await cards.act("s", "m1", "place"), { status: "refused", reason: "unavailable" }, "a declared verb without a handler cannot run");

  const cold = makeSession("cold");
  answer(cold, "m1", 1, "Ready." + cardBlock(card()));
  const other = installed({ sessions: [cold] });
  assert.deepEqual(await other.cards.act("cold", "m1", "dismiss"), { status: "refused", reason: "not-live-root" });
  assert.equal(cold.events.length, 1, "a refused action writes nothing");
});

test("act runs the kind's handler, its shared checks and its reconciliation", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, "Ready." + cardBlock(card()));
  const calls = [];
  let readOnly = false;
  const { cards } = installed({
    sessions: [session], live: [session],
    remoteAccess: { allows: ({ kind }) => kind !== "global" },
    sandboxPolicy: { resolve: () => ({ mode: readOnly ? "read-only" : "workspace-write" }) },
  });
  cards.register({
    action: "create_personalized_page",
    verbs: { place: { global: true, writes: true } },
    act: async (agent, proposal, verb, payload) => {
      calls.push({ agent: agent.id, cardId: proposal.cardId, verb, payload });
      return { status: "accepted" };
    },
  });

  assert.deepEqual(await cards.act("s", "m1", "place", { slot: "page" }), { status: "refused", reason: "access-denied" });
  assert.deepEqual(calls, [], "a global verb waits for global access");

  const local = makeSession("local");
  answer(local, "m1", 1, "Ready." + cardBlock(card()));
  const wide = installed({ sessions: [local], live: [local], sandboxPolicy: { resolve: () => ({ mode: "read-only" }) } });
  wide.cards.register({ action: "create_personalized_page", verbs: { place: { writes: true } }, act: async () => ({ status: "accepted" }) });
  assert.deepEqual(await wide.cards.act("local", "m1", "place"), { status: "refused", reason: "read-only" });

  const open = installed({ sessions: [local], live: [local] });
  const seen = [];
  open.cards.register({
    action: "create_personalized_page", verbs: { place: {} },
    reconcile: async (agent, proposal) => { seen.push(proposal.cardId); },
    act: async (agent, proposal, verb, payload) => ({ status: "accepted" }),
  });
  assert.deepEqual(await open.cards.act("local", "m1", "place", { slot: "page" }), { status: "accepted" });
  assert.deepEqual(seen, ["m1"], "reconciliation runs before the handler");

  const failing = installed({ sessions: [local], live: [local] });
  failing.cards.register({
    action: "create_personalized_page", verbs: { place: {} },
    reconcile: async () => { throw new Error("catalog down"); },
    act: async () => ({ status: "accepted" }),
  });
  assert.deepEqual(await failing.cards.act("local", "m1", "place"), { status: "refused", reason: "unavailable" });
});

test("a kind that keeps no state settles a decision recorded by its handler", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, "Ready." + cardBlock(card()));
  const { cards } = installed({ sessions: [session], live: [session] });
  cards.register({
    action: "create_personalized_page",
    verbs: { place: {} },
    openPhases: ["placed"],
    act: async (agent, proposal, verb, payload) => {
      await cards.record("s", { cardId: proposal.cardId, action: proposal.action, phase: "placed", data: { slot: payload.slot } });
      return { status: "settled", decision: (await cards.view("s")).decisions[proposal.cardId] };
    },
  });
  const result = await cards.act("s", "m1", "place", { slot: "page" });
  assert.equal(result.status, "settled");
  assert.deepEqual(result.decision, { cardId: "m1", action: "create_personalized_page", phase: "placed", data: { slot: "page" } });
  assert.deepEqual(await cards.act("s", "m1", "place", { slot: "page" }), result, "an open phase still offers the verb");
});

test("the decision layout follows the installed Session vocabulary", async () => {
  const recorded = [];
  const declared = makeSession("declared");
  answer(declared, "m1", 1, "Ready." + cardBlock(card()));
  const declaredRoot = host({ sessions: [declared], live: [declared] });
  const declaredCards = installNativeActionCards(declaredRoot, {
    sessionModule: { KNOWN_SESSION_EVENT_TYPES: new Set([DECISION_EVENT]), appendPluginRecord() { recorded.push("plugin-record"); } },
  });
  declaredCards.register({ action: "create_personalized_page", verbs: {} });
  await declaredCards.act("declared", "m1", "dismiss");
  assert.deepEqual(eventsOf(declared, DECISION_EVENT).map((event) => event.data.phase), ["dismissed"]);
  assert.deepEqual(recorded, [], "a runtime that declares the event writes the event");

  const legacy = makeSession("legacy");
  answer(legacy, "m1", 1, "Ready." + cardBlock(card()));
  const legacyRoot = host({ sessions: [legacy], live: [legacy] });
  const legacyCards = installNativeActionCards(legacyRoot, {
    sessionModule: {
      KNOWN_SESSION_EVENT_TYPES: new Set(["assistant/message"]),
      appendPluginRecord(session, type, data) {
        recorded.push(type);
        session.events.push({ type, seq: session.events.length, time: 1700000000000, ignorable: true, data: structuredClone(data) });
      },
    },
  });
  legacyCards.register({ action: "create_personalized_page", verbs: {} });
  await legacyCards.act("legacy", "m1", "dismiss");
  assert.deepEqual(recorded, [DECISION_RECORD], "a runtime without the event writes the ignorable official record");
  assert.equal(eventsOf(legacy, DECISION_EVENT).length, 0);
  assert.deepEqual((await legacyCards.view("legacy")).decisions.m1, {
    cardId: "m1", action: "create_personalized_page", phase: "dismissed",
  }, "the record folds back through the same view");
});

test("view reports an unreadable Session instead of an empty card list", async () => {
  const root = host({ sessions: [] });
  const cards = installNativeActionCards(root);
  await assert.rejects(() => cards.view("missing"), { code: "session/not-found" });

  const broken = installNativeActionCards({ sessionController: { async inspect() { return { meta: { id: "s" } }; } } });
  await assert.rejects(() => broken.view("s"), { code: "action-cards/unreadable" });
});

test("closing the service refuses actions and stops reads", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, "Ready." + cardBlock(card()));
  const { cards } = installed({ sessions: [session], live: [session] });
  cards.close();
  assert.deepEqual(await cards.act("s", "m1", "dismiss"), { status: "refused", reason: "closing" });
  await assert.rejects(() => cards.view("s"), { code: "action-cards/closing" });
});

test("describe reads the real catalog of a plugin card", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, "Ready." + cardBlock(pluginCard("dsh-tool-web-search")));
  answer(session, "m2", 2, "Ready." + cardBlock(card()));
  const bundles = [
    {
      name: "dsh-tool-web-search", official: true, optional: true, availability: "installation",
      enabled: false, installed: true, removable: false, rows: [], overrides: [],
      meta: { title: { en: "Web Search", zh: "网页搜索" }, description: "Search the web" },
      description: "Searches the web",
    },
    {
      name: "dsh-optional-bare", official: true, optional: true, availability: "profile",
      enabled: true, installed: true, removable: true, rows: [], overrides: [],
      description: "Untranslated description",
    },
    {
      name: "dsh-not-optional", official: true, optional: false, availability: "installation",
      enabled: false, installed: true, removable: false, rows: [], overrides: [],
    },
    {
      name: "dsh-missing", official: true, optional: true, availability: "missing",
      enabled: false, installed: false, removable: false, rows: [], overrides: [],
    },
  ];
  const root = host({ sessions: [session], live: [session], bundles });
  const cards = installNativeActionCards(root);
  const recommendations = installNativePluginRecommendations(root, cards);

  assert.deepEqual(await recommendations.describe("s", "m1"), {
    status: "available",
    title: { en: "Web Search", zh: "网页搜索" },
    description: "Search the web",
    enabled: false,
  });
  assert.deepEqual(await recommendations.describe("s", "nope"), { status: "refused", reason: "unknown" });
  assert.deepEqual(await recommendations.describe("s", "m2"), { status: "refused", reason: "unknown" }, "a card of another kind names no plugin");
});

test("describe refuses an ineligible or unknown bundle and a subagent Session", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, "Ready." + cardBlock(pluginCard("dsh-not-optional")));
  answer(session, "m2", 2, "Ready." + cardBlock(pluginCard("dsh-missing")));
  answer(session, "m3", 3, "Ready." + cardBlock(pluginCard("dsh-absent")));
  answer(session, "m4", 4, "Ready." + cardBlock(pluginCard("dsh-optional-bare")));
  const bundles = [
    { name: "dsh-not-optional", official: true, optional: false, availability: "installation", enabled: false, installed: true, removable: false, rows: [], overrides: [] },
    { name: "dsh-missing", official: true, optional: true, availability: "missing", enabled: false, installed: false, removable: false, rows: [], overrides: [] },
    {
      name: "dsh-optional-bare", official: true, optional: true, availability: "profile",
      enabled: true, installed: true, removable: true, rows: [], overrides: [], description: "Untranslated description",
    },
  ];
  const root = host({ sessions: [session], live: [session], bundles });
  const recommendations = installNativePluginRecommendations(root, installNativeActionCards(root));

  assert.deepEqual(await recommendations.describe("s", "m1"), { status: "refused", reason: "unavailable" });
  assert.deepEqual(await recommendations.describe("s", "m2"), { status: "refused", reason: "unavailable" });
  assert.deepEqual(await recommendations.describe("s", "m3"), { status: "refused", reason: "unavailable" });
  assert.deepEqual(await recommendations.describe("s", "m4"), {
    status: "available", title: "dsh-optional-bare", description: "Untranslated description", enabled: true,
  }, "a bundle without meta falls back to its package name and manifest description");

  const child = makeSession("child", { origin: "subagent" });
  answer(child, "m1", 1, "Ready." + cardBlock(pluginCard("dsh-optional-bare")));
  const childRoot = host({ sessions: [child], bundles });
  const childRecommendations = installNativePluginRecommendations(childRoot, installNativeActionCards(childRoot));
  assert.deepEqual(await childRecommendations.describe("child", "m1"), { status: "refused", reason: "not-live-root" });
});

test("describe reports an unreadable catalog instead of an empty result", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, "Ready." + cardBlock(pluginCard("dsh-tool-web-search")));
  const root = host({ sessions: [session] });
  root.pluginManager.listBundles = async () => { throw new Error("catalog down"); };
  const recommendations = installNativePluginRecommendations(root, installNativeActionCards(root));
  await assert.rejects(() => recommendations.describe("s", "m1"), /catalog down/);
});

test("recorded decisions produce status notices with proposal titles and selected fields", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, "Ready." + cardBlock(card({ title: "  First page  " })));
  answer(session, "m2", 2, "Another." + cardBlock(card({ title: "Second page" })));
  const root = host({ sessions: [session], live: [session] });
  // This fixture supplies createUserMessage; it does not run the SDK agent loop or a model request.
  const cards = installNativeActionCards(root, { userMessage: (message) => message });
  cards.register({
    action: "create_personalized_page", verbs: {}, openPhases: [],
    statusGuidance: ["Prefer the page the card created."], statusFields: ["slot"],
  });
  await cards.record("s", { cardId: "m1", action: "create_personalized_page", phase: "placed", data: { slot: "page", private: "omit first" } });
  await cards.record("s", { cardId: "m2", action: "create_personalized_page", phase: "removed", data: { slot: "sidebar", private: "omit second" } });
  await cards.record("s", { cardId: "unproposed", action: "create_personalized_page", phase: "failed", data: { slot: "detached", private: "omit orphan" } });

  const listener = root.listeners.get("agent/pre-step");
  assert.equal(typeof listener, "function", "no agent/pre-step listener was registered");
  const next = async () => ({ kind: "continue", messages: [] });
  const result = await listener({ agent: { session } }, next);
  assert.equal(result.messages.length, 1, "the decisions were not reported");
  const notice = result.messages[0];
  assert.equal(notice.source.kind, "action-cards");
  assert.equal(notice.source.through, session.events.at(-1).seq, "the notice must acknowledge the latest decision's seq");
  const updates = JSON.parse(notice.content[0].text.split("\n").at(-1));
  assert.deepEqual(updates, [
    { action: "create_personalized_page", title: "First page", phase: "placed", data: { slot: "page" } },
    { action: "create_personalized_page", title: "Second page", phase: "removed", data: { slot: "sidebar" } },
    { action: "create_personalized_page", phase: "failed", data: { slot: "detached" } },
  ], "receipts use proposal titles and the kind's statusFields; no proposal means no title");
  assert.match(notice.content[0].text, /Prefer the page the card created\./);

  const unlogged = await listener({ agent: { session } }, next);
  assert.deepEqual(unlogged.messages, result.messages, "building a notice without logging it must leave every decision pending");

  // The real agent loop logs the notice; only this durable through value acknowledges it.
  session.append("user/message", {
    id: "notice-1", role: "user", source: notice.source, content: notice.content,
  });
  const again = await listener({ agent: { session } }, next);
  assert.equal(again.messages.length, 0, "the notice repeated after its acknowledgement was logged");
});

test("status notices preserve all data without statusFields and none for an explicit empty list", async () => {
  const data = { slot: "page", detail: { label: "Created page", count: 2 } };
  for (const policy of [
    { label: "explicit empty list", statusFields: [], expected: {} },
    { label: "omitted statusFields", expected: data },
  ]) {
    const session = makeSession("s");
    answer(session, "m1", 1, "Ready." + cardBlock(card({ title: "Field policy" })));
    const root = host({ sessions: [session], live: [session] });
    const cards = installNativeActionCards(root, { userMessage: (message) => message });
    cards.register({
      action: "create_personalized_page", verbs: {}, openPhases: [],
      ...(Object.hasOwn(policy, "statusFields") ? { statusFields: policy.statusFields } : {}),
    });
    await cards.record("s", { cardId: "m1", action: "create_personalized_page", phase: "placed", data });
    const result = await root.listeners.get("agent/pre-step")({ agent: { session } }, async () => ({ kind: "continue", messages: [] }));
    assert.equal(result.messages.length, 1);
    assert.deepEqual(JSON.parse(result.messages[0].content[0].text.split("\n").at(-1)), [
      { action: "create_personalized_page", title: "Field policy", phase: "placed", data: policy.expected },
    ], policy.label);
    cards.close();
  }
});

test("partial acknowledgements retain newer updates and replay deduplicates logged notices", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, "Ready." + cardBlock(card({ title: "First page" })));
  answer(session, "m2", 2, "Another." + cardBlock(card({ title: "Second page" })));
  const root = host({ sessions: [session], live: [session] });
  const cards = installNativeActionCards(root, { userMessage: (message) => message });
  cards.register({ action: "create_personalized_page", verbs: {}, openPhases: [], statusFields: ["slot"] });
  const listener = root.listeners.get("agent/pre-step");
  const next = async () => ({ kind: "continue", messages: [] });

  await cards.record("s", { cardId: "m1", action: "create_personalized_page", phase: "placed", data: { slot: "page" } });
  const first = await listener({ agent: { session } }, next);
  assert.equal(first.messages.length, 1);
  assert.deepEqual(JSON.parse(first.messages[0].content[0].text.split("\n").at(-1)), [
    { action: "create_personalized_page", title: "First page", phase: "placed", data: { slot: "page" } },
  ]);

  await cards.record("s", { cardId: "m2", action: "create_personalized_page", phase: "removed", data: { slot: "sidebar" } });
  await cards.record("s", { cardId: "m1", action: "create_personalized_page", phase: "renamed", data: { slot: "updated" } });
  session.append("user/message", { id: "notice-1", role: "user", source: first.messages[0].source, content: first.messages[0].content });
  const second = await listener({ agent: { session } }, next);
  assert.equal(second.messages.length, 1, "an older acknowledgement cleared a newer decision");
  assert.ok(second.messages[0].source.through > first.messages[0].source.through);
  const expected = [
    { action: "create_personalized_page", title: "First page", phase: "renamed", data: { slot: "updated" } },
    { action: "create_personalized_page", title: "Second page", phase: "removed", data: { slot: "sidebar" } },
  ];
  assert.deepEqual(JSON.parse(second.messages[0].content[0].text.split("\n").at(-1)), expected,
    "a partial ACK must preserve the new card and the same card's latest phase/data");
  cards.close();

  const replayed = makeSession("s");
  replayed.events.push(...structuredClone(session.events));
  const replayRoot = host({ sessions: [replayed], live: [replayed] });
  const replayCards = installNativeActionCards(replayRoot, { userMessage: (message) => message });
  const replayListener = replayRoot.listeners.get("agent/pre-step");
  const pending = await replayListener({ agent: { session: replayed } }, next);
  assert.deepEqual(pending.messages, second.messages, "service reconstruction must recover unacknowledged updates from the log");
  replayed.append("user/message", { id: "notice-2", role: "user", source: pending.messages[0].source, content: pending.messages[0].content });
  replayCards.close();

  const acknowledgedRoot = host({ sessions: [replayed], live: [replayed] });
  installNativeActionCards(acknowledgedRoot, { userMessage: (message) => message });
  const acknowledged = await acknowledgedRoot.listeners.get("agent/pre-step")({ agent: { session: replayed } }, next);
  assert.equal(acknowledged.messages.length, 0, "rebuilding the service replayed decisions whose notice was already logged");
});

test("a rejected pre-step carries no status notice", async () => {
  const session = makeSession("s");
  answer(session, "m1", 1, "Ready." + cardBlock(card()));
  const root = host({ sessions: [session], live: [session] });
  const cards = installNativeActionCards(root, { userMessage: (message) => message });
  cards.register({ action: "create_personalized_page", verbs: {}, openPhases: [] });
  await cards.record("s", { cardId: "m1", action: "create_personalized_page", phase: "dismissed" });
  const listener = root.listeners.get("agent/pre-step");
  const rejected = await listener({ agent: { session } }, async () => ({ kind: "reject" }));
  assert.deepEqual(rejected, { kind: "reject" });
});
