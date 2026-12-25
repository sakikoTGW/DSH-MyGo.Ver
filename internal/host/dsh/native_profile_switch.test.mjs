import assert from "node:assert/strict";
import { appendFileSync, cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { installedPackageDir, officialModule, resolveNativeProfile } from "./native_profile.mjs";

const sdk = process.env.DSH_MYGO_RUNTIME_ROOT;
const account = "@deepseek-ai/dsh-api-account-controller";
const notices = "@deepseek-ai/dsh-client-ui-account-notifications";
const providers = "@deepseek-ai/dsh-tool-cordis/host";

const legacy = process.env.DSH_LEGACY;
const previous = process.env.DSH_PREVIOUS;
test("Team rollback restores the retired layer once and respects explicit disables and removal",
  { skip: !legacy || !previous }, async t => {
    const dir = mkdtempSync(join(tmpdir(), "mygo-team-switch-"));
    t.after(() => rmSync(dir, { recursive: true, force: true }));
    const profileDir = join(dir, "profiles", "native-desktop");
    const manifest = join(profileDir, "package.json");
    const team = "@deepseek-ai/dsh-experimental-agent-team-profile";
    const read = () => JSON.parse(readFileSync(manifest, "utf8"));
    const load = async runtime => {
      const { composeEntries } = await import(officialModule(runtime, "dsh-app-boot"));
      const { profile } = (await resolveNativeProfile(runtime, dir, dir)).resolvedProfile;
      return composeEntries([...profile.layers.map(layer => layer.patches), profile.patches], () => {});
    };
    assert.equal(active(await load(legacy), "tool-agent-team").length, 1);
    await load(previous);
    assert(!read().dsh.profile.bundles.includes(team));
    appendFileSync(join(profileDir, "cordis.patch.yml"), "\n- id: tool-agent-team\n  disabled: true\n");
    const restored = await load(legacy);
    assert.deepEqual(restored.filter(row => row.id === "tool-agent-team").map(row => row.disabled), [true]);
    const pkg = read();
    assert.equal(pkg.dsh.profile.bundles.filter(name => name === team).length, 1);
    pkg.dsh.profile.bundles = pkg.dsh.profile.bundles.filter(name => name !== team);
    writeFileSync(manifest, JSON.stringify(pkg));
    await load(legacy);
    assert(!read().dsh.profile.bundles.includes(team));
  });

// Exercise the real SDK composition and MyGo startup code with one installed SDK.
// Only the package manifests inspected by runtimeHas vary between installations.
function installation(root, version) {
  const runtime = join(root, version);
  const modules = join(runtime, "node_modules");
  const pkg = (name, manifest = {}) => {
    const dir = join(modules, name);
    mkdirSync(join(dir, "lib"), { recursive: true });
    writeFileSync(join(dir, "package.json"), JSON.stringify({ name, type: "module", ...manifest }));
    return dir;
  };
  const forward = (name, file) => {
    const url = officialModule(sdk, name, file);
    writeFileSync(join(pkg("@deepseek-ai/" + name), file), `export * from ${JSON.stringify(url)};\n`);
  };
  forward("dsh", "lib/profile-boot.js");
  forward("dsh-app-boot", "lib/index.js");
  const yaml = createRequire(officialModule(sdk, "dsh-config-editor")).resolve("yaml");
  writeFileSync(join(modules, "yaml.js"), `module.exports = require(${JSON.stringify(yaml)});\n`);
  const web = "@deepseek-ai/dsh-web-app";
  const installed = installedPackageDir(sdk, web);
  const { dsh } = JSON.parse(readFileSync(join(installed, "package.json"), "utf8"));
  const webDir = pkg(web, { dsh });
  cpSync(join(installed, "presets"), join(webDir, "presets"), { recursive: true });
  for (const file of dsh.bundle.patch) {
    if (!file.startsWith("./presets/")) cpSync(join(installed, file), join(webDir, file));
  }
  pkg(version === "0.2.1" ? account : notices);
  pkg("@deepseek-ai/dsh-tool-cordis", { exports: version === "0.2.3" ? {} : { "./host": "./lib/host.js" } });
  return runtime;
}

async function fixture(t) {
  const root = mkdtempSync(join(tmpdir(), "mygo-profile-switch-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const state = join(root, "state");
  const path = join(state, "profiles", "native-desktop", "cordis.patch.yml");
  const { composeEntries, loadOverlayPatches } = await import(officialModule(sdk, "dsh-app-boot"));
  const runtimes = new Map();
  async function load(version) {
    if (!runtimes.has(version)) runtimes.set(version, installation(root, version));
    const launch = await resolveNativeProfile(runtimes.get(version), state, state);
    const { profile } = launch.resolvedProfile;
    return composeEntries([
      ...profile.layers.map(layer => layer.patches),
      profile.patches,
      ...launch.patchFiles.map(file => loadOverlayPatches("dsh-mygo", file)),
    ]);
  }
  return { load, path };
}

function active(rows, id) {
  return rows.filter(row => row.id === id && row.disabled !== true).map(row => row.name);
}

test("0.2.2 profile restores the 0.2.1 account controller and masks unsupported notices", { skip: !sdk }, async t => {
  const { load } = await fixture(t);
  for (const version of ["0.2.2", "0.2.1", "0.2.2"]) {
    const rows = await load(version);
    assert.deepEqual({
      account: active(rows, "account-controller"),
      notices: active(rows, "ui-account-notifications"),
    }, version === "0.2.1" ? { account: [account], notices: [] } : { account: [], notices: [notices] });
  }
});

test("0.2.3 profile restores the Cordis providers only while the runtime exports ./host", { skip: !sdk }, async t => {
  const { load } = await fixture(t);
  for (const version of ["0.2.3", "0.2.2", "0.2.2", "0.2.3", "0.2.2"]) {
    assert.deepEqual(active(await load(version), "cordis-inspect-providers"), version === "0.2.2" ? [providers] : []);
  }
});

test("explicit disables override restored defaults across repeated version switches", { skip: !sdk }, async t => {
  const { load, path } = await fixture(t);
  await load("0.2.3");
  const overrides = new Map([
    ["account-controller", account],
    ["cordis-inspect-providers", providers],
    ["ui-account-notifications", notices],
  ]);
  for (const id of overrides.keys()) appendFileSync(path, `\n- id: ${id}\n  disabled: true\n`);
  for (const version of ["0.2.1", "0.2.3", "0.2.1"]) {
    const rows = await load(version);
    for (const [id, name] of overrides) {
      const available = version === "0.2.1" ? name !== notices : name === notices;
      const matches = rows.filter(row => row.id === id);
      if (available) assert.deepEqual(matches.map(row => row.name), [name]);
      for (const row of matches) assert.equal(row.disabled, true, id);
    }
  }
});

test("a custom provider with a versioned ID is neither masked nor replaced", { skip: !sdk }, async t => {
  const { load, path } = await fixture(t);
  await load("0.2.3");
  appendFileSync(path, `
- insert:
    - id: account-controller
      name: '@local/custom-account'
      config:
        mode: local
`);
  for (const version of ["0.2.3", "0.2.1", "0.2.2"]) {
    const rows = await load(version);
    assert.deepEqual(active(rows, "account-controller"), ["@local/custom-account"]);
    assert.deepEqual(rows.find(row => row.id === "account-controller").config, { mode: "local" });
    assert.equal(rows.some(row => row.name === account), false);
  }
});

test("an explicitly disabled alias suppresses the default provider when the export returns", { skip: !sdk }, async t => {
  const { load, path } = await fixture(t);
  await load("0.2.3");
  appendFileSync(path, `
- insert:
    - id: user-inspect
      name: '${providers}'
      disabled: true
`);
  for (const version of ["0.2.2", "0.2.3", "0.2.2"]) {
    const rows = await load(version);
    assert.deepEqual(rows.filter(row => row.name === providers).map(row => [row.id, row.disabled]), [["user-inspect", true]]);
  }
});
