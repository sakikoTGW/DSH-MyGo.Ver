// Run with the desktop's Node on Windows. Only the disposable bridge is
// instrumented. The desktop profile, SDK and compatibility runner stay intact.
import assert from "node:assert/strict";
import { copyFileSync, existsSync, mkdtempSync, readdirSync, readFileSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { isAbsolute, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { runHost, withProfile } from "../../scripts/check-dsh-compat.mjs";

const [, , sdk, payload, output] = process.argv;
assert(sdk && payload && output, "usage: collect-boot-hints.mjs <DSH root> <primary-runtime> <new hints.json>");
assert.equal(process.platform, "win32");
assert(!existsSync(output), "choose a new output file");
const root = realpathSync.native(resolve(sdk));
const modules = join(root, "node_modules");
const primaryRuntime = realpathSync.native(resolve(payload));
const read = path => JSON.parse(readFileSync(path, "utf8"));
const { version } = read(join(modules, "@deepseek-ai/dsh/package.json"));
assert.equal(typeof version, "string");
assert(existsSync(join(primaryRuntime, "runtime.json")), "missing primary runtime");
const source = fileURLToPath(new URL("../../internal/host/dsh/", import.meta.url));
const scratch = mkdtempSync(join(tmpdir(), "mygo-boot-hints-"));
const adapter = join(scratch, "bridge.mjs");
const trace = join(scratch, "modules.json");
const moduleLimit = 2000, manifestLimit = 1000, dataLimit = 256;

// Keep the hook synchronous and transparent. Record the first load of each
// module, excluding the adapter itself, the profile and all other roots.
const collector = `
import { registerHooks as registerBootHooks, syncBuiltinESMExports as syncBootExports } from "node:module";
import { fileURLToPath as bootFilePath } from "node:url";
import bootFS from "node:fs";
import * as bootPath from "node:path";
const bootFiles = new Set();
const bootModules = bootPath.join(process.env.DSH_RUNTIME_ROOT, "node_modules");
function recordBootPath(file) {
  const path = bootPath.relative(bootModules, file);
  if (!bootPath.isAbsolute(path) && !path.includes("..") &&
      [".js", ".mjs", ".cjs", ".json", ".node", ".yml", ".yaml"].includes(bootPath.extname(path))) {
    bootFiles.add(path.split(bootPath.sep).join("/"));
  }
}
const bootRead = bootFS.readFileSync;
let tracingBoot = true;
bootFS.readFileSync = function (path, ...args) {
  const result = bootRead.call(this, path, ...args);
  if (tracingBoot) {
    if (path instanceof URL) path = bootFilePath(path);
    if (Buffer.isBuffer(path)) path = path.toString();
    if (typeof path === "string") recordBootPath(path);
  }
  return result;
};
syncBootExports();
const bootHook = registerBootHooks({
  load(url, context, nextLoad) {
    const result = nextLoad(url, context);
    if (url.startsWith("file:///")) recordBootPath(bootFilePath(url));
    return result;
  },
});
`;

try {
  for (const name of readdirSync(source)) {
    if (name.endsWith(".mjs") && !name.endsWith(".test.mjs")) {
      copyFileSync(join(source, name), join(scratch, name));
    }
  }
  const bridge = readFileSync(adapter, "utf8");
  const marker = 'await emitStartup("extensions");';
  assert.equal(bridge.split(marker).length, 2, "bridge startup contract changed");
  const finish = `tracingBoot = false;
bootFS.readFileSync = bootRead;
syncBootExports();
bootHook.deregister();
bootFS.writeFileSync(${JSON.stringify(trace)}, JSON.stringify({
  files: [...bootFiles],
}), { flag: "wx" });
${marker}`;
  writeFileSync(adapter, collector + bridge.replace(marker, () => finish));
  // runHost verifies plugins, presets, model-visible tools and a real fork
  // against a loopback provider before the traced list can be published.
  await withProfile(scratch, (dir, provider) =>
    runHost({ root, version }, dir, false, provider, null, { unified: true, primaryRuntime, adapter }));
  const { files } = read(trace);
  const scripts = files.filter(file => /\.[cm]?js$/.test(file));
  const manifests = files.filter(file => file.endsWith("/package.json"));
  const data = files.filter(file => !file.endsWith("/package.json") && /\.(json|node|ya?ml)$/.test(file));
  assert.equal(new Set(files).size, files.length);
  assert.equal(scripts.length + manifests.length + data.length, files.length);
  const realModules = realpathSync.native(modules);
  function validate(paths, limit, pattern) {
    assert(Array.isArray(paths) && paths.length > 0 && paths.length <= limit);
    assert.equal(new Set(paths).size, paths.length);
    for (const file of paths) {
      assert(typeof file === "string" && !isAbsolute(file) && !file.includes("..") &&
        !/[\\:]/.test(file) && pattern.test(file), "invalid startup path");
      // Reject junctions and links that escape this installation.
      const path = relative(realModules, realpathSync.native(join(modules, file)));
      assert(!isAbsolute(path) && path.split(sep)[0] !== "..", "startup path outside node_modules");
    }
  }
  validate(scripts, moduleLimit, /\.[cm]?js$/);
  validate(manifests, manifestLimit, /\/package\.json$/);
  if (data.length) validate(data, dataLimit, /\.(json|node|ya?ml)$/);
  writeFileSync(output, JSON.stringify({ version, files }, null, 2) + "\n", { flag: "wx" });
  console.log(`Recorded ${scripts.length} modules, ${manifests.length} manifests and ${data.length} data files in first-use order for DSH ${version}.`);
} finally {
  rmSync(scratch, { recursive: true, force: true, maxRetries: 4, retryDelay: 150 });
}
