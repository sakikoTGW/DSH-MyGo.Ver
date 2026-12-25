import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join, resolve } from "node:path";
import test from "node:test";
import { setImmediate } from "node:timers/promises";
import { createDraftWarmup } from "./native_draft.mjs";
import { installedPackageDir, officialModule } from "./native_profile.mjs";

const cwd = resolve("draft-workspace");

function fixture(t, scan, runtime = resolve("missing-draft-runtime")) {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const lifetime = new AbortController();
  t.after(() => lifetime.abort());
  const first = { session: { header: { cwd } } };
  const second = { session: { header: { cwd } } };
  const agents = new Map([["first", first], ["second", second]]);
  const providers = new Map();
  const calls = [];
  const root = new Map([
    ["agents", agents],
    ["workingDirectory", { host: session => session.host }],
    ["skills", { snapshot(options) {
      calls.push(options);
      return scan ? scan(options) : Promise.resolve({ skills: [], complete: true });
    } }],
    ["deepseekLlmApiExtensions", { providers }],
  ]);
  const warm = createDraftWarmup(root, runtime, lifetime.signal);
  async function tick(ms) {
    t.mock.timers.tick(ms);
    await setImmediate();
  }
  return { warm, tick, calls, lifetime, agents, first, second, providers };
}

const sdk = process.env.DSH_MYGO_RUNTIME_ROOT;
test("installed inventory warms identities but sends the currently active roster", {
  skip: !sdk,
}, async t => {
  const manifest = name => join(installedPackageDir(sdk, name), "package.json");
  const { version } = JSON.parse(readFileSync(manifest("@deepseek-ai/dsh"), "utf8"));
  if (!["0.3.0-rc.3", "0.3.0-rc.4"].includes(version)) return t.skip("unverified inventory version");
  const { apply } = await import(officialModule(sdk, "dsh-plugin-package-inventory-deepseek"));
  const { warm, tick, providers } = fixture(t, undefined, sdk);
  const reads = [];
  const row = name => ({ options: { name }, parent: { tree: { ctx: {} } }, fiber: { state: 2 } });
  const entries = [row("@deepseek-ai/dsh")];
  const packages = { packageOf(name) {
    reads.push(name);
    return { manifestPath: manifest(name) };
  } };
  apply({
    get: key => key === "pluginPackages" ? packages : undefined,
    loader: { entries: () => entries },
    deepseekLlmApiExtensions: { register: (key, provider) => providers.set(key, provider) },
  }, { enabled: true });
  warm.schedule("first", cwd);
  await tick(40);
  assert.deepEqual(reads, ["@deepseek-ai/dsh"]);
  const list = () => providers.get("dsh_plugin_packages").prepare({ sessionId: "first" }).value.packages.map(p => p.name);
  assert.deepEqual(list(), ["@deepseek-ai/dsh"]);
  entries[0].disabled = true;
  entries.push(row("@deepseek-ai/dsh-app-boot"));
  assert.deepEqual(list(), ["@deepseek-ai/dsh-app-boot"]);
  assert.deepEqual(reads, ["@deepseek-ai/dsh", "@deepseek-ai/dsh-app-boot"]);
});

test("sending immediately cancels the pending draft scan", async t => {
  const { warm, tick, calls } = fixture(t);
  warm.schedule("first", cwd);
  await tick(39);
  assert.equal(calls.length, 0);
  warm.cancel();
  await tick(40);
  assert.equal(calls.length, 0);
});

test("successive drafts restart the delay and scan only the latest local agent", async t => {
  const { warm, tick, calls, second } = fixture(t);
  warm.schedule("first", cwd);
  await tick(20);
  warm.schedule("second", cwd);
  await tick(39);
  assert.equal(calls.length, 0);
  await tick(1);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].scope, second);
  assert.equal(calls[0].cwd, cwd);
  assert.equal(calls[0].signal.aborted, false);
});

test("replacement, send and host shutdown abort in-flight scans", async t => {
  const { warm, tick, calls, lifetime } = fixture(t, ({ signal }) =>
    new Promise((_, reject) => {
      signal.addEventListener("abort", () => reject(signal.reason), { once: true });
    }));
  warm.schedule("first", cwd);
  await tick(40);
  warm.schedule("second", cwd);
  assert.equal(calls[0].signal.aborted, true);
  await tick(40);
  warm.cancel();
  assert.equal(calls[1].signal.aborted, true);
  warm.schedule("first", cwd);
  await tick(40);
  lifetime.abort();
  assert.equal(calls[2].signal.aborted, true);
  warm.schedule("second", cwd);
  await tick(40);
  assert.equal(calls.length, 3);
});

test("host shutdown cancels a draft before the timer fires", async t => {
  const { warm, tick, calls, lifetime } = fixture(t);
  warm.schedule("first", cwd);
  lifetime.abort();
  await tick(40);
  assert.equal(calls.length, 0);
});

test("the timer rechecks session existence, host and workspace before scanning", async t => {
  const { warm, tick, calls, first, second, agents } = fixture(t);
  warm.schedule("first", cwd);
  agents.delete("first");
  await tick(40);
  warm.schedule("second", cwd);
  second.session.host = { id: "remote", cwd };
  await tick(40);
  agents.set("first", first);
  warm.schedule("first", cwd);
  first.session.header.cwd = resolve("different-workspace");
  await tick(40);
  assert.equal(calls.length, 0);
});

test("drafts never prepare arbitrary extensions or an unverified namesake", async t => {
  const { warm, tick, calls, providers } = fixture(t);
  const prepared = [];
  providers.set("unrelated", { prepare() { prepared.push("unrelated"); } });
  providers.set("dsh_plugin_packages", { prepare() { prepared.push("namesake"); } });
  warm.schedule("first", cwd);
  await tick(40);
  providers.set("dsh_plugin_packages", { get prepare() { prepared.push("getter"); } });
  warm.schedule("second", cwd);
  await tick(40);
  assert.equal(calls.length, 2);
  assert.deepEqual(prepared, []);
});

test("throwing and rejecting skill snapshots do not prevent later warmups", async t => {
  let attempt = 0;
  const { warm, tick, calls, second } = fixture(t, () => {
    if (++attempt === 1) throw new Error("skill lookup failed");
    if (attempt === 2) return Promise.reject(new Error("skill scan failed"));
    return Promise.resolve({ skills: [], complete: true });
  });
  for (const id of ["first", "second", "first", "second"]) {
    warm.schedule(id, cwd);
    await tick(40);
  }
  assert.equal(calls.length, 4);
  assert.equal(calls.at(-1).scope, second);
});
