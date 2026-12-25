// A private view of node:fs for the audited app-boot entry during startup.
// The installation stays untouched. Plugins and the rest of the process
// import the original builtin, including while the profile is starting.
import fs from "node:fs";
import * as modules from "node:module";
import { createHash } from "node:crypto";
import { dirname, join, sep } from "node:path";
import { fileURLToPath } from "node:url";

export * from "node:fs";
export { default } from "node:fs";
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
  const prefix = root + sep;
  const dirs = new Map(), manifests = new Map();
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
  function realpath(path, ...options) {
    if (!active || options.length || !eligible(path)) return io.realpathSync.native(path, ...options);
    const info = stat(path);
    if (!info?.isDirectory() || !info.ino) {
      forget(path);
      return io.realpathSync.native(path);
    }
    const old = dirs.get(path);
    if (old && unchanged(old, info)) return path;
    if (old) forget(path);
    const canonical = io.realpathSync.native(path);
    if (canonical === path) dirs.set(path, info);
    return canonical;
  }
  function read(path, ...options) {
    if (!active || options.length !== 1 || options[0] !== "utf8" || typeof path !== "string" ||
        !path.endsWith(sep + "package.json") || !dirs.has(dirname(path))) {
      return io.readFileSync(path, ...options);
    }
    const info = stat(path);
    if (!info?.isFile() || !info.ino) {
      manifests.delete(path);
      return io.readFileSync(path, "utf8");
    }
    const old = manifests.get(path);
    if (old && unchanged(old.info, info)) return old.text;
    if (old) {
      forget(dirname(path));
      return io.readFileSync(path, "utf8");
    }
    const text = io.readFileSync(path, "utf8");
    manifests.set(path, { info, text });
    return text;
  }
  return { exists, realpath, read, clear() {
    active = false;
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
  realpathSync = Object.assign(function (...args) { return fs.realpathSync(...args); }, { native: cache.realpath });
  function releaseBootCache() {
    clearTimeout(timer);
    cache.clear();
    existsSync = fs.existsSync;
    readFileSync = fs.readFileSync;
    realpathSync = fs.realpathSync;
  }
  const timer = setTimeout(releaseBootCache, 120_000).unref();
  return { runProfile: sdk.runProfile, releaseBootCache };
}
