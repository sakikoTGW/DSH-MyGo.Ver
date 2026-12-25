/**
 * Official runtime APIs that moved between installed DSH releases.
 *
 * Every helper prefers the API the installed runtime exports. When a release
 * removed it, the helper performs the same reads the removed official code
 * performed, so 0.2.1 behavior is unchanged and later runtimes return the same
 * values. Record each entry in docs/dsh-overlay.md.
 */
import { readFileSync } from "node:fs";
import { createHash } from "node:crypto";
import { createRequire } from "node:module";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { installedPackageDir, officialModule } from "./native_profile.mjs";

// 0.2.2 forks keep the inherited cut but no longer carry parentSession.
// Backport only the inherited-delivery rule to the audited 0.2.1 reader.
// Leave both the installed module and all Session files byte-for-byte intact.
// Never rename a delivery to the child: that would advance its upload cursor.
export async function prepareForkReader(runtimeRoot) {
  const anchor = join(runtimeRoot, "node_modules", "@deepseek-ai", "dsh", "package.json");
  if (JSON.parse(readFileSync(anchor, "utf8")).version !== "0.2.1-rc.5") return;
  const path = join(installedPackageDir(runtimeRoot, "@deepseek-ai/dsh-session-format-v3-to-v4"), "lib", "index.js");
  const source = readFileSync(path);
  if (createHash("sha256").update(source).digest("hex") !== "a6b974d110572bd0b16aa7ab09a30d9061944e8dc9f811e8c4a35e4891f83f12") return;
  const { registerHooks } = createRequire(import.meta.url)("node:module");
  if (typeof registerHooks !== "function") return;
  const target = pathToFileURL(path).href;
  const legacy = "!(artifact.header.parentSession !== void 0 && event.seq < artifact.inheritedEventCount)";
  const compatible = "!(artifact.header.isSeeded && event.seq < artifact.inheritedEventCount)";
  const hook = registerHooks({
    load(url, context, next) {
      if (url !== target) return next(url, context);
      return { format: "module", shortCircuit: true, source: source.toString("utf8").replace(legacy, compatible) };
    },
  });
  try {
    await import(target);
  } finally {
    hook.deregister();
  }
}

/**
 * Resolve one subpath through the installed package's own `exports` map.
 * @param runtimeRoot - installed DSH project root.
 * @param pkg - package name below `@deepseek-ai/`.
 * @param subpath - export key such as `./client-metadata`.
 * @returns the file URL, or undefined when the release does not export it.
 */
export function exportedModule(runtimeRoot, pkg, subpath) {
  const dir = installedPackageDir(runtimeRoot, "@deepseek-ai/" + pkg);
  let manifest;
  try { manifest = JSON.parse(readFileSync(join(dir, "package.json"), "utf8")); }
  catch { return undefined; }
  let target = manifest.exports?.[subpath];
  if (target !== null && typeof target === "object") target = target.import ?? target.default;
  return typeof target === "string" ? pathToFileURL(join(dir, target)).href : undefined;
}

/**
 * Read one Session's header and complete log without activating its Agent.
 *
 * 0.2.1 exposes this as `sessionController.inspect`; 0.2.2 removed the method.
 * The fallback is that method's body (dsh-api-session-controller 0.2.1
 * lib/index.js `inspect` and `inspectApiSession`): the attached Session's
 * snapshot, else one `sessionQuery.observeSession` cut without projections.
 * @param root - booted Host Context.
 * @param runtimeRoot - installed DSH project root, for the official not-found error.
 * @returns `inspect(sessionId, signal)` resolving `{ meta, inheritedEventCount, events }`.
 */
export async function createSessionInspector(root, runtimeRoot) {
  const controller = root.get("sessionController");
  if (typeof controller?.inspect === "function") return (sessionId, signal) => controller.inspect(sessionId, signal);
  // This module is only needed to construct the official missing-session
  // error. Loading its dependency graph must not gate a successful startup.
  const notFound = async (sessionId) => {
    const { ApiSessionNotFound } = await import(officialModule(runtimeRoot, "dsh-api-session-controller"));
    const message = `session "${sessionId}" not found`;
    return typeof ApiSessionNotFound === "function" ? new ApiSessionNotFound(message) : new Error(message);
  };
  return async (sessionId, signal) => {
    const attached = root.get("sessions")?.get(sessionId);
    if (attached !== undefined) {
      return { meta: attached.header, inheritedEventCount: attached.inheritedEventCount, events: attached.snapshotEvents() };
    }
    const query = root.get("sessionQuery");
    if (typeof query?.observeSession !== "function") throw new Error("the installed runtime mounts no Session query service");
    let observation;
    try {
      observation = await query.observeSession(sessionId, { ...(signal === undefined ? {} : { signal }), projectionMode: "none" });
    } catch (error) {
      if (error?.code === "SESSION_QUERY_SESSION_NOT_FOUND") throw await notFound(sessionId);
      throw error;
    }
    try {
      if (observation.header.cwd === undefined) throw await notFound(sessionId);
      return { meta: observation.header, inheritedEventCount: observation.inheritedEventCount, events: [...observation.events] };
    } finally {
      observation[Symbol.dispose]();
    }
  };
}

/**
 * Split one `sessionController.control` frame into the native per-key shape.
 *
 * 0.2.1 sends one frame per changed projection key
 * (`{ type: "projection", sessionId, seq, key, value }`, dsh-api-session-controller
 * 0.2.1 lib/index.js:1202-1209). 0.2.2 batches every key one committed event
 * changed (`{ type: "projection", sessionId, seq, changes: [{ key, val }] }`,
 * dsh-session-projection 0.2.2 lib/index.js:544-581). The native protocol keeps
 * the per-key shape, so Go consumers read one format on either runtime.
 * @param frame - one control frame.
 * @returns the frames to forward, in order.
 */
export function controlFrames(frame) {
  if (frame?.type !== "projection" || !Array.isArray(frame.changes)) return [frame];
  return frame.changes.map((change) => ({
    type: "projection", sessionId: frame.sessionId, seq: frame.seq, key: change.key, value: change.val,
  }));
}

/**
 * The account helpers the administration runtime uses.
 *
 * 0.2.1 exports both from the package entry. 0.2.2 moved
 * `platformClientHeaders` to the `./client-metadata` export and stopped
 * exporting `isRunningAccountTask`.
 * @param runtimeRoot - installed DSH project root.
 * @returns `{ platformClientHeaders, isRunningAccountTask }`.
 */
export async function loadAccountHelpers(runtimeRoot) {
  const account = await import(officialModule(runtimeRoot, "dsh-deepseek-account"));
  let { platformClientHeaders } = account;
  if (typeof platformClientHeaders !== "function") {
    const metadata = exportedModule(runtimeRoot, "dsh-deepseek-account", "./client-metadata");
    if (metadata !== undefined) ({ platformClientHeaders } = await import(metadata));
  }
  return {
    platformClientHeaders,
    isRunningAccountTask: typeof account.isRunningAccountTask === "function" ? account.isRunningAccountTask : runningAccountTask,
  };
}

/**
 * The official predicate (dsh-deepseek-account 0.2.2 src/account-tasks.ts:12-14):
 * running work whose latest bound request used the account route.
 */
function runningAccountTask(agent) {
  return agent.status === "running" && agent.session.requestContext()?.provider === "deepseek-account";
}
