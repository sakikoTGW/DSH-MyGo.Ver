/**
 * Host-owned implementation of the official Session reading service.
 *
 * The native profile owns the same in-memory records as the official Host
 * service keeps (packages/client/ui-session-status/src/index.ts): a turn that
 * ends while this Host serves the Session raises the reminder, explicit marks
 * replace it, and an automatic acknowledgement only advances the read turn.
 * Records are reset when the service reloads.
 */
export function installNativeSessionStatus(root, { followers: transcriptFollowers, emitEvent } = {}) {
  if (!root || typeof root.on !== "function") throw new TypeError("sessionStatus requires a Host Context");

  const emptyRecord = { completedTurn: 0, failed: false, readTurn: 0, manualUnread: false };
  const records = new Map();
  const followers = new Set();
  let closing = false;

  const error = (code, message, details) => Object.assign(new Error(message), { code, details });
  const unavailable = (cause) => error(
    "session-status/unavailable",
    "Reading state could not be updated. Try the operation again; reload the page if synchronization is unavailable.",
    undefined,
  );
  const assertOpen = () => {
    if (closing) throw error("session-status/unavailable", "Session status service is closing");
  };
  const view = (sessionId, record) => ({
    sessionId, completedTurn: record.completedTurn, failed: record.failed,
    readTurn: record.readTurn, manualUnread: record.manualUnread,
  });
  const allowed = (sessionId) => {
    const access = root.get?.("remoteAccess") ?? root.remoteAccess;
    return !access || access.allows({ kind: "session", id: sessionId });
  };
  const wake = (follower) => {
    const resolve = follower.wake;
    follower.wake = undefined;
    resolve?.();
  };
  const publish = (state) => {
    for (const follower of followers) follower.frames.push({ type: "changed", state });
    for (const follower of followers) wake(follower);
  };
  const complete = (sessionId, turn, failed) => {
    const next = { ...(records.get(sessionId) ?? emptyRecord), completedTurn: turn, failed };
    records.set(sessionId, next);
    publish(view(sessionId, next));
  };
  const onSessionEvent = (session, event) => {
    if (event?.type !== "turn/end" && event?.type !== "turn/start") return;
    const sessionId = session?.id;
    const turn = event.data?.turn;
    if (typeof sessionId !== "string" || !sessionId || !Number.isSafeInteger(turn) || turn < 1) return;
    // A catalog can say "running" long after a scheduled turn ends. Forward
    // both edges without subscribing to its transcript or creating a read mark.
    if (event.type === "turn/start") {
      if (emitEvent && !transcriptFollowers?.has(sessionId) && allowed(sessionId)) {
        emitEvent({ type: "native/session-start", sessionId, raw: { data: { turn } } });
      }
      return;
    }
    const kind = event.data?.reason?.kind;
    complete(sessionId, turn, kind === "error");
    // Sessions never opened here have no transcript follower. Forward
    // just the live outcome, subject to the same access filter as snapshot.
    if (emitEvent && !transcriptFollowers?.has(sessionId) && allowed(sessionId)) {
      emitEvent({ type: "native/session-result", sessionId, raw: {
        data: { turn, reason: { kind: typeof kind === "string" ? kind : "" } },
      } });
    }
  };

  const unlisten = root.on("session/event", onSessionEvent);

  const service = {
    /**
     * Read one Session's record, or undefined when this Host owns no record yet.
     * @param sessionId - Session identity.
     */
    read(sessionId) {
      assertOpen();
      const record = records.get(sessionId);
      return record === undefined ? undefined : view(sessionId, record);
    },
    /**
     * Adapter read of the same records the official follow baseline carries; the
     * native shell asks once per sidebar refresh instead of holding a stream.
     */
    snapshot() {
      assertOpen();
      return { items: [...records].filter(([id]) => allowed(id)).map(([id, record]) => view(id, record)) };
    },
    /**
     * Mark one Session: an explicit reminder, or the read position observed by
     * the Client. A Session this Host never served still has to exist on disk.
     * @param sessionId - Session identity.
     * @param action - explicit reminder ('unread') or a read position ('read'/'acknowledge').
     */
    async mark(sessionId, action) {
      assertOpen();
      if (typeof sessionId !== "string" || !sessionId || !action || typeof action !== "object") {
        throw error("native/bad-request", "sessionStatus mark requires a Session id and action");
      }
      const sessions = root.get?.("sessions") ?? root.sessions;
      const live = sessions?.get?.(sessionId);
      if (live === undefined) {
        const persistence = root.get?.("sessionPersistence") ?? root.sessionPersistence;
        let exists;
        try {
          exists = await persistence.stat(sessionId) !== undefined;
        } catch (cause) {
          throw unavailable(cause);
        }
        assertOpen();
        if (!exists) throw error("session-status/not-found", "Session no longer exists", { sessionId });
      }
      const record = records.get(sessionId) ?? emptyRecord;
      let manualUnread;
      let readTurn;
      if (action.type === "unread") {
        manualUnread = true;
        readTurn = record.readTurn;
      } else if ((action.type === "read" || action.type === "acknowledge") &&
          Number.isSafeInteger(action.throughTurn) && action.throughTurn >= 0) {
        manualUnread = action.type === "acknowledge" ? record.manualUnread : false;
        readTurn = Math.max(record.readTurn, Math.min(action.throughTurn, record.completedTurn));
      } else {
        throw error("native/bad-request", "sessionStatus mark action is invalid");
      }
      const next = { ...record, manualUnread, readTurn };
      records.set(sessionId, next);
      publish(view(sessionId, next));
    },
    /**
     * Follow accessible reading records; every generation starts with a baseline.
     * @param signal - generation cancellation.
     */
    async *follow(signal) {
      assertOpen();
      signal?.throwIfAborted();
      const follower = { frames: [], wake: undefined };
      const onAbort = () => wake(follower);
      signal?.addEventListener("abort", onAbort, { once: true });
      followers.add(follower);
      try {
        yield { type: "baseline", items: service.snapshot().items };
        while (!closing && !signal?.aborted) {
          const frame = follower.frames.shift();
          if (frame !== undefined) {
            if (allowed(frame.state.sessionId)) yield frame;
          } else await new Promise((resolve) => { follower.wake = resolve; });
        }
      } finally {
        signal?.removeEventListener("abort", onAbort);
        followers.delete(follower);
      }
    },
    close() {
      if (closing) return;
      closing = true;
      if (typeof unlisten === "function") unlisten();
      records.clear();
      for (const follower of followers) wake(follower);
      followers.clear();
    },
  };
  return service;
}
