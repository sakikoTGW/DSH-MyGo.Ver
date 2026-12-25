/**
 * Host-owned implementations of the official action-card and plugin-recommendation
 * services.
 *
 * The installed runtime (0.2.1-rc.5) ships neither @deepseek-ai/dsh-action-cards nor
 * @deepseek-ai/dsh-plugin-recommendations, and no Host service folds their state, so
 * this adapter owns the same contract from the official sources
 * (packages/interaction/action-cards/src/{index,projection,fence,types}.ts and
 * packages/extensions/plugin-recommendations/src/index.ts) on the two services the
 * runtime does provide: the Session log (sessionController.inspect, or its
 * 0.2.2 equivalent in native_compat.mjs) and pluginManager.listBundles for the
 * catalog.
 *
 * Decisions are durable Session log records. A runtime whose Session knows the
 * action-cards/decision event receives that event; 0.2.1's vocabulary does not
 * declare it, and its persistence layer refuses to reload a log holding an unknown
 * required event (@deepseek-ai/dsh-session-persistence throws when a type is outside
 * KNOWN_SESSION_EVENT_TYPES and not marked ignorable). The same payload is therefore
 * written as the ignorable plugin:action-cards/decision plugin record, which the
 * official projection already folds in its default branch (projection.ts:122-126).
 * Both layouts read back through the same fold below.
 */
import { officialModule } from "./native_profile.mjs";

/** Language of a block that offers a card (fence.ts:5). */
const ACTION_CARD_FENCE = "action-card";
/** Decision event a runtime with the action-cards package declares (types.ts:68-73). */
const DECISION_EVENT = "action-cards/decision";
/** Decision record the official projection also folds, without that package (projection.ts:125). */
const DECISION_RECORD = "plugin:action-cards/decision";
/** Status notice the next model request carries after a card decision (index.ts:37-39,174-193). */
const STATUS_PREAMBLE = "Latest status of action cards from user actions and background work. " +
  "These are status facts, not a request to start or retry work. Use these receipts instead of the earlier proposal when describing progress.";
const STATUS_CLOSING = "Continue with the user’s current request.";
/** The one verb every card offers; the shared service records it (index.ts:35). */
const DISMISS = "dismiss";
/** Card action the plugin-recommendations package registers (plugin-recommendations/index.ts:25). */
const OFFICIAL_PLUGIN_ACTION = "enable_official_plugin";
/** The fence character, escaped so this module reads the same two markers the official regex names. */
const BACKTICK = "\x60";

/** Up to three spaces, optionally the marker of the list item the fence starts, then the fence and its info string (fence.ts:8). */
const OPENING = /^( {0,3})((?:[-+*]|\d{1,9}[.)]) {1,4})?(\x60{3,}|~{3,})(.*)$/u;

function coded(code, message) {
  return Object.assign(new Error(message), { code });
}

function badRequest(message) {
  return coded("action-cards/bad-request", message);
}

/** Own entries only: browser-supplied ids such as toString never reach inherited object members (index.ts:131-133). */
function ownEntry(record, key) {
  return record !== undefined && key !== undefined && Object.hasOwn(record, key) ? record[key] : undefined;
}

/** A JSON object: what every kind-defined field set must be (projection.ts:11). */
function isJsonRecord(value) {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function refused(reason) {
  return { status: "refused", reason };
}

/** One own data entry: a logged id such as __proto__ must not reach the object's prototype. */
function setEntry(record, key, value) {
  Object.defineProperty(record, key, { value, enumerable: true, configurable: true, writable: true });
}

/** Lowercased leading letters, digits, underscore and hyphen of an info string's first word (fence.ts:18-20). */
function languageOf(info) {
  return info.trim().replace(/[^\w-][\s\S]*$/u, "").toLowerCase();
}

/** The fence a line opens, or undefined when the line opens none (fence.ts:23-39). */
function openedFence(line) {
  const opening = OPENING.exec(line);
  if (opening === null) return undefined;
  const indent = String(opening[1]);
  const item = opening[2];
  const marker = String(opening[3]);
  const info = String(opening[4]);
  if (marker.startsWith(BACKTICK) && info.includes(BACKTICK)) return undefined;
  // In a list item, content lines and the closing line are indented from the item's content column.
  const width = indent.length + (item === undefined ? 0 : item.length);
  const closingIndent = (item === undefined ? 0 : width) + 3;
  return {
    closing: new RegExp("^ {0," + closingIndent + "}" + marker.charAt(0) + "{" + marker.length + ",}[ \\t]*$", "u"),
    outdent: new RegExp("^ {0," + width + "}", "u"),
    content: languageOf(info) === ACTION_CARD_FENCE ? [] : undefined,
  };
}

/**
 * Contents of the fenced code blocks whose language is action-card, in text order
 * (fence.ts:51-66). A fence closes at a line of the same character at least as long,
 * indented at most three spaces past its own column; an unclosed fence runs to the
 * end of the text, which is why a truncated answer still yields its block and a
 * block whose JSON is cut short then creates no card.
 * @param text - one text block of an assistant message.
 * @returns the blocks' contents.
 */
export function actionCardFences(text) {
  const found = [];
  let fence;
  for (const line of String(text).split(/\r?\n/u)) {
    if (fence === undefined) {
      fence = openedFence(line);
    } else if (fence.closing.test(line)) {
      if (fence.content !== undefined) found.push(fence.content.join("\n"));
      fence = undefined;
    } else {
      fence.content?.push(line.replace(fence.outdent, ""));
    }
  }
  if (fence?.content !== undefined) found.push(fence.content.join("\n"));
  return found;
}

/**
 * Fields of the first valid action-card block in an answer's text blocks; reasoning
 * is not read (projection.ts:14-19, :74-83). A blank title or brief and a details
 * value that is not a JSON object create no card, and unknown fields are dropped.
 * @param message - the logged assistant message.
 * @returns the card fields, or undefined when the answer offers no card.
 */
function cardFieldsOf(message) {
  if (!Array.isArray(message?.content)) return undefined;
  for (const block of message.content) {
    if (block?.type !== "text" || typeof block.text !== "string") continue;
    for (const fence of actionCardFences(block.text)) {
      let parsed;
      try { parsed = JSON.parse(fence); }
      catch { continue; } // Malformed model JSON creates no card.
      if (!isJsonRecord(parsed)) continue;
      if (typeof parsed.action !== "string" || parsed.action.length === 0) continue;
      if (typeof parsed.title !== "string" || parsed.title.trim().length === 0) continue;
      if (typeof parsed.brief !== "string" || parsed.brief.trim().length === 0) continue;
      if (!isJsonRecord(parsed.details)) continue;
      return { action: parsed.action, title: parsed.title.trim(), brief: parsed.brief.trim(), details: parsed.details };
    }
  }
  return undefined;
}

const DECISION_KEYS = new Set(["cardId", "action", "phase", "data"]);

/**
 * One recorded decision, or undefined when the payload does not match the strict
 * decision schema (projection.ts:33-38). A malformed or newer payload is skipped
 * rather than thrown, because it must not fail every later read of the Session.
 * @param value - the logged decision payload.
 */
function decisionOf(value) {
  if (!isJsonRecord(value)) return undefined;
  for (const key of Object.keys(value)) if (!DECISION_KEYS.has(key)) return undefined;
  for (const key of ["cardId", "action", "phase"]) {
    if (typeof value[key] !== "string" || value[key].length === 0) return undefined;
  }
  if (value.data !== undefined && !isJsonRecord(value.data)) return undefined;
  return value.data === undefined
    ? { cardId: value.cardId, action: value.action, phase: value.phase }
    : { cardId: value.cardId, action: value.action, phase: value.phase, data: value.data };
}

/**
 * Full-Session fold (projection.ts:98-129): the first valid action-card block in a
 * turn's answer text becomes the card, named by the id of its assistant message;
 * later blocks of that turn create no card. Interrupted answers, subagent Sessions
 * and events a forked Session inherited create no proposals. The latest decision of
 * one card replaces earlier ones.
 * @param events - the Session's logged events, in seq order.
 * @param inheritedEventCount - fork-inherited prefix length.
 * @param offers - false in a subagent Session.
 */
function foldActionCards(events, inheritedEventCount, offers) {
  const proposals = {};
  const decisions = {};
  // Decisions not yet reported to the model, by card id, with the seq of their
  // record (projection.ts:53-54). The status notice's `through` clears them
  // when the Session is folded again (projection.ts:106-109).
  const pendingStatus = {};
  let admittedTurn = null;
  for (const event of events) {
    if (event === null || typeof event !== "object") continue;
    if (Number.isSafeInteger(event.seq) && event.seq < inheritedEventCount) continue;
    if (event.type === "assistant/message") {
      const data = event.data;
      const turn = data?.turn;
      if (!offers || data?.interrupted === true || admittedTurn === turn) continue;
      if (!Number.isSafeInteger(turn) || turn < 0) continue;
      const fields = cardFieldsOf(data?.message);
      if (fields === undefined) continue;
      const cardId = data.message.id;
      if (typeof cardId !== "string" || cardId.length === 0) continue;
      setEntry(proposals, cardId, { cardId, turn, ...fields });
      admittedTurn = turn;
    } else if (event.type === DECISION_EVENT) {
      const decision = decisionOf(event.data);
      if (decision !== undefined) {
        setEntry(decisions, decision.cardId, decision);
        if (Number.isSafeInteger(event.seq)) pendingStatus[decision.cardId] = event.seq;
      }
    } else if (event.type === DECISION_RECORD && event.ignorable === true) {
      const decision = decisionOf(event.data);
      if (decision !== undefined) {
        setEntry(decisions, decision.cardId, decision);
        if (Number.isSafeInteger(event.seq)) pendingStatus[decision.cardId] = event.seq;
      }
    } else if (event.type === "user/message" && event.data?.source?.kind === "action-cards") {
      // The notice the last pre-step wrote acknowledges every decision up to
      // its through (projection.ts:106-109).
      const through = event.data.source.through;
      if (Number.isSafeInteger(through)) {
        for (const [cardId, seq] of Object.entries(pendingStatus)) {
          if (!(seq > through)) delete pendingStatus[cardId];
        }
      }
    }
  }
  return { proposals, decisions, pendingStatus };
}

/**
 * The durable decision log. The installed runtime's own @deepseek-ai/dsh-session
 * decides the record layout: the declared event when its vocabulary has one, else
 * the ignorable plugin record the same Session can reload and the official
 * projection already reads.
 * @param options - injected sessionModule, or empty to load the installed module.
 */
function decisionLog(options) {
  let loading;
  const load = () => {
    if (options.sessionModule !== undefined) return Promise.resolve(options.sessionModule);
    loading ??= (async () => {
      const runtimeRoot = process.env.DSH_RUNTIME_ROOT;
      if (typeof runtimeRoot !== "string" || runtimeRoot.length === 0) return undefined;
      return import(officialModule(runtimeRoot, "dsh-session"));
    })();
    return loading;
  };
  return async function append(session, decision) {
    const module = await load();
    if (module === undefined || module.KNOWN_SESSION_EVENT_TYPES?.has?.(DECISION_EVENT) === true) {
      session.append(DECISION_EVENT, decision);
      return;
    }
    if (typeof module.appendPluginRecord !== "function") {
      throw coded("action-cards/unavailable", "the installed @deepseek-ai/dsh-session cannot record action-card decisions");
    }
    module.appendPluginRecord(session, DECISION_RECORD, decision);
  };
}

/** One registered kind with its policy fields normalized (index.ts:116-128). */
function registeredKind(kind) {
  if (!isJsonRecord(kind)) throw badRequest("actionCards.register requires a kind object");
  if (typeof kind.action !== "string" || kind.action.length === 0) throw badRequest("an action kind requires a non-empty action");
  const verbs = kind.verbs ?? {};
  if (!isJsonRecord(verbs)) throw badRequest('action kind "' + kind.action + '" verbs must be an object');
  const policies = {};
  for (const [verb, policy] of Object.entries(verbs)) {
    if (!isJsonRecord(policy)) throw badRequest('action kind "' + kind.action + '" verb "' + verb + '" must be an object');
    policies[verb] = { ...(policy.global === true ? { global: true } : {}), ...(policy.writes === true ? { writes: true } : {}) };
  }
  const openPhases = kind.openPhases ?? [];
  if (!Array.isArray(openPhases) || openPhases.some((phase) => typeof phase !== "string" || phase.length === 0)) {
    throw badRequest('action kind "' + kind.action + '" openPhases must be recorded phase names');
  }
  for (const handler of ["dismissal", "reconcile", "act"]) {
    if (kind[handler] !== undefined && typeof kind[handler] !== "function") {
      throw badRequest('action kind "' + kind.action + '" ' + handler + " must be a function");
    }
  }
  // statusGuidance and statusFields feed the model-facing status notice the
  // agent/pre-step listener sends (index.ts:181-188).
  const statusGuidance = kind.statusGuidance ?? [];
  const statusFields = kind.statusFields ?? [];
  for (const list of [statusGuidance, statusFields]) {
    if (!Array.isArray(list) || list.some((entry) => typeof entry !== "string" || entry.length === 0)) {
      throw badRequest('action kind "' + kind.action + '" statusGuidance/statusFields must be strings');
    }
  }
  return {
    action: kind.action, verbs: policies, openPhases: [...openPhases],
    statusGuidance: [...statusGuidance], statusFields: kind.statusFields === undefined ? undefined : [...statusFields],
    dismissal: kind.dismissal, reconcile: kind.reconcile, act: kind.act,
  };
}

/**
 * Install the native actionCards Host service.
 * @param root - the booted Host Context (agents, optionally remoteAccess and
 *   sandboxPolicy, and sessionController.inspect when no inspector is passed).
 * @param options - inspect, the Session reader from native_compat.mjs (0.2.2
 *   removed sessionController.inspect); sessionModule, the runtime's
 *   @deepseek-ai/dsh-session, else the installed copy is loaded from
 *   DSH_RUNTIME_ROOT on the first decision.
 * @returns the service: register, record, view, act and close.
 */
export function installNativeActionCards(root, options = {}) {
  const controller = root?.sessionController;
  const inspect = options.inspect ?? (typeof controller?.inspect === "function" ? (sessionId) => controller.inspect(sessionId) : undefined);
  if (typeof inspect !== "function") {
    throw new TypeError("actionCards requires a Session inspector or a Host root with sessionController.inspect");
  }
  const append = decisionLog(options);
  const kinds = new Map();
  let statusDisposer;
  /** Loads the runtime's createUserMessage for the status notice, once. */
  let userMessage;
  const userMessageFactory = async () => {
    if (options.userMessage !== undefined) return options.userMessage;
    if (userMessage !== undefined) return userMessage;
    const runtimeRoot = process.env.DSH_RUNTIME_ROOT;
    if (typeof runtimeRoot !== "string" || runtimeRoot.length === 0) return undefined;
    try {
      const module = await import(officialModule(runtimeRoot, "dsh-llm"));
      userMessage = typeof module.createUserMessage === "function" ? module.createUserMessage : undefined;
    } catch {
      userMessage = undefined;
    }
    return userMessage;
  };
  /**
   * The status notice for one Session's unreported decisions, or undefined when
   * there are none or the runtime cannot build a user message. The pending set
   * comes from the folded log, so a restart replays exactly the decisions the
   * last notice did not acknowledge (projection.ts:53-54,106-109, index.ts:174-193).
   * @param sessionId - Session whose cards changed.
   */
  const statusNotice = async (sessionId) => {
    if (typeof sessionId !== "string" || sessionId.length === 0) return undefined;
    let view;
    try {
      view = await readView(sessionId);
    } catch {
      return undefined;
    }
    const entries = Object.entries(view.pendingStatus ?? {});
    if (entries.length === 0) return undefined;
    const create = await userMessageFactory();
    if (typeof create !== "function") return undefined;
    const through = Math.max(...entries.map(([, seq]) => seq));
    const updates = entries.map(([cardId]) => {
      const decision = view.decisions[cardId];
      const fields = kinds.get(decision.action)?.statusFields;
      const data = decision.data === undefined || fields === undefined
        ? decision.data
        : Object.fromEntries(Object.entries(decision.data).filter(([key]) => fields.includes(key)));
      return {
        action: decision.action,
        title: ownEntry(view.proposals, cardId)?.title,
        phase: decision.phase,
        ...(data === undefined ? {} : { data }),
      };
    });
    const guidance = [...new Set(entries.flatMap(([cardId]) => kinds.get(view.decisions[cardId].action)?.statusGuidance ?? []))];
    return create({
      source: { kind: "action-cards", through, form: "notice", summary: "Action card status updated" },
      content: [{ type: "text", text: [STATUS_PREAMBLE, ...guidance, STATUS_CLOSING].join(" ") + "\n" + JSON.stringify(updates) }],
    });
  };
  /** Actions whose kind unregistered: their in-flight work may still record its outcome (index.ts:147-151). */
  const retired = new Set();
  /** Concurrent actions on one card share one operation (index.ts:299-307). */
  const operations = new Map();
  let closing = false;

  const assertOpen = () => {
    if (closing) throw coded("action-cards/closing", "The action card service is closing");
  };
  /** A live root: this registry holds the Agent and the Session is not a subagent child (index.ts:167-169). */
  const isLiveRoot = (agent) => agent !== undefined && root.agents?.get?.(agent.id) === agent &&
    agent.session?.header?.origin !== "subagent";
  const liveAgent = (sessionId) => {
    const agent = root.agents?.get?.(sessionId);
    return isLiveRoot(agent) ? agent : undefined;
  };
  const globalAccess = () => {
    const access = root.get?.("remoteAccess");
    return !access || access.allows({ kind: "global" }) !== false;
  };
  const readOnly = (agent) => {
    const policy = root.get?.("sandboxPolicy");
    return policy !== undefined && policy.resolve({ session: agent.session })?.mode === "read-only";
  };
  const readView = async (sessionId) => {
    const inspection = await inspect(sessionId);
    if (inspection === null || typeof inspection !== "object") {
      throw coded("action-cards/unreadable", 'session "' + sessionId + '" did not return an inspection');
    }
    if (!Array.isArray(inspection.events)) {
      throw coded("action-cards/unreadable", 'session "' + sessionId + '" has no readable event log');
    }
    const inherited = Number.isSafeInteger(inspection.inheritedEventCount) ? inspection.inheritedEventCount : 0;
    return foldActionCards(inspection.events, inherited, inspection.meta?.origin !== "subagent");
  };

  /** Await the kind's reconciliation; a kind that cannot read its outside state refuses the action (index.ts:313-323). */
  const reconciled = async (agent, kind, proposal, verb) => {
    if (kind.reconcile === undefined) return undefined;
    try {
      await kind.reconcile(agent, proposal);
    } catch (error) {
      root.logger?.warn?.("action-cards: cannot reconcile card " + proposal.cardId + " before " + verb + ": " + String(error));
      return refused("unavailable");
    }
    return isLiveRoot(agent) ? undefined : refused("not-live-root");
  };

  const dismiss = async (agent, kind, proposal, payload) => {
    const refusal = kind === undefined ? undefined : await reconciled(agent, kind, proposal, DISMISS);
    if (refusal !== undefined) return refusal;
    const view = await readView(agent.session.id);
    const decision = ownEntry(view.decisions, proposal.cardId);
    // Without its kind no recorded phase is known to be open, and the kind may return to act on it.
    if (decision !== undefined && (decision.phase === "dismissed" || kind?.openPhases.includes(decision.phase) !== true)) {
      return { status: "settled", decision };
    }
    const data = kind?.dismissal?.(proposal, payload);
    const dismissed = data === undefined
      ? { cardId: proposal.cardId, action: proposal.action, phase: "dismissed" }
      : { cardId: proposal.cardId, action: proposal.action, phase: "dismissed", data };
    await append(agent.session, dismissed);
    return { status: "settled", decision: dismissed };
  };

  const perform = async (agent, kind, proposal, verb, policy, payload) => {
    const refusal = await reconciled(agent, kind, proposal, verb);
    if (refusal !== undefined) return refusal;
    const view = await readView(agent.session.id);
    const decision = ownEntry(view.decisions, proposal.cardId);
    if (decision?.phase === "dismissed") return { status: "settled", decision };
    if (policy.writes === true && readOnly(agent)) return refused("read-only");
    // A kind that declares a verb without its handler cannot perform it.
    if (typeof kind.act !== "function") return refused("unavailable");
    return await kind.act(agent, proposal, verb, payload);
  };

  const coalesce = (agent, cardId, run) => {
    const key = JSON.stringify([agent.id, cardId]);
    const existing = operations.get(key);
    if (existing !== undefined) return existing;
    const operation = run().finally(() => { operations.delete(key); });
    operations.set(key, operation);
    return operation;
  };

  // The next model request reports what the user did: a source.kind=action-cards
  // notice appended to the pre-step messages (index.ts:174-193).
  if (typeof root.on === "function") {
    const listener = async ({ agent, signal }, next) => {
      const decision = await next();
      if (decision === undefined || decision === null || decision.kind === "reject" || signal?.aborted) return decision;
      const notice = await statusNotice(agent?.session?.id);
      if (notice === undefined) return decision;
      return { ...decision, messages: [...(decision.messages ?? []), notice] };
    };
    const disposer = root.on("agent/pre-step", listener, { prepend: true });
    if (typeof disposer === "function") statusDisposer = disposer;
  }

  return {
    /**
     * Register one action kind for the caller's lifetime (index.ts:220-251).
     * @param kind - { action, verbs, openPhases?, dismissal?, reconcile?, act? }.
     * @returns the disposer that unregisters the kind.
     * @throws when the action is not a name, or another kind already registered it.
     */
    register(kind) {
      assertOpen();
      const entry = registeredKind(kind);
      if (kinds.has(entry.action)) throw coded("action-cards/duplicate-kind", 'action-cards: action "' + entry.action + '" is already registered');
      kinds.set(entry.action, entry);
      let disposed = false;
      return () => {
        if (disposed) return;
        disposed = true;
        if (kinds.get(entry.action) === entry) kinds.delete(entry.action);
        retired.add(entry.action);
      };
    },
    /**
     * Record a card decision in the Session log; the next model request reports it
     * (index.ts:253-264).
     * @param sessionId - Session that owns the card.
     * @param decision - { cardId, action, phase, data? }.
     * @throws when the action was never registered, the Session has no live root
     *   Agent, or the decision cannot be logged.
     */
    async record(sessionId, decision) {
      assertOpen();
      if (typeof sessionId !== "string" || sessionId.length === 0) throw badRequest("actionCards.record requires a Session id");
      const parsed = decisionOf(decision);
      if (parsed === undefined) throw badRequest("actionCards.record requires { cardId, action, phase, data? }");
      if (!kinds.has(parsed.action) && !retired.has(parsed.action)) {
        throw coded("action-cards/unregistered-action", 'action-cards: cannot record a decision for unregistered action "' + parsed.action + '"');
      }
      // Recording never resumes an Agent: only a Session this Host serves can log a decision.
      const agent = liveAgent(sessionId);
      if (agent === undefined) throw coded("action-cards/not-live-root", 'session "' + sessionId + '" has no live root Agent');
      await append(agent.session, parsed);
    },
    /**
     * Read the cards of one Session (index.ts:266-274).
     * @param sessionId - Session identity; a cold Session is read without activating it.
     * @returns { proposals, decisions } by card id.
     */
    async view(sessionId) {
      assertOpen();
      if (typeof sessionId !== "string" || sessionId.length === 0) throw badRequest("actionCards.view requires a Session id");
      const folded = await readView(sessionId);
      // The wire view carries only the two records (projection.ts:40-43); the
      // pending set is the Host's own pre-step state.
      return { proposals: folded.proposals, decisions: folded.decisions };
    },
    /**
     * Apply a user action to a logged card (index.ts:285-297). Shared checks run first,
     * the kind reconciles the card, dismiss is recorded here and every other verb goes
     * to the card's kind.
     * @param sessionId - Session whose live root owns the card.
     * @param cardId - the card's id in that Session's view.
     * @param verb - dismiss or one of the kind's verbs.
     * @param payload - kind-defined fields.
     * @returns acceptance, the decision in effect, or a refusal.
     */
    async act(sessionId, cardId, verb, payload) {
      if (closing) return refused("closing");
      if (typeof sessionId !== "string" || sessionId.length === 0 || typeof verb !== "string" || verb.length === 0) {
        throw badRequest("actionCards.act requires a Session id and a verb");
      }
      const agent = liveAgent(sessionId);
      if (agent === undefined) return refused("not-live-root");
      const view = await readView(sessionId);
      const proposal = ownEntry(view.proposals, cardId);
      if (proposal === undefined) return refused("unknown");
      const kind = kinds.get(proposal.action);
      if (verb === DISMISS) return coalesce(agent, cardId, () => dismiss(agent, kind, proposal, payload));
      const policy = kind === undefined ? undefined : ownEntry(kind.verbs, verb);
      if (kind === undefined || policy === undefined) return refused("unavailable");
      if (policy.global === true && !globalAccess()) return refused("access-denied");
      return coalesce(agent, cardId, () => perform(agent, kind, proposal, verb, policy, payload));
    },
    /** Stop accepting actions; work already in flight settles on its own. */
    close() {
      if (closing) return;
      closing = true;
      kinds.clear();
      operations.clear();
      if (typeof statusDisposer === "function") statusDisposer();
    },
  };
}

/** Official shipped plugins only; no arbitrary install target is accepted (plugin-recommendations/skill.ts:12-15). */
function eligible(bundle) {
  return bundle?.official === true && bundle?.optional === true && bundle?.availability !== "missing" &&
    bundle?.readOnlyReason === undefined && bundle?.error === undefined;
}

/** Details a plugin card names: one package name (plugin-recommendations/types.ts:6-9). */
function pluginDetailsOf(value) {
  if (!isJsonRecord(value)) return undefined;
  const name = value.name;
  return typeof name === "string" && name.trim().length > 0 ? { name: name.trim() } : undefined;
}

/**
 * Install the native pluginRecommendations Host service.
 * @param root - the booted Host Context (pluginManager.listBundles, optionally agents).
 * @param actionCards - the service from installNativeActionCards.
 * @returns the service: describe and close.
 */
export function installNativePluginRecommendations(root, actionCards) {
  if (typeof root?.pluginManager?.listBundles !== "function") {
    throw new TypeError("pluginRecommendations requires a Host root with pluginManager.listBundles");
  }
  if (typeof actionCards?.view !== "function") {
    throw new TypeError("pluginRecommendations requires the native actionCards service");
  }
  /** The header of the Session this host attached, or of its live root Agent. */
  const headerOf = (sessionId) => root.get?.("sessions")?.get?.(sessionId)?.header ??
    root.agents?.get?.(sessionId)?.session?.header;
  let closing = false;
  const operations = new Set();
  let stop;
  const stopped = new Promise((resolve) => { stop = resolve; });
  const tracked = (operation) => {
    operations.add(operation);
    return operation.finally(() => { operations.delete(operation); });
  };
  const record = async (agent, proposal, phase, data = {}) => {
    const fields = Object.fromEntries(Object.entries(data).filter(([, value]) => value !== undefined));
    const decision = { cardId: proposal.cardId, action: OFFICIAL_PLUGIN_ACTION, phase,
      ...(Object.keys(fields).length === 0 ? {} : { data: fields }) };
    await actionCards.record(agent.id, decision);
    return { status: "settled", decision };
  };
  const unregister = actionCards.register({
    action: OFFICIAL_PLUGIN_ACTION,
    verbs: { enable: { global: true } },
    openPhases: ["failed", "unconfirmed"],
    async reconcile(agent, proposal) {
      return tracked((async () => {
        const previous = ownEntry((await actionCards.view(agent.id)).decisions, proposal.cardId);
        if (previous?.phase !== "unconfirmed") return;
        const details = pluginDetailsOf(proposal.details);
        if (details === undefined) return;
        const bundle = (await root.pluginManager.listBundles()).find((item) => item.name === details.name);
        if (bundle?.enabled === true) await record(agent, proposal, "enabled");
      })());
    },
    act(agent, proposal) {
      return tracked((async () => {
        const previous = ownEntry((await actionCards.view(agent.id)).decisions, proposal.cardId);
        if (previous !== undefined && previous.phase !== "failed" && previous.phase !== "unconfirmed") {
          return { status: "settled", decision: previous };
        }
        const details = pluginDetailsOf(proposal.details);
        if (details === undefined) return refused("unavailable");
        const bundle = (await root.pluginManager.listBundles()).find((item) => item.name === details.name);
        if (bundle === undefined || !eligible(bundle)) return refused("unavailable");
        if (closing) return refused("closing");
        if (root.agents?.get?.(agent.id) !== agent || agent.session.header.origin === "subagent") return refused("not-live-root");
        if (bundle.enabled) return record(agent, proposal, previous?.phase === "unconfirmed" ? "enabled" : "already-enabled");
        if (typeof root.pluginManager.setBundleEnabled !== "function") return refused("unavailable");
        let result;
        try {
          result = await Promise.race([root.pluginManager.setBundleEnabled(bundle.name, true), stopped]);
        } catch (error) {
          root.logger?.warn?.("Enabling " + bundle.name + " was rejected: " + String(error));
          return record(agent, proposal, "failed", { errorCode: "operation-error" });
        }
        if (result === undefined) {
          await record(agent, proposal, "unconfirmed");
          return { status: "unconfirmed", reason: "closing" };
        }
        return record(agent, proposal, result.application === "failed" ? "failed" : "enabled", {
          application: result.application === "restart-required" ? "restart-required" : undefined,
          errorCode: result.error?.code,
        });
      })());
    },
  });
  return {
    /**
     * Read the current catalog text for a logged card
     * (plugin-recommendations/index.ts:78-95).
     * @param sessionId - Session that owns the card.
     * @param cardId - the card's id in that Session's view.
     * @returns the plugin's title, description and selection, or a refusal. Title and
     *   description are the catalog's LocalizedText values, unresolved: the locale
     *   belongs to the caller that renders them.
     */
    async describe(sessionId, cardId) {
      if (closing) return { status: "refused", reason: "closing" };
      if (typeof sessionId !== "string" || sessionId.length === 0) throw badRequest("pluginRecommendations.describe requires a Session id");
      // Only a live root can act on a card, so a subagent Session gets no card text either.
      if (headerOf(sessionId)?.origin === "subagent") return { status: "refused", reason: "not-live-root" };
      const view = await actionCards.view(sessionId);
      const proposal = ownEntry(view.proposals, cardId);
      const details = proposal?.action === OFFICIAL_PLUGIN_ACTION ? pluginDetailsOf(proposal.details) : undefined;
      if (details === undefined) return { status: "refused", reason: "unknown" };
      const bundles = await root.pluginManager.listBundles();
      if (!Array.isArray(bundles)) throw coded("plugin-recommendations/unavailable", "the plugin catalog is unreadable");
      const bundle = bundles.find((item) => item?.name === details.name);
      if (bundle === undefined || !eligible(bundle)) return { status: "refused", reason: "unavailable" };
      return {
        status: "available",
        title: bundle.meta?.title ?? bundle.name,
        description: bundle.meta?.description ?? bundle.description ?? "",
        enabled: bundle.enabled,
      };
    },
    /** Unregister the kind and release pending waits; the manager owns accepted changes. */
    async close() {
      closing = true;
      stop();
      unregister();
      await Promise.allSettled([...operations]);
    },
  };
}
