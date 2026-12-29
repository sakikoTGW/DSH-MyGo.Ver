import { randomUUID } from "node:crypto";
import { AsyncResource } from "node:async_hooks";
import * as fs from "node:fs/promises";
import { createWriteStream } from "node:fs";
import { isAbsolute, join } from "node:path";
import { pipeline } from "node:stream/promises";
import { Readable } from "node:stream";
import { officialModule, prepareNativeHostReload, refreshNativeHostProfile } from "./native_profile.mjs";
import { loadAccountHelpers } from "./native_compat.mjs";
import { formatSessionMarkdown } from "./session_markdown.mjs";
import { TerminalAttachment, deliverTerminalFrame, terminalUplink } from "./terminal_stream.mjs";
import { createNativeAccountNotices } from "./native_account_notices.mjs";
import { remoteArgumentDescription, projectRemoteArguments } from "./remote_arguments.mjs";
import { createNativeOptionalTransport } from "./native_optional_transport.mjs";

const routes = new Map(Object.entries({
  "settings/describe": [],
  "settings/update": ["ns", "patch", "expectedRevision?"],
  "settings/replace": ["ns", "section", "expectedRevision?"],
  "settings/mutate": ["ns", "ops", "expectedRevision?"],
  "settings/openSettingsDocument": [],
  "credentials/describe": ["refs"],
  "credentials/set": ["ref", "value"],
  "credentials/unset": ["ref"],
  "pluginInventory/list": [],
  "pluginManager/listBundles": ["options?"],
  "pluginManager/listPlugins": [],
  "pluginManager/registries": [],
  "pluginManager/inspect": ["spec", "options?"],
  "pluginManager/installBundle": ["spec", "options?"],
  "pluginManager/removeBundle": ["name"],
  "pluginManager/setBundleEnabled": ["name", "enabled"],
  "pluginManager/setPluginEnabled": ["id", "enabled"],
  "pluginManager/listVersionExemptions": [],
  "pluginManager/setVersionExemption": ["packageVersion", "runtimeVersion", "enabled", "acceptRisk?"],
  "pluginManager/waitForInstall": ["requestId"],
  "pluginManager/cancelInstall": ["requestId"],
  "pluginMarket/listIndexes": [],
  "pluginMarket/search": ["url", "query"],
  "pluginMarket/setIndexes": ["urls"],
  "account/getState": [],
  "account/capabilities": [],
  "account/getNotifications": ["client"],
  "account/getNotificationContent": ["id", "client"],
  "account/reportNotificationEvent": ["id", "event", "client"],
  "account/getProfile": ["client"],
  "account/getBalance": ["client"],
  "account/getUnnotifiedBonuses": ["client"],
  "account/ackBonusNotified": ["accountId", "orderId", "client"],
  "account/hasRunningAccountTasks": [],
  "account/startSignIn": ["client"],
  "account/cancelSignIn": ["attemptId"],
  "account/signOut": ["client"],
  "remote/describe": ["request"],
  "remote/invoke": ["envelope"],
  "remote/streamOpen": ["request"],
  "remote/streamNext": ["streamId"],
  "remote/streamSend": ["streamId", "value?"],
  "remote/streamEnd": ["streamId"],
  "remote/streamClose": ["streamId", "reason?"],
  "llm/listConfigurableProviders": [],
  "llm/listProviders": [],
  "llm/discoverModels": ["settingsNs", "request"],
  "session/modelCatalog": [],
  "session/selectModel": ["request"],
  // One fork request object: the installed remote is
  // `remote.session.fork({ sessionId, atSeq?, allowMigration? })`
  // (@deepseek-ai/dsh-api-session-controller/lib/client.js:3361-3372). The
  // target Session must belong to this runtime, so the guard below resolves it.
  "session/fork": ["request"],
  // `remote.session.search({ query })` returns `{ ok, value: { items, hasMore } }`
  // (@deepseek-ai/dsh-api-session-controller/lib/client.js:3296-3313). The bridge
  // unwraps a success and raises a failure, so callers only see the items.
  "session/search": ["request"],
  "session/initializeDefaultModel": [],
  "permissionPresets/catalog": [],
  "permissionPresets/select": ["sessionId", "preset"],
  "agentPresets/list": [],
  "agentPresets/read": ["agentPreset"],
  "agentPresets/select": ["agentId", "agentPreset"],
  // rc.5 tasks belong to this project Host, independently of their delivery
  // target; none of these requests requires a live target Session.
  "schedule/catalog": [],
  "schedule/deliveryLimits": [],
  "schedule/create": ["request"],
  "schedule/list": ["request"],
  "schedule/view": ["request"],
  "schedule/edit": ["request"],
  "schedule/history": ["request"],
  "subagents/listChildren": ["parentSessionId"],
  // Session-owned terminals. The official Host mounts these operations as the
  // `terminal` Typert Remote; the native profile mounts the same service.
  // `attach` is a stream and is opened by `attachTerminal`, not through
  // `invoke`, so it is deliberately absent here.
  // (packages/api/terminal-controller/lib/typert.remote-client.d.ts:45-54.)
  "terminal/create": ["agentId", "request"],
  "terminal/close": ["agentId", "id"],
  "terminal/environment": ["agentId"],
  "terminal/list": ["sessionId"],
  "terminal/rename": ["agentId", "id", "title"],
  "terminal/shells": ["agentId"],
  // Conversation interactions. The parameter names are the descriptor's wire
  // names: both `commands/list` and `commands/execute` resolve their Agent from
  // the `agentId` lookup, so their first positional argument is named after
  // that wire field.
  // (packages/interaction/commands/lib/typert.remote-client.js:64-174;
  // packages/feedback/command-feedback/lib/typert.remote-client.js:35-66;
  // packages/feedback/message-feedback/lib/typert.remote-client.js:130-229.)
  "commands/list": ["agentId"],
  "commands/execute": ["agentId", "line", "submittedAttachments"],
  // File uploads. The native profile mounts no connection plugin, so the
  // official file-uploads HTTP route does not exist; the bridge calls the
  // adapter service directly with base64 bytes (packages/client/file-upload).
  "fileUploads/upload": ["sessionId", "data", "name?"],
  "fileUploads/uploadImage": ["sessionId", "data", "mediaType", "name?"],
  "sessionFeedback/record": ["request"],
  "messageFeedback/list": ["request"],
  "messageFeedback/put": ["request"],
  "messageFeedback/delete": ["request"],
  // Background jobs. `job/list` and `job/follow` are stream methods on the
  // official `jobController` Remote; the native adapter opens each stream and
  // returns a bounded snapshot (see `call` below), because the Go client speaks
  // one request/response per line. `job/kill` is the official unary method.
  // (packages/api/job-controller/lib/typert.remote-client.js:113-215.)
  "job/list": ["request"],
  "job/kill": ["request"],
  "job/follow": ["request"],
  // The Files navigator sends one complete request; the project Host resolves
  // its workspace from sessionId and delegates ignore handling to ripgrep.
  "workspaceFiles/search": ["request"],
  // Turn deliverables. `workspace/changes` is a Session event, not a Remote;
  // the summary and comparison stay on the Host service the Web client reaches
  // through its `/api/changes.summary` and `/api/changes.diff` routes. The
  // bridge runs in the same process, so it reads that projection directly
  // (packages/deliverables/workspace-changes/src/index.ts).
  "workspaceChanges/summary": ["sessionId", "seq"],
  "workspaceChanges/diff": ["sessionId", "seq", "index"],
  // Session reading state. The official Host service is in-memory and its
  // Remote has a streaming follow plus a unary mark; the native shell asks for
  // one snapshot per sidebar refresh and marks explicitly.
  // (packages/client/ui-session-status/src/index.ts:33-146.)
  "sessionStatus/snapshot": [],
  "sessionStatus/mark": ["sessionId", "action"],
  // Official action-card services, with a native fallback on older SDKs.
  "actionCards/view": ["sessionId"],
  "actionCards/act": ["sessionId", "cardId", "verb", "payload?"],
  // Plugin recommendations read the real bundle catalog for one logged card
  // (packages/extensions/plugin-recommendations/src/index.ts:78-95).
  "pluginRecommendations/describe": ["sessionId", "cardId"],
  // Connector accounts. watch is a stream the bridge forwards as runtime
  // events; the two commands are unary (ui-connector-account/src/index.ts:105-160).
  "connectorAccounts/start": ["key", "operation"],
  "connectorAccounts/cancel": ["key", "operationId"],
}));

// Services this adapter mounts itself (internal/dsh/native_services.mjs). The
// installed runtime ships no official Host package for them, so the gateway has
// no descriptor to validate against and the call dispatches to the mounted
// instance instead.
const nativeServices = new Set(["sessionStatus", "actionCards", "pluginRecommendations", "connectorAccounts"]);

function requestError(code, message) { return Object.assign(new Error(message), { code }); }
function fail(message) { throw requestError("native/bad-request", message); }
function methodsArgs(params, values) {
  if (!Array.isArray(values) || values.length > params.length) fail("unexpected arguments");
  const args = {};
  for (let i = 0; i < params.length; i++) {
    const required = !params[i].endsWith("?");
    const val = values[i];
    if (val === undefined) {
      if (required) fail(`missing ${params[i]}`);
    } else args[required ? params[i] : params[i].slice(0, -1)] = val;
  }
  return args;
}

function modelDiscoveryRequest(root, settingsNs, request) {
  if (!request || typeof request !== "object" || Array.isArray(request) ||
      Object.entries(request).some(([key, value]) => !["provider", "baseURL", "api", "apiKey"].includes(key) || typeof value !== "string")) {
    fail("invalid model discovery draft");
  }
  if (!request.baseURL) return request;
  let endpoint;
  try { endpoint = new URL(request.baseURL); }
  catch { fail("model discovery requires an absolute HTTP(S) endpoint"); }
  if (!["http:", "https:"].includes(endpoint.protocol) || endpoint.username || endpoint.password || endpoint.search || endpoint.hash) {
    fail("model discovery endpoints must use HTTP(S) without embedded credentials, a query, or a fragment");
  }
  if (!request.provider) return request;
  const provider = root.llm.listConfigurableProviders().find((entry) => entry.provider === request.provider && entry.settingsNs === settingsNs);
  if (!provider) return request;
  const section = root.settings.describe({ redactSecrets: true }).find((entry) => entry.ns === settingsNs)?.value;
  const configured = provider.settingsPath.reduce((value, key) => value && Object.hasOwn(value, key) ? value[key] : undefined, section);
  let storedOrigin;
  try { storedOrigin = new URL(configured?.baseURL || provider.defaultBaseURL).origin; } catch { /* Unconfigured provider. */ }
  if (storedOrigin === endpoint.origin) return request;
  // An edited endpoint is a new draft interrogation. The registry must not
  // send the existing route's credential or headers to a different origin.
  const { provider: _previousRoute, ...freshDraft } = request;
  return freshDraft;
}

// Preserve the native bridge itself even when inspecting and changing the
// profile. Other official choices retain the manager's own diagnostics.
const protectedRows = new Set([
  "file-uploads", "bridge-interactions", "session-controller", "settings-controller",
  "account-controller", "plugin-inventory", "typert", "typert-loader", "typert-gateway",
  "session", "session-persistence-jsonl", "credentials", "config-editor", "settings",
]);

// Development-only observation. No sink/listener/timer exists unless the
// directory is explicitly opted in and resolved inside this checkout's evidence.
async function createAccountTrace(root, runtimeRoot, administration) {
  const requested = process.env.DSH_MYGO_ACCOUNT_TRACE_DIR;
  if (!requested) return undefined;
  let file;
  let fs;
  try {
    fs = await import("node:fs");
    const path = await import("node:path");
    if (!path.isAbsolute(requested)) return undefined;
    let workspace = fs.realpathSync(process.cwd());
    for (;;) {
      if (fs.existsSync(path.join(workspace, "go.mod")) &&
          fs.existsSync(path.join(workspace, "internal", "host", "dsh", "administration.mjs"))) break;
      const parent = path.dirname(workspace);
      if (parent === workspace) return undefined;
      workspace = parent;
    }
    const within = (base, target) => {
      const relative = path.relative(base, target);
      return relative === "" || (relative !== ".." && !relative.startsWith(`..${path.sep}`) && !path.isAbsolute(relative));
    };
    const evidence = fs.realpathSync(path.join(workspace, ".research", "command-migration-evidence"));
    const directory = fs.realpathSync(requested);
    if (!within(workspace, evidence) || !within(evidence, directory) || !fs.statSync(directory).isDirectory()) return undefined;
    const { isAgentLoopRequest } = await import(officialModule(runtimeRoot, "dsh-llm"));
    file = fs.openSync(path.join(directory, `native-account-quiesce-${process.pid}-${randomUUID()}.jsonl`), "wx", 0o600);
    let rows = 0, bytes = 0, sequence = 0, nextSignal = 0, stopped = false, closed = false;
    const operations = new Set();
    const requests = new Map();
    const fusedRequests = new Map();
    const shownAgents = new Set();
    const signalIds = new WeakMap();
    let fusedObserverAvailable = false, fusedObserverRegistered = false, stopFusedObserving;
    let transportObserverAvailable = false, stopTransportObservers, nextTransport = 0, transportRows = 0, prepareRows = 0;
    const transports = new Map();
    const transportByRequest = new WeakMap();
    const role = administration ? "administration" : "workspace";
    const token = (value, max = 128) => typeof value === "string" && value.length <= max && /^[A-Za-z0-9._/-]+$/.test(value) ? value : null;
    const signalId = (signal) => {
      if (!signal || typeof signal !== "object") return null;
      if (!signalIds.has(signal)) signalIds.set(signal, ++nextSignal);
      return signalIds.get(signal);
    };
    function write(row) {
      if (stopped) return;
      try {
        let line = JSON.stringify(row) + "\n";
        if (rows >= 127 || bytes + Buffer.byteLength(line) > 65536 - 512) {
          line = JSON.stringify({ type: "trace-truncated", pid: process.pid, role }) + "\n";
          stopped = true;
        }
        fs.writeFileSync(file, line, "utf8");
        rows++;
        bytes += Buffer.byteLength(line);
      } catch { stopped = true; } // Diagnostics must never change SDK outcomes.
    }
    function record(type, operation, fields = {}) {
      write({ type, pid: process.pid, role, time: Date.now(),
        operation: operation?.index ?? null, requestId: operation?.requestId ?? null,
        elapsedMs: operation ? Math.max(0, Math.round(performance.now() - operation.start)) : 0, ...fields });
    }
    function agentRecord(type, operation, agent) {
      if (!operation?.details.has(agent)) return;
      try {
        const phase = agent.phase;
        const signal = phase?.abort?.signal;
        const prepared = requests.get(agent.session.id);
        const preparedSignal = prepared?.signal?.deref();
        const fused = fusedRequests.get(agent.session.id);
        const fusedSignal = fused?.signal?.deref();
        const transportList = transports.get(agent.session.id);
        const transport = transportList?.find((entry) => entry.ended !== true && entry.stage !== "error") ??
          transportList?.[transportList.length - 1];
        const transportSocket = transport?.socket?.deref();
        const cause = signal?.aborted ? signal.reason : undefined;
        record(type, operation, {
          agentId: token(agent.id), sessionId: token(agent.session.id),
          captured: operation.captured.has(agent), status: token(agent.status),
          provider: token(agent.session.requestContext()?.provider),
          currentRootAgentSame: root.agents.get(agent.id) === agent,
          agentFiberState: token(agent.ctx?.fiber?.state), loopFiberState: token(agent.loopCtx?.fiber?.state),
          phaseKind: ["idle", "running", "maintenance"].includes(phase?.kind) ? phase.kind : "other",
          turn: Number.isSafeInteger(phase?.turn) ? phase.turn : null,
          step: Number.isSafeInteger(phase?.step) ? phase.step : null,
          phaseSignalId: signalId(signal), phaseAborted: signal ? signal.aborted === true : null,
          cancelCause: ["user", "parent", "hook", "disposed", "legacy"].includes(cause?.kind) ? cause.kind : null,
          nativePreparationHook: cause?.kind === "hook" && cause.reason === "native/account-sign-out-preparation",
          officialSignedOutHook: cause?.kind === "hook" && cause.reason === "deepseek-account/signed-out",
          preparedRequestProvider: prepared?.provider ?? null, requestSignalId: prepared?.signalId ?? null,
          requestSignalAlive: Boolean(preparedSignal), requestAborted: preparedSignal ? preparedSignal.aborted === true : null,
          requestPhaseSignalSame: preparedSignal && signal ? preparedSignal === signal : null,
          fusedObserverAvailable, fusedObserverRegistered,
          fusedRequestProvider: fused?.provider ?? null, fusedPurpose: fused?.purpose ?? null,
          fusedSourceRequestSignalId: fused?.sourceSignalId ?? null, fusedSignalId: fused?.signalId ?? null,
          fusedSignalAlive: Boolean(fusedSignal), fusedAborted: fusedSignal ? fusedSignal.aborted === true : null,
          fusedPhaseSignalSame: fusedSignal && signal ? fusedSignal === signal : null,
          fusedPreparedSignalSame: fusedSignal && preparedSignal ? fusedSignal === preparedSignal : null,
          transportObserverAvailable,
          transportAttempt: transport?.attempt ?? null, transportOrigin: transport?.origin ?? null,
          transportPeerPort: transport?.peerPort ?? null,
          transportCreateAt: transport?.createAt ?? null, transportRequestCount: transportList?.length ?? 0,
          transportStage: transport?.stage ?? null, transportStatus: transport?.status ?? null,
          transportEnded: transport ? transport.ended === true : null,
          transportErrorName: transport?.errorName ?? null, transportErrorKind: transport?.errorKind ?? null,
          transportEvents: transport?.events ?? 0,
          transportRequestCompleted: transport?.requestCompleted ?? null,
          transportRequestAborted: transport?.requestAborted ?? null,
          transportSocketPresent: Boolean(transportSocket),
          transportSocketDestroyed: transportSocket ? transportSocket.destroyed === true : null,
        });
      } catch { record("snapshot-unavailable", operation); }
    }
    const stopObserving = root.on("llm/stream", (options, next) => {
      try {
        if (!stopped && isAgentLoopRequest(options) && token(options.sessionId)) {
          // Store no request/options/messages and no strong signal reference.
          requests.delete(options.sessionId);
          if (requests.size >= 32) requests.delete(requests.keys().next().value);
          requests.set(options.sessionId, { provider: token(options.provider), signalId: signalId(options.signal),
            signal: options.signal ? new WeakRef(options.signal) : undefined });
        }
      } catch { /* Observation never prevents dispatch. */ }
      return next(); // Do not wrap, await or alter the stream or its cancellation.
    }, { global: true, prepend: true });
    try {
      const extensions = root.get("deepseekLlmApiExtensions");
      fusedObserverAvailable = typeof extensions?.register === "function";
      if (fusedObserverAvailable) {
        stopFusedObserving = extensions.register("dsh_native_cancel_signal_trace", {
          prepare(request) {
            try {
              const id = token(request.sessionId);
              const purpose = request.purpose === undefined ? "main" :
                ["compaction", "session-title"].includes(request.purpose) ? request.purpose : null;
              // Auxiliary work must not overwrite the Agent's main transport.
              // Read no body/headers and retain neither the request nor its signal.
              if (!stopped && id && purpose === "main") {
                const prepared = requests.get(id);
                fusedRequests.delete(id);
                if (fusedRequests.size >= 32) fusedRequests.delete(fusedRequests.keys().next().value);
                fusedRequests.set(id, { provider: prepared?.provider ?? null, purpose,
                  sourceSignalId: prepared?.signalId ?? null, signalId: signalId(request.signal),
                  signal: request.signal ? new WeakRef(request.signal) : undefined });
              }
              // Pair every account-route preparation with the transport attempt it
              // will open, so an auxiliary request cannot mask a main one.
              if (!stopped && id && requests.get(id)?.provider === "deepseek-account" && prepareRows < 20) {
                prepareRows++;
                record("extension-prepare", undefined, { sessionId: id, purpose: purpose ?? "unclassified",
                  prepareSignalId: signalId(request.signal), prepareSignalAborted: request.signal?.aborted === true });
              }
            } catch { /* Observation must not fail extension preparation. */ }
            return undefined; // No outbound field/value or acceptance callback.
          },
        });
        fusedObserverRegistered = true;
      }
    } catch { /* Preserve the phase trace if the optional service is unavailable. */ }
    // Transport observation uses Node's public Undici diagnostics channels. It
    // reads only the method, path, status, a fixed abort-cause kind and the one
    // harness session header; it never retains headers, bodies, credentials or
    // the request object, and never alters, wraps or cancels the request.
    try {
      const diagnostics = await import("node:diagnostics_channel");
      const channel = diagnostics.default ?? diagnostics;
      const headerPairs = (headers) => {
        if (!Array.isArray(headers)) return [];
        if (Array.isArray(headers[0])) return headers;
        const pairs = [];
        for (let index = 0; index + 1 < headers.length; index += 2) pairs.push([headers[index], headers[index + 1]]);
        return pairs;
      };
      const sessionOf = (request) => {
        for (const pair of headerPairs(request?.headers)) {
          if (String(pair?.[0]).toLowerCase() !== "x-deepseek-harness-session-id") continue;
          return token(String(pair?.[1]));
        }
        return null;
      };
      const entryFor = (request, fields) => {
        if (!request || typeof request !== "object") return undefined;
        let entry = transportByRequest.get(request);
        if (!entry) {
          if (stopped || request.method !== "POST" || typeof request.path !== "string" ||
              !request.path.endsWith("/messages")) return undefined;
          const sessionId = sessionOf(request);
          if (!sessionId) return undefined;
          if (!transports.has(sessionId) && transports.size >= 32) transports.delete(transports.keys().next().value);
          let list = transports.get(sessionId);
          if (!list) transports.set(sessionId, list = []);
          if (list.length >= 3) list.shift();
          entry = { sessionId, path: token(request.path, 160), origin: token(request.origin, 160),
            attempt: ++nextTransport, createAt: Date.now(), events: 0 };
          list.push(entry);
          transportByRequest.set(request, entry);
          // Record every account-route attempt so a later attempt cannot hide an
          // earlier in-flight one. Bounded so normal Team traffic cannot exhaust
          // the whole trace budget.
          if (requests.get(sessionId)?.provider === "deepseek-account" && transportRows < 20) {
            transportRows++;
            record("transport-created", undefined, { sessionId, transportAttempt: entry.attempt,
              transportPath: entry.path, transportOrigin: entry.origin });
          }
        }
        entry.events++;
        entry.requestCompleted = request.completed === true;
        entry.requestAborted = request.aborted === true;
        Object.assign(entry, fields);
        return entry;
      };
      const handlers = [];
      const listen = (name, handler) => {
        channel.subscribe(name, handler);
        handlers.push([name, handler]);
      };
      const activeTransportEvent = (type, entry) => {
        if (operations.size === 0) return;
        record(type, undefined, {
          sessionId: entry.sessionId, transportAttempt: entry.attempt ?? null,
          transportStage: entry.stage ?? null, transportStatus: entry.status ?? null,
          transportEnded: entry.ended === true, transportErrorName: entry.errorName ?? null,
          transportErrorKind: entry.errorKind ?? null, transportEvents: entry.events,
        });
      };
      listen("undici:request:create", (message) => {
        try { entryFor(message?.request, { stage: "create" }); } catch { /* Observation only. */ }
      });
      listen("undici:request:headers", (message) => {
        try {
          const entry = entryFor(message?.request, {});
          if (!entry) return;
          entry.status = Number.isSafeInteger(message?.response?.statusCode) ? message.response.statusCode : null;
          entry.stage = "headers";
          activeTransportEvent("transport-headers", entry);
        } catch { /* Observation only. */ }
      });
      listen("undici:request:trailers", (message) => {
        try {
          const entry = entryFor(message?.request, {});
          if (!entry) return;
          entry.ended = true;
          entry.stage = "trailers";
          activeTransportEvent("transport-ended", entry);
        } catch { /* Observation only. */ }
      });
      listen("undici:request:error", (message) => {
        try {
          const entry = entryFor(message?.request, {});
          if (!entry) return;
          const error = message?.error;
          entry.stage = "error";
          entry.errorName = token(String(error?.name ?? ""), 48);
          entry.errorKind = ["user", "parent", "hook", "disposed", "legacy"].includes(error?.kind) ? error.kind : null;
          activeTransportEvent("transport-error", entry);
        } catch { /* Observation only. */ }
      });
      listen("undici:client:sendHeaders", (message) => {
        try {
          const entry = entryFor(message?.request, {});
          if (!entry) return;
          entry.stage = "sendHeaders";
          const socket = message?.socket;
          if (socket && typeof socket === "object") {
            entry.socket = new WeakRef(socket);
            entry.peerPort = Number.isSafeInteger(socket.remotePort) ? socket.remotePort : null;
          }
        } catch { /* Observation only. */ }
      });
      transportObserverAvailable = true;
      stopTransportObservers = () => {
        for (const [name, handler] of handlers) try { channel.unsubscribe(name, handler); } catch { /* Teardown only. */ }
      };
    } catch { /* Preserve the phase trace if these channels are unavailable. */ }
    record("trace-ready", undefined, { fusedObserverAvailable, fusedObserverRegistered, transportObserverAvailable });
    return {
      begin(requestId, captured) {
        let candidates = captured;
        try { candidates = root.agents.list(); } catch { /* Snapshot only. */ }
        const details = [];
        for (const agent of new Set([...captured, ...candidates])) {
          const id = token(agent.id);
          if (!id || (!shownAgents.has(id) && shownAgents.size >= 32)) continue;
          shownAgents.add(id);
          details.push(agent);
          if (details.length === 32) break;
        }
        const operation = { index: ++sequence, requestId: token(String(requestId ?? ""), 96) ?? `internal-${sequence}`,
          start: performance.now(), captured: new Set(captured), pending: new Set(captured),
          details: new Set(details), timers: [] };
        operations.add(operation);
        record("quiesce-begin", operation, { candidateCount: candidates.length, capturedCount: captured.length,
          shownAgents: operation.details.size });
        for (const agent of operation.details) agentRecord("capture", operation, agent);
        return operation;
      },
      record,
      agentRecord,
      waiting(operation) {
        record("idlewait-begin", operation);
        for (const ms of [1000, 5000, 12000]) {
          const timer = setTimeout(() => {
            record("idlewait-pending", operation, { pendingCount: operation.pending.size });
            for (const agent of operation.pending) agentRecord("pending-agent", operation, agent);
          }, ms);
          timer.unref();
          operation.timers.push(timer);
        }
      },
      idle(operation, agent) {
        operation.pending.delete(agent);
        agentRecord("idle-fulfilled", operation, agent);
      },
      end(operation) {
        for (const timer of operation.timers) clearTimeout(timer);
        operations.delete(operation);
        operation.details.clear(); operation.pending.clear(); operation.captured.clear();
      },
      closing() {
        record("trace-close");
        for (const operation of operations) {
          record("close", operation, { pendingCount: operation.pending.size });
          for (const agent of operation.pending) agentRecord("close-agent", operation, agent);
        }
      },
      close() {
        if (closed) return;
        closed = true;
        stopped = true;
        for (const operation of operations) for (const timer of operation.timers) clearTimeout(timer);
        operations.clear(); requests.clear(); fusedRequests.clear(); transports.clear(); shownAgents.clear();
        if (typeof stopFusedObserving === "function") try {
          const disposal = stopFusedObserving();
          if (disposal && typeof disposal.catch === "function") disposal.catch(() => {});
        } catch { /* Optional extension observation teardown only. */ }
        if (typeof stopTransportObservers === "function") try { stopTransportObservers(); } catch { /* Observation teardown only. */ }
        if (typeof stopObserving === "function") try { stopObserving(); } catch { /* Observation teardown only. */ }
        try { fs.closeSync(file); } catch { /* No diagnostics on the protocol. */ }
      },
    };
  } catch {
    if (file !== undefined) try { fs.closeSync(file); } catch { /* No diagnostics on the protocol. */ }
    return undefined;
  }
}

export async function createNativeHostRefresh(root, { runtimeRoot, signal, emitEvent = () => {} }) {
  const profile = root.get("profileContext");
  if (typeof profile?.dir !== "string") return undefined;
  const [{ withFileLock }, { readProfilePatches, reconcileProfilePatches }] = await Promise.all([
    import(officialModule(runtimeRoot, "dsh-atomic-write")),
    import(officialModule(runtimeRoot, "dsh-app-boot")),
  ]);
  // The event is emitted while PluginManager still owns its file lock. The
  // listener must return immediately, and its queued task must not inherit an
  // active HMR AsyncLocalStorage transaction from the emitter.
  const outside = new AsyncResource("mygo-native-host-refresh");
  let pending = Promise.resolve(), revision = 0, closed = false;
  function schedule(force = false) {
    return outside.runInAsyncScope(() => {
      if (closed || signal?.aborted) return pending;
      revision++;
      const task = pending.catch(() => {}).then(() => withFileLock(join(profile.dir, "package.json"), async () => {
        if (closed || signal?.aborted) return;
        const hmr = root.get("hmr");
        const apply = async () => {
          if (closed || signal?.aborted) return;
          const plan = await refreshNativeHostProfile(runtimeRoot, profile.dir);
          if (closed || signal?.aborted) return;
          if (hmr !== undefined && !plan.changed && !force) return;
          await prepareNativeHostReload(root, plan);
          let result;
          if (hmr !== undefined) {
            result = await root.pluginManager.reload();
          } else {
            // The official manager's no-HMR reload only validates composition.
            // Use the same public root-Include reconciliation as ConfigEditor.
            result = { warnings: await reconcileProfilePatches(root, readProfilePatches("dsh-mygo", profile), "dsh-mygo") };
          }
          emitEvent({ type: "native/host-services-refreshed", raw: {
            features: plan.features, warnings: result.warnings ?? [],
            ...(result.restartReason === undefined ? {} : { restartReason: result.restartReason }),
          } });
          return result;
        };
        // Match PluginManager's file-lock -> HMR-lock ordering.
        return hmr === undefined ? apply() : hmr.runExclusive(apply);
      }));
      pending = task;
      task.catch(error => {
        if (!closed && !signal?.aborted) emitEvent({ type: "native/host-services-error", raw: {
          code: error?.code ?? "native/host-refresh-failed", message: error instanceof Error ? error.message : String(error),
        } });
      });
      return task;
    });
  }
  const release = root.on("plugin-manager/changed", () => { void schedule(); });
  return {
    get revision() { return revision; },
    schedule,
    async flush() {
      for (;;) {
        const observed = pending;
        const result = await observed;
        if (observed === pending) return result;
      }
    },
    async close() { closed = true; release(); await pending.catch(() => {}); outside.emitDestroy(); },
  };
}

export async function createAdministration(root, { runtimeRoot, administration, managed, assertSession, emitEvent, emitStream = () => {} }) {
  const { createScope } = await import(officialModule(runtimeRoot, "dsh-scope"));
  const { isRunningAccountTask } = await loadAccountHelpers(runtimeRoot);
  const trace = process.env.DSH_MYGO_ACCOUNT_TRACE_DIR ? await createAccountTrace(root, runtimeRoot, administration) : undefined;
  const lifetime = new AbortController();
  const peer = {
    id: randomUUID(), principal: Object.freeze({ kind: "owner" }), interactions: "none",
    signal: lifetime.signal,
    dispose: () => scope.dispose(),
  };
  const scope = createScope(root, peer);
  peer.ctx = scope.ctx;
  const optional = createNativeOptionalTransport(root, { peer, signal: lifetime.signal, runtimeRoot });
  const hostRefresh = managed ? await createNativeHostRefresh(root, { runtimeRoot, signal: lifetime.signal, emitEvent }) : undefined;
  // One official terminal/attach generation per native rightbar terminal.
  const terminalStreams = new Map();
  function terminalFailure(error) {
    return {
      code: typeof error?.code === "string" ? error.code : "runtime/error",
      message: error instanceof Error ? error.message : String(error),
      details: error?.details,
    };
  }
  let listener;
  async function callbackOrigin() {
    // Bind the shipped server only on an explicit sign-in, with no browser
    // app, gateway HTTP route or static-files fallback. The account SDK owns
    // the exact /oauth/callback route, PKCE, state checks, and exchange.
    listener ??= (async () => {
      const { default: WebServer } = await import(officialModule(runtimeRoot, "dsh-host-webserver"));
      await root.plugin(WebServer, { host: "127.0.0.1", port: 0 });
      const service = root.get("webServer");
      if (!service) throw requestError("account/callback-unavailable", "Could not start the local account callback");
      return service.getOrigin();
    })();
    try { return await listener; }
    catch (error) { listener = undefined; throw error; }
  }

  const accountNotices = administration || managed ? await createNativeAccountNotices(root, {
    runtimeRoot, signal: lifetime.signal, emitEvent, administration,
  }) : undefined;
  // Catalog invalidations are signals only. Credential event arguments must
  // never cross the native protocol; selectors just need to read the catalog.
  for (const type of ["llm/adapters-updated", "credentials/record-updated", "credentials/reference-updated", "web/providers-changed"]) {
    root.on(type, () => emitEvent({ type }));
  }
  for (const type of ["settings/document-updated", "permission-presets/catalog-changed", "plugin-manager/changed", "plugin-manager/install-log", "plugin-manager/install-state", "plugin-market/changed", "schedule/changed"]) {
    root.on(type, (...args) => emitEvent({ type, raw: args.length === 1 ? args[0] : args }));
  }

  async function invoke(namespace, method, args, signal = lifetime.signal) {
    const revision = hostRefresh?.revision;
    const value = await root.typertGateway.invoke({ namespace, method, args, peer, signal });
    if (hostRefresh && hostRefresh.revision !== revision) await hostRefresh.flush();
    return value;
  }

  function remoteFailureEnvelope(error) {
    return {
      __dshRemoteFailure: true,
      error: {
        code: typeof error?.code === "string" ? error.code : "gateway/internal",
        message: typeof error?.message === "string" ? error.message : String(error),
        details: error?.details ?? {},
      },
    };
  }

  function describeRemote(request) {
    if (!request || typeof request.namespace !== "string" || typeof request.method !== "string") {
      throw requestError("native/bad-request", "Invalid Remote descriptor request");
    }
    const { namespace, method } = request;
    const descriptor = root.typertGateway.resolveDescriptor(namespace, method, `${namespace}/${method}`);
    return remoteArgumentDescription(descriptor);
  }

  function positionalRemote(envelope, stream = false) {
    if (!envelope || typeof envelope !== "object" || Array.isArray(envelope) ||
        typeof envelope.namespace !== "string" || typeof envelope.method !== "string" || !Array.isArray(envelope.args)) {
      throw requestError("native/bad-request", "Invalid Remote invocation envelope");
    }
    const { namespace, method, args } = envelope;
    const descriptor = root.typertGateway.resolveDescriptor(namespace, method, `${namespace}/${method}`);
    return projectRemoteArguments(descriptor, envelope, stream);
  }

  function invokePositional(envelope, signal = lifetime.signal) {
    const { namespace, method, args } = positionalRemote(envelope);
    return invoke(namespace, method, args, signal);
  }

  // One invocation generation, owned beside the existing native attachments.
  // Only a streamNext request advances the installed iterator.
  const remoteStreams = new Map();
  function closeRemoteStream(streamId, reason, hasReason = false) {
    const state = remoteStreams.get(streamId);
    if (!state) return;
    remoteStreams.delete(streamId);
    state.signal.removeEventListener("abort", state.onAbort);
    if (hasReason) state.controller.abort(reason);
    else state.controller.abort();
    state.uplink.end();
    // Abort before returning a blocked iterator. The Gateway owns invocation
    // cleanup; an uncooperative provider must not stall the request line reader.
    Promise.resolve(state.iterator?.return?.()).catch(() => {});
  }

  async function openRemoteStream(request, callerSignal) {
    const streamId = request?.streamId;
    if (typeof streamId !== "string" || !/^[\w-]{1,128}$/u.test(streamId) || remoteStreams.has(streamId)) {
      throw requestError("native/bad-request", "Invalid or duplicate Remote stream id");
    }
    const wire = positionalRemote(request.envelope, true);
    const controller = new AbortController();
    const signal = AbortSignal.any([lifetime.signal, callerSignal, controller.signal]);
    const uplink = terminalUplink();
    const state = { controller, signal, uplink, iterator: undefined, reading: false, onAbort: () => closeRemoteStream(streamId, signal.reason, true) };
    remoteStreams.set(streamId, state);
    signal.addEventListener("abort", state.onAbort, { once: true });
    try {
      signal.throwIfAborted();
      const stream = await root.typertGateway.stream({ ...wire, peer, signal, uplink });
      state.iterator = stream[Symbol.asyncIterator]();
      if (!remoteStreams.has(streamId) || signal.aborted) {
        Promise.resolve(state.iterator.return?.()).catch(() => {});
        signal.throwIfAborted();
      }
      return null;
    } catch (error) {
      closeRemoteStream(streamId);
      throw error;
    }
  }

  function remoteStreamState(streamId) {
    const state = remoteStreams.get(streamId);
    if (!state) throw requestError("gateway/cancelled", "Remote stream is closed");
    return state;
  }

  async function nextRemoteStream(streamId, signal) {
    const state = remoteStreamState(streamId);
    if (state.reading) throw requestError("native/bad-request", "Remote stream already has a pending read");
    state.reading = true;
    const abort = () => closeRemoteStream(streamId, signal.reason, true);
    signal.addEventListener("abort", abort, { once: true });
    try {
      signal.throwIfAborted();
      const next = await state.iterator.next();
      if (next.done === true) closeRemoteStream(streamId);
      return next.done === true ? { done: true } : { done: false, value: next.value };
    } catch (error) {
      closeRemoteStream(streamId);
      throw error;
    } finally {
      state.reading = false;
      signal.removeEventListener("abort", abort);
    }
  }

  // Open one stream Remote and read its first frame. The roster (`job/list`)
  // repeats the whole visible set, so its first frame is the current snapshot;
  // the adapter never keeps a native subscription the Go protocol cannot
  // address.
  async function firstStreamFrame(namespace, method, args, timeoutMs) {
    const signal = AbortSignal.any([lifetime.signal, AbortSignal.timeout(timeoutMs)]);
    const stream = await root.typertGateway.stream({ namespace, method, args, peer, signal });
    for await (const frame of stream) return frame;
    throw requestError(`${namespace}/${method}-ended`, `Remote stream ${namespace}/${method} ended before its first frame`);
  }

  // Read a bounded snapshot of one `job/follow` generation: the anchor, the
  // output chunks the Host retains, and the terminal status when it arrives
  // before the idle window. A live job's stream has no natural end, so the
  // adapter returns what it has after `idleMs` with `truncated: true`.
  async function boundedJobFollow(args) {
    const signal = AbortSignal.any([lifetime.signal, AbortSignal.timeout(6_000)]);
    const stream = await root.typertGateway.stream({ namespace: "job", method: "follow", args, peer, signal });
    const iterator = stream[Symbol.asyncIterator]();
    const frames = [];
    let bytes = 0;
    let truncated = false;
    const started = Date.now();
    try {
      for (;;) {
        const remaining = 6_000 - (Date.now() - started);
        if (remaining <= 0) { truncated = true; break; }
        const next = await Promise.race([
          iterator.next(),
          new Promise((resolve) => {
            const timer = setTimeout(() => resolve({ idle: true }), Math.min(250, remaining));
            timer.unref?.();
          }),
        ]);
        if (next.idle === true) break;
        if (next.done === true) break;
        frames.push(next.value);
        bytes += Buffer.byteLength(JSON.stringify(next.value));
        if (next.value?.type === "status") break;
        if (frames.length >= 24 || bytes >= 65536) { truncated = true; break; }
      }
    } catch (error) {
      // Frames already read stay useful; only an empty snapshot is a failure.
      if (frames.length === 0) throw error;
      truncated = true;
    } finally {
      try { await iterator.return?.(); } catch { /* The snapshot is already closed. */ }
    }
    return { frames, truncated };
  }

  // The official terminal panel owns one `attach` stream per tab. The Go
  // client speaks request/response per line, so this adapter opens that same
  // stream, assigns the ordered input sequence numbers, and forwards frames as
  // `stream` messages. See packages/api/terminal-controller/src/client/model.ts
  // for the client half of the same protocol.
  async function attachTerminal(sessionId, terminalId, streamId) {
    if (administration) throw requestError("native/wrong-runtime", "Use the owning project runtime for terminals");
    if (typeof streamId !== "string" || !/^[\w-]{1,128}$/u.test(streamId)) fail("invalid terminal stream id");
    if (terminalStreams.has(streamId)) fail("terminal stream is already open");
    if (typeof terminalId !== "string" || !terminalId) fail("terminal id is required");
    if (typeof sessionId !== "string" || !sessionId) fail("sessionId is required");
    const controller = new AbortController();
    const lifetimeSignal = AbortSignal.any([lifetime.signal, controller.signal]);
    const uplink = terminalUplink();
    // Register the placeholder before the first await: a cancel that arrives
    // while the Session or environment lookup is in flight must find this
    // stream and abort it, not open a hold/attach that no one can detach.
    const state = { streamId, controller, uplink, attachment: undefined, info: undefined, detached: false, holdIterator: undefined };
    terminalStreams.set(streamId, state);
    let stream;
    try {
      await assertSession(sessionId);
      const environment = await invoke("terminal", "environment", { agentId: sessionId });
      if (state.detached || controller.signal.aborted) throw requestError("terminal/detached", "Terminal attachment was cancelled");
      state.attachment = new TerminalAttachment({
        send: (command) => uplink.push(command),
        onFailure: (error) => {
          state.failure = error;
          controller.abort(error);
        },
        maxInputBytes: environment?.maxInputBytes,
        maxBufferedBytes: environment?.maxBufferedBytes,
        maxCols: environment?.maxCols,
        maxRows: environment?.maxRows,
      });
      // The retain hold keeps the idle shell from the unattended reclaimer
      // while this window shows it; the official view awaits the same hold
      // before attaching output (client/model.ts:181-191, retention.ts:43-61).
      const hold = await root.typertGateway.stream({
        namespace: "terminal", method: "retain",
        args: { sessionId, id: terminalId }, peer, signal: lifetimeSignal,
      });
      state.holdIterator = hold[Symbol.asyncIterator]();
      const first = await state.holdIterator.next();
      if (first.done) throw requestError("terminal/unavailable", "Terminal hold ended before acknowledgement");
      void (async () => {
        try {
          for (;;) {
            const next = await state.holdIterator.next();
            if (next.done) break;
          }
        } catch (error) {
          if (!lifetimeSignal.aborted) controller.abort(error);
          return;
        }
        if (!lifetimeSignal.aborted) controller.abort(requestError("terminal/unavailable", "Terminal hold ended"));
      })();
      stream = await root.typertGateway.stream({
        namespace: "terminal", method: "attach",
        args: { agentId: sessionId, id: terminalId },
        uplink, peer, signal: lifetimeSignal,
      });
      if (state.detached || controller.signal.aborted) throw requestError("terminal/detached", "Terminal attachment was cancelled");
    } catch (error) {
      terminalStreams.delete(streamId);
      controller.abort(error);
      uplink.end();
      try { await state.holdIterator?.return?.(); } catch { /* The hold is already ending. */ }
      throw error;
    }
    // Await only this attachment: upstream keeps its bounded follower queue,
    // while the shared bridge remains free to read and dispatch other RPCs.
    const emitFrame = (frame) => deliverTerminalFrame(emitStream, { streamId, frame }, lifetimeSignal);
    void (async () => {
      try {
        for await (const frame of stream) {
          if (state.detached) break;
          if (frame.type === "ack") {
            const refusal = state.attachment.acknowledge(frame);
            if (refusal !== undefined && state.info !== undefined) {
              await emitFrame({ type: "state", info: state.info, writable: false });
            }
            continue;
          }
          if (frame.type === "snapshot") {
            state.info = frame.info;
            state.attachment.reset(frame.writable, frame.inputWindow);
          } else if (frame.type === "state") {
            state.info = frame.info;
            state.attachment.update(frame.writable);
          }
          await emitFrame(frame);
        }
        if (!state.detached) await emitStream({ streamId, done: true });
      } catch (error) {
        if (!state.detached) await emitStream({ streamId, done: true, error: terminalFailure(error) });
      } finally {
        state.attachment.close();
        terminalStreams.delete(streamId);
        controller.abort();
        uplink.end();
        try { await state.holdIterator?.return?.(); } catch { /* The hold is already ending. */ }
      }
    })();
    return { streamId };
  }

  function terminalInput(streamId, kind, data, cols, rows) {
    const state = terminalStreams.get(streamId);
    if (state === undefined || state.attachment === undefined) throw requestError("terminal/unavailable", "Terminal attachment is not ready");
    if (kind === "write" || kind === "typed") {
      if (typeof data !== "string") fail("terminal input data is required");
      // Preserve the native input event's source. Terminal-protocol replies
      // never take control; a person's input can take over an agent terminal.
      state.attachment.write(data, kind === "typed");
    } else if (kind === "resize") {
      if (!Number.isSafeInteger(cols) || !Number.isSafeInteger(rows)) fail("terminal dimensions are required");
      state.attachment.resize(cols, rows);
    } else fail("unsupported terminal input");
    return null;
  }

  function detachTerminal(streamId) {
    const state = terminalStreams.get(streamId);
    if (state === undefined) return null;
    state.detached = true;
    state.controller.abort();
    state.uplink.end();
    return null;
  }

  function captureAccountTasks() {
    // Keep the exact Agent objects: a replacement with the same session ID must
    // not become the target of this request. The SDK predicate uses the latest
    // bound request provider, not the currently selected model or UI session.
    return root.agents.list().filter(isRunningAccountTask);
  }

  async function waitAccountTasks(captured, operation) {
    lifetime.signal.throwIfAborted();
    if (operation) trace.waiting(operation);
    let onAbort;
    try {
      await Promise.race([
        Promise.all(captured.map((agent) => {
          const idle = agent.whenIdle();
          return operation ? idle.then(() => trace.idle(operation, agent)) : idle;
        })),
        new Promise((_, reject) => {
          onAbort = () => reject(lifetime.signal.reason);
          lifetime.signal.addEventListener("abort", onAbort, { once: true });
          if (lifetime.signal.aborted) onAbort();
        }),
      ]);
    } finally {
      if (onAbort) lifetime.signal.removeEventListener("abort", onAbort);
    }
  }

  async function inspectQuit(signal = lifetime.signal) {
    signal.throwIfAborted();
    const agents = root.agents.list();
    const queuedAgents = agents.filter((agent) => {
      const inbox = agent.inbox;
      return (inbox?.nextTurn?.length ?? 0) > 0 || (inbox?.nextStep?.length ?? 0) > 0;
    });
    const activeAgent = agents.some((agent) => agent.status === "running");
    // The pinned gateway retains unanswered Host interactions in this Map.
    const pendingInteractions = root.typertGateway.pendingRemoteEvents.size > 0;
    const jobs = root.get("jobs");
    const activeJob = jobs !== undefined && agents.some((agent) =>
      jobs.list(agent.session.id).some((job) => job.status === "running" || job.status === "stopping"));
    const schedule = root.get("schedule");
    const activeSchedules = schedule === undefined ? 0 : (await schedule.list({ active: true, limit: 1 })).total;
    signal.throwIfAborted();
    return {
      activeTasks: activeAgent || queuedAgents.length > 0 || pendingInteractions || activeJob,
      scheduledTasks: activeSchedules > 0,
    };
  }

  async function exportSession(sessionId, format, outputPath, includeDescendants = false, signal = lifetime.signal) {
    if (administration) throw requestError("native/wrong-runtime", "Session export requires the owning project runtime");
    if (typeof sessionId !== "string" || sessionId.length === 0 || !["head", "markdown", "zip"].includes(format)) fail("invalid session export request");
    if (format !== "head" && (typeof outputPath !== "string" || !isAbsolute(outputPath))) fail("export output path must be absolute");
    if (typeof includeDescendants !== "boolean") fail("includeDescendants must be a boolean");
    const {
      sessionLogExportDeps, flushLiveSessionLog, readSessionLogText,
      streamSessionLogZip, sessionLogZipFilename,
      DEFAULT_SESSION_LOG_COMPRESSION_LEVEL,
    } = await import(officialModule(runtimeRoot, "dsh-session-log-export"));
    if (format === "head") return { filename: sessionLogZipFilename(sessionId), path: "" };
    const deps = sessionLogExportDeps(root);
    let committed = false;
    try {
      signal.throwIfAborted();
      if (format === "markdown") {
        if (deps.sessionQuery === undefined) throw requestError("session-export/unavailable", "Session query service is unavailable");
        const snapshot = await deps.sessionQuery.readSession(sessionId);
        signal.throwIfAborted();
        const metadata = await deps.sessionPersistence?.stat(sessionId, { signal });
        signal.throwIfAborted();
        const markdown = formatSessionMarkdown(snapshot.events, metadata?.location?.path);
        await pipeline(Readable.from([markdown]), createWriteStream(outputPath, { flags: "wx", mode: 0o600 }), { signal });
        committed = true;
        return { filename: sessionId + ".md", path: outputPath };
      }
      if (deps.sessionQuery === undefined || deps.sessionPersistence === undefined || deps.attachments === undefined) {
        throw requestError("session-export/unavailable", "Session log export services are unavailable");
      }
      const ready = { sessionQuery: deps.sessionQuery, sessionPersistence: deps.sessionPersistence, attachments: deps.attachments, sessions: deps.sessions };
      await flushLiveSessionLog(deps, sessionId, signal);
      const rootContent = await readSessionLogText(deps.sessionPersistence, sessionId, signal);
      signal.throwIfAborted();
      if (rootContent === undefined) throw requestError("session/not-found", "Session not found");
      const stream = streamSessionLogZip(ready, rootContent, sessionId, includeDescendants, DEFAULT_SESSION_LOG_COMPRESSION_LEVEL, signal);
      await pipeline(Readable.fromWeb(stream), createWriteStream(outputPath, { flags: "wx", mode: 0o600 }), { signal });
      committed = true;
      return { filename: sessionLogZipFilename(sessionId), path: outputPath };
    } finally {
      if (!committed && format !== "head") await fs.rm(outputPath, { force: true }).catch(() => {});
    }
  }

  return {
    attachTerminal,
    terminalInput,
    detachTerminal,
    inspectQuit,
    exportSession,
    promptChild(request, signal = lifetime.signal) { return invoke("subagents", "prompt", { request }, signal); },
    async quiesceAccountTasks(requestId) {
      lifetime.signal.throwIfAborted();
      const captured = captureAccountTasks();
      const operation = trace?.begin(requestId, captured);
      try {
        for (const agent of captured) {
          trace?.agentRecord("cancel-before", operation, agent);
          agent.cancel({ kind: "hook", reason: "native/account-sign-out-preparation" }, { keepInbox: true });
          trace?.agentRecord("cancel-after", operation, agent);
        }
        // Cancellation admission is not settlement. Keep the grant intact until
        // these exact account tasks have drained; unrelated providers stay live.
        await waitAccountTasks(captured, operation);
        trace?.record("quiesce-fulfilled", operation);
        return { quiesced: true };
      } catch (error) {
        trace?.record("quiesce-rejected", operation, { lifetimeAborted: lifetime.signal.aborted });
        throw error;
      } finally {
        if (operation) trace.end(operation);
      }
    },
    async close() {
      for (const streamId of remoteStreams.keys()) closeRemoteStream(streamId);
      for (const state of terminalStreams.values()) {
        state.detached = true;
        state.controller.abort();
        state.uplink.end();
      }
      terminalStreams.clear();
      lifetime.abort();
      await hostRefresh?.close();
      await optional.dispose();
      await accountNotices?.done;
      trace?.closing();
      try { await peer.dispose(); }
      finally { trace?.close(); }
    },
    // Keep the role local to this request. Concurrent session operations and
    // management writes share one profile, never a mutable permission flag.
    async call(service, method, values, signal = lifetime.signal, asAdmin = administration) {
      if (typeof service !== "string" || typeof method !== "string" || service.includes("/") || method.includes("/")) fail("invalid service or method");
      if (service === "nativeOptional") {
        if (lifetime.signal.aborted) throw requestError("native/closed", "The native Host is closed");
        signal?.throwIfAborted();
        if (method === "refresh") {
          methodsArgs([], values ?? []);
          if (hostRefresh === undefined) throw requestError("native/unavailable", "The project Host does not own a managed profile");
          const result = await hostRefresh.schedule(true);
          if (result?.restartReason !== undefined) throw requestError("native/restart-required", String(result.restartReason));
          return { refreshed: true, warnings: result?.warnings ?? [] };
        }
        const args = methodsArgs(["request"], values ?? []);
        return optional.handle(method, args.request, signal);
      }
      const endpoint = `${service}/${method}`;
      const params = routes.get(endpoint);
      if (!params) throw requestError("native/method-not-allowed", "This SDK operation is not available in the native adapter");
      const args = methodsArgs(params, values ?? []);
      if (managed && !asAdmin) {
        // The administrator owns global writes, not an arbitrary project's Go
        // caller. The installed model selector still owns its SDK-side default.
        if (["settings", "llm", "pluginManager", "pluginMarket"].includes(service) ||
            (service === "credentials" && method !== "describe") ||
            (service === "account" && !["hasRunningAccountTasks", "signOut"].includes(method))) {
          throw requestError("native/wrong-runtime", "Use the application administration runtime for this operation");
        }
      }
      if (asAdmin && (service === "schedule" || service === "subagents" || service === "terminal" || ["session/selectModel", "permissionPresets/select", "agentPresets/select"].includes(endpoint))) {
        throw requestError("native/wrong-runtime", "Use the owning project runtime for this operation");
      }
      if (asAdmin && ["job/list", "job/kill", "job/follow", "workspaceChanges/summary", "workspaceChanges/diff"].includes(endpoint)) {
        throw requestError("native/wrong-runtime", "Use the owning project runtime for this operation");
      }
      if (asAdmin && service === "fileUploads") {
        throw requestError("native/wrong-runtime", "Use the owning project runtime for this operation");
      }
      if (endpoint.startsWith("terminal/")) {
        const id = args.agentId ?? args.sessionId;
        if (typeof id !== "string" || !id) fail("sessionId is required");
        await assertSession(id);
      }
      if (endpoint === "permissionPresets/select" || endpoint === "agentPresets/select" || endpoint === "subagents/listChildren" ||
          endpoint === "session/selectModel" || endpoint === "commands/list" || endpoint === "commands/execute" || endpoint === "sessionFeedback/record" ||
          endpoint.startsWith("messageFeedback/") || endpoint === "job/list" || endpoint === "job/kill" || endpoint === "job/follow" ||
          endpoint.startsWith("workspaceChanges/") || endpoint === "workspaceFiles/search" || endpoint === "fileUploads/upload" || endpoint === "fileUploads/uploadImage") {
        const id = args.sessionId ?? args.agentId ?? args.parentSessionId ?? args.request?.sessionId;
        if (typeof id !== "string" || !id) fail("sessionId is required");
        // assertSession resolves the recorded direct-parent address itself, so a
        // child Session stays readable through its validated open-subagent path.
        await assertSession(id);
      }
      switch (endpoint) {
        case "session/modelCatalog":
        case "session/initializeDefaultModel": {
          // 0.3 moved both methods to the settings controller. Resolve the
          // route before invoking it, never retry a failed write as a fallback.
          const moved = method === "modelCatalog" ? "catalog" : method;
          try {
            root.typertGateway.resolveDescriptor("models", moved, "models/" + moved);
          } catch (error) {
            if (error?.code !== "gateway/invocation-unavailable") throw error;
            return invoke(service, method, args, signal);
          }
          return invoke("models", moved, args, signal);
        }
        case "remote/describe":
          return describeRemote(args.request);
        case "remote/invoke":
          return invokePositional(args.envelope, signal);
        case "remote/streamOpen":
          return openRemoteStream(args.request, signal);
        case "remote/streamNext":
          return nextRemoteStream(args.streamId, signal);
        case "remote/streamSend":
          remoteStreamState(args.streamId).uplink.push(args.value);
          return null;
        case "remote/streamEnd":
          remoteStreamState(args.streamId).uplink.end();
          return null;
        case "remote/streamClose":
          closeRemoteStream(args.streamId, args.reason?.value, Object.hasOwn(args, "reason"));
          return null;
        case "account/capabilities":
          return accountNotices?.capabilities() ?? null;
        case "account/getNotifications":
        case "account/getNotificationContent":
        case "account/reportNotificationEvent": {
          if (!accountNotices) throw requestError("native/wrong-runtime", "Use the account administration runtime");
          return accountNotices.call(method, params.map(name => args[name]));
        }
        case "session/fork": {
          if (asAdmin) throw requestError("native/wrong-runtime", "Use the owning project runtime for this operation");
          const request = args.request;
          if (!request || typeof request !== "object" || Array.isArray(request)) fail("session/fork requires a request object");
          if (typeof request.sessionId !== "string" || !request.sessionId) fail("sessionId is required");
          if (request.atSeq !== undefined && !Number.isSafeInteger(request.atSeq)) fail("atSeq must be an integer");
          if (request.allowMigration !== undefined && typeof request.allowMigration !== "boolean") fail("allowMigration must be a boolean");
          // The cut source must be a Session this project owns; a child Session
          // stays reachable only through its validated parent address.
          await assertSession(request.sessionId);
          // The gateway descriptor takes the whole fork request as one field
          // named `request`; a flat object is rejected as arguments-invalid.
          const result = await invoke("session", "fork", { request });
          // The installed remote reports a refused cut as `{ ok: false, error }`
          // instead of throwing (client.js:3370-3390), so raise its own code and
          // keep the official `session/fork-unavailable` / `migration-required`
          // taxonomy visible to the shell.
          if (result && result.ok === false) {
            throw requestError(result.error?.code ?? "session/fork-failed", result.error?.message ?? "Session fork failed");
          }
          return result?.value ?? result;
        }
        case "session/search": {
          if (asAdmin) throw requestError("native/wrong-runtime", "Use the owning project runtime for this operation");
          const request = args.request;
          if (!request || typeof request !== "object" || Array.isArray(request)) fail("session/search requires a request object");
          if (typeof request.query !== "string" || !request.query.trim()) fail("query is required");
          const result = await invoke("session", "search", { request: { query: request.query } }, signal);
          if (result && result.ok === false) {
            throw requestError(result.error?.code ?? "session/search-failed", result.error?.message ?? "Session search failed");
          }
          return result?.value ?? result ?? { items: [], hasMore: false };
        }
        case "workspaceFiles/search": {
          if (asAdmin) throw requestError("native/wrong-runtime", "Use the owning project runtime for this operation");
          const request = args.request;
          if (!request || typeof request !== "object" || Array.isArray(request)) fail("workspaceFiles/search requires a request object");
          if (typeof request.sessionId !== "string" || !request.sessionId) fail("sessionId is required");
          if (typeof request.query !== "string" || !request.query.trim()) fail("query is required");
          if (!Array.isArray(request.excludedPaths) || request.excludedPaths.some(path => typeof path !== "string")) fail("excludedPaths must be an array of strings");
          if (typeof request.includeHidden !== "boolean") fail("includeHidden must be a boolean");
          if (typeof request.respectGitignore !== "boolean") fail("respectGitignore must be a boolean");
          const { sessionId, ...searchRequest } = request;
          return invoke("workspaceFiles", "search", { workspaceFileScopeId: sessionId, request: searchRequest }, signal);
        }
        case "account/signOut":
          // The installed operation revokes the shared grant immediately and
          // lets this tree's signed-out hook cancel its account work; it never
          // waits for those tasks to settle. Keep that exact behavior so a slow
          // transport cannot hold the confirmation dialog open.
          break;
        case "llm/discoverModels": {
          if (typeof args.settingsNs !== "string" || !args.settingsNs) fail("settingsNs is required");
          args.request = modelDiscoveryRequest(root, args.settingsNs, args.request);
          return invoke(service, method, args, AbortSignal.any([lifetime.signal, AbortSignal.timeout(20_000)]));
        }
        case "account/startSignIn":
          if (!asAdmin) throw requestError("native/wrong-runtime", "Open the app account settings to sign in");
          args.callbackOrigin = await callbackOrigin();
          args.loginSource = "desktop";
          break;
        case "fileUploads/upload": {
          if (typeof args.data !== "string" || !args.data) fail("file data is required");
          const bytes = Buffer.from(args.data, "base64");
          return root.fileUploads.uploadStream({
            sessionId: args.sessionId,
            ...(args.name === undefined ? {} : { name: args.name }),
            data: { async *[Symbol.asyncIterator]() { yield bytes; } },
            signal,
          });
        }
        case "fileUploads/uploadImage": {
          if (typeof args.data !== "string" || !args.data) fail("image data is required");
          if (typeof args.mediaType !== "string" || !args.mediaType) fail("mediaType is required");
          const bytes = Buffer.from(args.data, "base64");
          return root.fileUploads.uploadImageStream({
            sessionId: args.sessionId,
            mediaType: args.mediaType,
            ...(args.name === undefined ? {} : { name: args.name }),
            data: { async *[Symbol.asyncIterator]() { yield bytes; } },
            signal,
          });
        }
        case "pluginManager/setPluginEnabled": {
          if (args.enabled === false) {
            const entry = [...root.loader.entries()].find((row) => row.id === args.id);
            if (protectedRows.has(entry?.options?.id)) throw requestError("plugin/required", "This native host service is required");
          }
          break;
        }
        case "pluginManager/setBundleEnabled":
        case "pluginManager/removeBundle":
          if (args.name === "@deepseek-ai/dsh-base" && args.enabled !== true) throw requestError("plugin/required", "The official base bundle is required");
          break;
        case "permissionPresets/select": {
          const presets = root.permissionPresets;
          if (!presets.names.includes(args.preset)) fail("unknown permission preset");
          const resolved = await root.sessionController.resolveAgent(args.sessionId);
          if (!resolved.agent) throw requestError("session/not-found", "The selected session is unavailable");
          presets.set(resolved.agent.session, args.preset);
          return { currentValue: presets.current(resolved.agent.session) };
        }
        case "subagents/listChildren":
          return root.subagents.listChildren(args.parentSessionId, lifetime.signal);
        case "sessionFeedback/record": {
          // The official Remote writes to a live Session (`ctx.sessions.get`,
          // command-feedback/src/index.ts:141-150), and the Web client's open
          // Session is live because its controller resolved the Agent. This
          // adapter reads history without activating one, so resolve first: the
          // record path is the same official service after that.
          const sessionId = args.request?.sessionId;
          if (typeof sessionId !== "string" || !sessionId) fail("sessionId is required");
          const resolved = await root.sessionController.resolveAgent(sessionId);
          if (resolved.error) throw resolved.error;
          break;
        }
        case "job/list":
          return firstStreamFrame("job", "list", args, 5_000);
        case "job/follow":
          return boundedJobFollow(args);
        case "workspaceChanges/summary": {
          if (!Number.isSafeInteger(args.seq) || args.seq < 1) fail("a positive event sequence is required");
          const changes = root.get("workspaceChanges");
          if (!changes) throw requestError("native/method-not-allowed", "This runtime did not mount the workspace changes projection");
          return changes.summary(args.sessionId, args.seq) ?? null;
        }
        case "workspaceChanges/diff": {
          if (!Number.isSafeInteger(args.seq) || args.seq < 1) fail("a positive event sequence is required");
          if (!Number.isSafeInteger(args.index) || args.index < 0) fail("a non-negative file index is required");
          const changes = root.get("workspaceChanges");
          if (!changes) throw requestError("native/method-not-allowed", "This runtime did not mount the workspace changes projection");
          return (await changes.diff(args.sessionId, args.seq, args.index, lifetime.signal)) ?? null;
        }
        default:
          break;
      }
      if (endpoint === "actionCards/act" || endpoint === "actionCards/view" || endpoint === "pluginRecommendations/describe") {
        if (asAdmin) throw requestError("native/wrong-runtime", "Use the owning project runtime for this operation");
        await assertSession(args.sessionId);
        // The official service expects an Agent, while the legacy native
        // fallback expects a Session id. The Gateway owns that lookup. Keep
        // the card's Host-view identity opaque: rc.5 uses a propose_action
        // ToolCallId, while alpha.2+ uses the assistant message's ActionCardId.
        // The descriptor chooses the wire name; it does not convert identities.
        let official = false;
        try {
          const remote = method === "view" ? "act" : method;
          root.typertGateway.resolveDescriptor(service, remote, service + "/" + remote);
          official = true;
        } catch (error) {
          if (error?.code !== "gateway/invocation-unavailable") throw error;
        }
        if (official) {
          if (method === "view") {
            // `view` is an in-process projection read, not a Remote method.
            // Its official receiver takes a prepared Session, never an id.
            const resolved = await root.sessionController.resolveAgent(args.sessionId);
            if (resolved.error) throw resolved.error;
            return root.get("actionCards").view(resolved.agent.session);
          }
          const positional = method === "describe" ? [args.cardId] : [args.cardId, args.verb];
          if (Object.hasOwn(args, "payload")) positional.push(args.payload);
          return invokePositional({ namespace: service, method,
            context: { name: "agent", identity: args.sessionId }, args: positional }, signal);
        }
      }
      if (nativeServices.has(service)) {
        const administrationOnly = service === "connectorAccounts";
        if (asAdmin !== administrationOnly) {
          throw requestError("native/wrong-runtime", "Use the owning project runtime for this operation");
        }
        const mounted = root.get(service);
        if (!mounted || typeof mounted[method] !== "function") {
          throw requestError("native/method-not-allowed", "This runtime did not mount the " + service + " service");
        }
        // The gateway takes descriptor-named arguments; the mounted service is
        // plain JavaScript and takes the same values positionally.
        const positional = params.map((name) => args[name.replace(/\?$/, "")]);
        while (positional.length > 0 && positional[positional.length - 1] === undefined) positional.pop();
        const revision = hostRefresh?.revision;
        const value = await mounted[method](...positional);
        if (hostRefresh && hostRefresh.revision !== revision) await hostRefresh.flush();
        return value;
      }
      // Same dispatcher, descriptor validation and context bindings as the
      // official client. The peer is in-process and reachable only by stdin.
      return invoke(service, method, args, signal);
    },
  };
}
