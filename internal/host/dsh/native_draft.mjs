import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { installedPackageDir } from "./native_profile.mjs";

// Only this version of the built-in inventory contribution is a synchronous,
// read-only list of identities. Its resolver belongs to the registration and
// DSH enumerates active entries again when building the real request.
const inventoryModule = "fa5834d24faa7b374e42ae720c4d7dd7a8eef33b77091e6349d1f4c6671efcbb";
const inventoryPrepare = "3b444fc4ef5ecc59bce4bb73f203d4d1b5ee9fde1f7cb1a0c16007a4f8bd4f08";
const digest = data => createHash("sha256").update(data).digest("hex");

function warmPackageIdentities(root, runtimeRoot, sessionId) {
  const providers = root.get("deepseekLlmApiExtensions")?.providers;
  if (!(providers instanceof Map)) return;
  const field = providers.get("dsh_plugin_packages");
  const prepare = field && Object.getOwnPropertyDescriptor(field, "prepare")?.value;
  if (typeof prepare !== "function" || digest(Function.prototype.toString.call(prepare)) !== inventoryPrepare) return;
  const dir = installedPackageDir(runtimeRoot, "@deepseek-ai/dsh-plugin-package-inventory-deepseek");
  if (digest(readFileSync(join(dir, "lib", "index.js"))) !== inventoryModule) return;
  // Never call the whole request registry: it also owns session logs and
  // third-party contributions with request-time side effects.
  prepare({ sessionId });
}

// The first keystroke gives DSH time to populate its own local catalog caches.
// No prompt, credentials, model request or tool invocation is needed here.
export function createDraftWarmup(root, runtimeRoot, lifetime) {
  let pending;
  function cancel() {
    if (!pending) return;
    const { timer, controller } = pending;
    pending = undefined;
    clearTimeout(timer);
    controller.abort();
  }
  lifetime.addEventListener("abort", cancel, { once: true });

  async function warm(sessionId, cwd, signal) {
    const agent = root.get("agents")?.get(sessionId);
    if (!agent || agent.session?.header?.cwd !== cwd) return;
    const directory = root.get("workingDirectory");
    if (typeof directory?.host !== "function" || directory.host(agent.session) !== undefined) return;
    const skills = root.get("skills");
    const snapshot = skills?.snapshot?.({ scope: agent, cwd, signal });
    try {
      if (!signal.aborted) warmPackageIdentities(root, runtimeRoot, sessionId);
    } finally {
      await snapshot;
    }
  }

  function schedule(sessionId, cwd) {
    cancel();
    if (lifetime.aborted) return;
    const controller = new AbortController();
    // A paste followed immediately by Enter should bypass the extra work.
    const timer = setTimeout(async () => {
      try {
        await warm(sessionId, cwd, AbortSignal.any([controller.signal, AbortSignal.timeout(2000)]));
      } catch {
        // Missing services, interrupted discovery and changed SDKs all fall
        // through to normal request-time resolution. Never block a send.
      } finally {
        if (pending?.controller === controller) pending = undefined;
      }
    }, 40);
    timer.unref?.();
    pending = { timer, controller };
  }
  return { schedule, cancel };
}
