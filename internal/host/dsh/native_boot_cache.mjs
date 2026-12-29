// A private view of node:fs for the audited app-boot entry during startup.
// The installation stays untouched. Plugins and the rest of the process
// import the original builtin, including while the profile is starting.
import fs from "node:fs";
import * as modules from "node:module";
import { createHash } from "node:crypto";
import { dirname, join, sep } from "node:path";
import { fileURLToPath } from "node:url";

export * from "node:fs";
let bootFS = fs;
export { bootFS as default };
export let existsSync = fs.existsSync;
export let readFileSync = fs.readFileSync;
export let realpathSync = fs.realpathSync;

// Only the tested imports of the builtin are redirected. Repackaged
// and future SDKs use ordinary resolution until independently verified.
const audited = new Set([
  "a8d2138bb274bd982079df14a615f6c0d5d7589c9faeae81973128a72293b6de", // 0.2.2-rc.5
  "97f6fdd5beb6eaa9765ed113c090ce3385f23e0891748ea167237cd9799efbfe", // 0.3.0-rc.4
]);

function unchanged(a, b) {
  return a.dev === b.dev && a.ino === b.ino && a.ctimeNs === b.ctimeNs &&
    a.mtimeNs === b.mtimeNs && a.size === b.size;
}

export function createBootCache(runtimeRoot, io = fs) {
  const root = join(runtimeRoot, "node_modules");
  const versionFile = join(root, "@deepseek-ai", "dsh-app-boot", "package.json");
  const prefix = root + sep;
  const dirs = new Map(), manifests = new Map(), parents = new Map();
  let active = io.realpathSync.native(root) === root;
  const stat = path => {
    try { return io.lstatSync(path, { bigint: true }); }
    catch { return undefined; } // The actual operation owns errors and their paths.
  };
  function eligible(path) {
    if (typeof path !== "string" || !path.startsWith(prefix)) return false;
    const parts = path.slice(prefix.length).split(sep);
    if (parts.length === 2 && /^@[\w-][\w.-]*$/.test(parts[0])) parts.shift();
    return parts.length === 1 && /^[\w-][\w.-]*$/.test(parts[0]) && !parts[0].endsWith(".");
  }
  function forget(path) {
    dirs.delete(path);
    manifests.delete(path + sep + "package.json");
  }
  // Native realpath opens a handle per package on Windows. For siblings
  // under one canonical parent, enumerate the actual long names once. Keep
  // native resolution for the first child, links, aliases and uncommon scopes.
  function parentState(parent) {
    const info = stat(parent);
    if (!info?.isDirectory() || !info.ino) return;
    const old = parents.get(parent);
    if (old && unchanged(old.info, info)) return old;
    try {
      if (io.realpathSync.native(parent) !== parent || io.realpathSync(parent) !== parent) return;
      const state = { info };
      parents.set(parent, state);
      return state;
    } catch { return; }
  }
  const scope = join(root, "@deepseek-ai");
  const installation = stat(runtimeRoot);
  function packageParent(parent) {
    const current = stat(runtimeRoot);
    if (!installation?.isDirectory() || !current?.isDirectory() || !unchanged(installation, current)) return;
    const base = parentState(root);
    if (!base || parent === root) return base;
    return parentState(parent);
  }
  function listed(path, parent, state) {
    if (parent !== root && parent !== scope) return false;
    if (!state.names) {
      state.names = new Set();
      try {
        const entries = io.readdirSync(parent, { withFileTypes: true });
        if (parentState(parent) !== state) return false;
        for (const entry of entries) {
          if (entry.isDirectory() && !entry.isSymbolicLink()) state.names.add(entry.name);
        }
      } catch { return false; }
    }
    return state.names.has(path.slice(parent.length + 1));
  }
  // On Windows a single stat is cheaper than existsSync's access check
  // followed by stat. Always follow links, never cache a miss, and let the
  // native check decide any ambiguous errors (including access failures).
  function exists(path) {
    if (active && typeof path === "string" && path.startsWith(prefix) && path.endsWith(sep + "package.json")) {
      try { return io.statSync(path, { throwIfNoEntry: false }) !== undefined; }
      catch { /* fall back below */ }
    }
    return io.existsSync(path);
  }
  function canonical(path, fallback, options) {
    if (!active || options.length || !eligible(path)) return fallback(path, ...options);
    const info = stat(path);
    const parent = dirname(path);
    const state = packageParent(parent);
    if (!state || !info?.isDirectory() || !info.ino) {
      forget(path);
      return fallback(path);
    }
    const old = dirs.get(path);
    if (old?.state === state && unchanged(old.info, info)) return path;
    if (old) forget(path);
    const first = !state.probed;
    state.probed = true;
    if (!first && listed(path, parent, state)) {
      dirs.set(path, { state, info });
      return path;
    }
    const resolved = fallback(path);
    // The JavaScript implementation preserves input casing on Windows.
    // It cannot attest a canonical native spelling on its own.
    if (fallback === io.realpathSync.native && resolved === path) dirs.set(path, { state, info });
    return resolved;
  }
  function realpath(path, ...options) { return canonical(path, io.realpathSync.native, options); }
  function jsRealpath(path, ...options) { return canonical(path, io.realpathSync, options); }
  function read(path, ...options) {
    if (!active || options.length !== 1 || options[0] !== "utf8" || typeof path !== "string" ||
        !path.endsWith(sep + "package.json")) {
      return io.readFileSync(path, ...options);
    }
    // Compatibility checks read the boot module's own manifest directly,
    // before the resolver has visited its directory. Apply the same canonical
    // path check here, without broadening caching to nested or linked packages.
    const dir = dirname(path);
    if (!dirs.has(dir)) {
      if (path !== versionFile) return io.readFileSync(path, "utf8");
      try { realpath(dir); } catch { /* let readFileSync report the actual error */ }
      if (!dirs.has(dir)) return io.readFileSync(path, "utf8");
    }
    const info = stat(path);
    if (!info?.isFile() || !info.ino) {
      manifests.delete(path);
      return io.readFileSync(path, "utf8");
    }
    const old = manifests.get(path);
    if (old && unchanged(old.info, info)) {
      const entry = dirs.get(dir);
      const current = stat(dir);
      if (entry && current?.isDirectory() && unchanged(entry.info, current) &&
          packageParent(dirname(dir)) === entry.state) return old.text;
    }
    if (old) {
      forget(dir);
      return io.readFileSync(path, "utf8");
    }
    const text = io.readFileSync(path, "utf8");
    manifests.set(path, { info, text });
    return text;
  }
  return { exists, realpath, jsRealpath, read, clear() {
    active = false;
    parents.clear();
    dirs.clear();
    manifests.clear();
  } };
}

// Install the import hook just for the initial module link. Neither the
// ordinary loader nor the HMR watcher needs a permanent resolution hook.
export async function loadProfileBoot(url, runtimeRoot, appBootURL) {
  // Expose only the SDK contract. A future export cannot accidentally
  // become the desktop adapter's cleanup callback.
  const loadSDK = async () => ({ runProfile: (await import(url)).runProfile });
  if (process.platform !== "win32" || !appBootURL || !modules.registerHooks) return loadSDK();
  let hook, cache, linked = false;
  try {
    const file = fileURLToPath(appBootURL);
    if (file !== join(runtimeRoot, "node_modules", "@deepseek-ai", "dsh-app-boot", "lib", "index.js") ||
        fs.realpathSync.native(file) !== file ||
        !audited.has(createHash("sha256").update(fs.readFileSync(file)).digest("hex"))) return loadSDK();
    cache = createBootCache(runtimeRoot);
    hook = modules.registerHooks({
      resolve(specifier, context, next) {
        if (specifier !== "node:fs" || context.parentURL !== appBootURL) return next(specifier, context);
        linked = true;
        return { shortCircuit: true, url: import.meta.url };
      },
    });
  } catch {
    return loadSDK();
  }
  let sdk;
  try { sdk = await loadSDK(); }
  finally { hook.deregister(); }
  if (!linked) return sdk;
  existsSync = cache.exists;
  readFileSync = cache.read;
  // getDshRuntimeVersion uses the default import. Change only this private
  // binding, never the shared node:fs object seen by plugins.
  realpathSync = Object.assign(cache.jsRealpath, { native: cache.realpath });
  bootFS = Object.create(fs, { readFileSync: { value: cache.read }, realpathSync: { value: realpathSync } });
  function releaseBootCache() {
    clearTimeout(timer);
    cache.clear();
    bootFS = fs;
    existsSync = fs.existsSync;
    readFileSync = fs.readFileSync;
    realpathSync = fs.realpathSync;
  }
  const timer = setTimeout(releaseBootCache, 120_000).unref();
  return { runProfile: sdk.runProfile, releaseBootCache };
}
