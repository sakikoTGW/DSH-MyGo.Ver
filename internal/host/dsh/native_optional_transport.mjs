/** Native carrier for the official optional-feature Fetch routes. No HTTP listener. */
import { randomUUID } from "node:crypto";
import { open } from "node:fs/promises";
import { Readable } from "node:stream";
import { createNativeLiveShareAuth } from "./native_liveshare_auth.mjs";

const UPLOAD_PATH = "/api/deepseek-chat-import/archive";
const ACCOUNT_PATH = "/api/deepseek-chat-import/account";
const ORIGIN = "http://127.0.0.1";
const LOGIN_ROUTES = new Map([
  ["ownerLoginStart", "/api/liveshare.ownerLoginStart"],
  ["ownerLoginRedeem", "/api/liveshare.ownerLoginRedeem"],
  ["ownerLoginCancel", "/api/liveshare.ownerLoginCancel"],
]);
const LINE_LIMIT = 1024 * 1024;

function failure(code, message) { return Object.assign(new Error(message), { code }); }
function requestObject(value) {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw failure("native/bad-request", "An object request is required");
  return value;
}

export function createNativeOptionalTransport(root, { peer, runtimeRoot, signal: lifetime }) {
  const auth = createNativeLiveShareAuth(root, { peer, runtimeRoot, signal: lifetime });
  const imports = new Map();
  let starting = false;
  let disposed = lifetime?.aborted === true;
  const connection = () => {
    if (disposed) throw failure("native/closed", "The optional-feature carrier is closed");
    const service = root.get("connection");
    if (typeof service?.createSharedFetchHandler !== "function") throw failure("native/feature-disabled", "Enable the official optional feature and restart the Host before using it");
    return service;
  };
  const fetchRoute = (request) => connection().createSharedFetchHandler("/api").fetch(request, peer);
  const wake = (state) => { state.wake?.(); state.wake = undefined; };
  function push(state, frame) {
    // Progress is a snapshot. Retaining the latest snapshot bounds memory when
    // the window is busy; the official final outcome is always retained.
    if (["progress", "download"].includes(frame.type) && state.frames.at(-1)?.type === frame.type) state.frames[state.frames.length - 1] = frame;
    else state.frames.push(frame);
    wake(state);
  }
  async function consume(state, handle, { workspaceId, client }) {
    let reader;
    try {
      const target = new URL(handle ? UPLOAD_PATH : ACCOUNT_PATH, ORIGIN);
      if (handle) target.searchParams.set("workspaceId", workspaceId);
      const payload = handle ? {
        headers: { "content-type": "application/octet-stream", "content-length": String(state.bytes) },
        body: Readable.toWeb(handle.createReadStream({ autoClose: true, signal: state.abort.signal })), duplex: "half",
      } : {
        headers: { "content-type": "application/json" }, body: JSON.stringify({ workspaceId, client }),
      };
      const response = await fetchRoute(new Request(target, { method: "POST", ...payload, signal: state.abort.signal }));
      if (!response.ok) {
        await response.body?.cancel();
        throw failure("native/import-http", `Official archive route returned HTTP ${response.status}`);
      }
      if (!response.headers.get("content-type")?.toLowerCase().startsWith("application/x-ndjson")) {
        await response.body?.cancel();
        throw failure("native/import-protocol", "The official archive route did not return its progress stream");
      }
      reader = response.body?.getReader();
      if (!reader) throw failure("native/import-protocol", "The archive route returned no body");
      const stop = () => { reader.cancel(state.abort.signal.reason).catch(() => {}); };
      state.abort.signal.addEventListener("abort", stop, { once: true });
      try {
        const decoder = new TextDecoder("utf-8", { fatal: true });
        let pending = "", outcome = false;
        const accept = (line) => {
          if (!line.trim()) return;
          if (line.length > LINE_LIMIT || outcome) throw failure("native/import-protocol", "Invalid official import stream framing");
          const frame = JSON.parse(line);
          if (frame.type === "progress" && Number.isSafeInteger(frame.done) && Number.isSafeInteger(frame.total) && frame.done >= 0 && frame.total >= frame.done) push(state, frame);
          else if (!handle && frame.type === "export" && ["requesting", "waiting"].includes(frame.state)) push(state, frame);
          else if (!handle && frame.type === "download" && Number.isSafeInteger(frame.received) && frame.received >= 0 &&
            (frame.total === null || (Number.isSafeInteger(frame.total) && frame.total >= frame.received))) push(state, frame);
          else if (frame.type === "outcome" && typeof frame.outcome?.ok === "boolean") { outcome = true; push(state, frame); }
          else throw failure("native/import-protocol", "Invalid official import stream frame");
        };
        for (;;) {
          const chunk = await reader.read();
          if (chunk.done) { pending += decoder.decode(); break; }
          pending += decoder.decode(chunk.value, { stream: true });
          let end;
          while ((end = pending.indexOf("\n")) !== -1) { accept(pending.slice(0, end)); pending = pending.slice(end + 1); }
          if (pending.length > LINE_LIMIT) throw failure("native/import-protocol", "The official import stream line is too large");
        }
        if (pending) accept(pending);
        if (!outcome && !state.abort.signal.aborted) throw failure("native/import-incomplete", "Import ended before an official outcome was received");
      } finally { state.abort.signal.removeEventListener("abort", stop); }
    } catch (error) {
      if (!state.abort.signal.aborted) push(state, { type: "failure", error: { code: error?.code ?? "native/import-failed", message: error instanceof Error ? error.message : String(error) } });
    } finally {
      await reader?.cancel().catch(() => {});
      reader?.releaseLock();
      await handle?.close().catch(() => {});
      state.closed = true;
      wake(state);
    }
  }
  async function start(input, signal) {
    if (starting || [...imports.values()].some((state) => !state.closed)) throw failure("native/import-busy", "Another archive import is running");
    starting = true;
    try { return await startClaimed(input, signal); }
    finally { starting = false; }
  }
  async function startClaimed(input, signal) {
    const account = input.account === true;
    if (typeof input.workspaceId !== "string" || !input.workspaceId) throw failure("native/bad-request", "workspaceId is required");
    if (account) {
      if (input.filePath !== undefined) throw failure("native/bad-request", "Select a single import source");
      requestObject(input.client);
    } else if (typeof input.filePath !== "string" || !input.filePath) throw failure("native/bad-request", "filePath is required");
    connection();
    signal?.throwIfAborted();
    // Limits come from the enabled official service, including user overrides.
    const limits = await root.typertGateway.invoke({ namespace: "deepseekChatImport", method: "limits", args: {}, peer, signal });
    const maximum = limits?.maxUploadBytes;
    if (!Number.isSafeInteger(maximum) || maximum <= 0) throw failure("native/import-limits", "The official import service returned invalid upload limits");
    if (account && limits.account !== true) throw failure("native/feature-disabled", "Account import is unavailable");
    const handle = account ? undefined : await open(input.filePath, "r");
    try {
      const stat = await handle?.stat();
      if (stat && !stat.isFile()) throw failure("native/import-source", "Select an archive file");
      if (stat && stat.size > maximum) throw failure("native/import-too-large", `The archive exceeds the official ${maximum} byte upload limit`);
      signal?.throwIfAborted();
      connection();
      const id = randomUUID();
      const state = { id, bytes: stat?.size ?? 0, abort: new AbortController(), frames: [], closed: false, reading: false };
      // A bounded retained history allows a late UI response to collect its outcome.
      for (const [oldId, old] of imports) if (imports.size >= 8 && old.closed) imports.delete(oldId);
      imports.set(id, state);
      state.task = consume(state, handle, input);
      return { importId: id, bytes: state.bytes, maxUploadBytes: maximum };
    } catch (error) { await handle?.close().catch(() => {}); throw error; }
  }
  async function next(input, signal) {
    const state = imports.get(input.importId);
    if (!state) throw failure("native/import-not-found", "No archive import has this id");
    if (state.reading) throw failure("native/import-reader", "An archive import can have only one pending progress read");
    state.reading = true;
    try {
      signal?.throwIfAborted();
      if (!state.closed && state.frames.length === 0) await new Promise((resolve, reject) => {
        let timer;
        const cleanup = () => { clearTimeout(timer); signal?.removeEventListener("abort", abort); state.wake = undefined; };
        const abort = () => { cleanup(); reject(signal.reason); };
        state.wake = () => { cleanup(); resolve(); };
        signal?.addEventListener("abort", abort, { once: true });
        timer = setTimeout(state.wake, 20_000);
        timer.unref?.();
        if (signal?.aborted) abort();
      });
      const frames = state.frames.splice(0);
      const closed = state.closed;
      if (closed) imports.delete(state.id);
      return { frames, closed, cancelled: state.abort.signal.aborted };
    } finally { state.reading = false; }
  }
  async function cancel(input) {
    const state = imports.get(input.importId);
    if (!state) return { cancelled: false };
    state.abort.abort(failure("native/import-cancelled", "Archive import was cancelled"));
    await state.task;
    imports.delete(state.id);
    return { cancelled: true };
  }
  function dispose() {
    disposed = true;
    for (const state of imports.values()) state.abort.abort(failure("native/closed", "The Host was closed"));
  }
  lifetime?.addEventListener("abort", dispose, { once: true });
  return {
    async handle(method, value, signal) {
      const input = requestObject(value);
      if (method === "ownerLoginPage") return auth.open();
      if (method === "importStart") return start(input, signal);
      if (method === "importNext") return next(input, signal);
      if (method === "importCancel") return cancel(input);
      const path = LOGIN_ROUTES.get(method);
      if (path) {
        const response = await fetchRoute(new Request(new URL(path, ORIGIN), {
          method: "POST", headers: { "content-type": "application/json", origin: ORIGIN },
          body: JSON.stringify(input), signal,
        }));
        const text = await response.text();
        if (text.length > LINE_LIMIT) throw failure("native/feature-protocol", "The official feature response is too large");
        const value = JSON.parse(text);
        if (!response.ok) throw failure(`liveshare/${value.error ?? "request-failed"}`, value.reason ?? value.error ?? `HTTP ${response.status}`);
        return value;
      }
      throw failure("native/method-not-allowed", "Unknown optional-feature operation");
    },
    async dispose() { dispose(); await Promise.allSettled([...imports.values()].map((state) => state.task)); imports.clear(); await auth.dispose(); lifetime?.removeEventListener("abort", dispose); },
  };
}
