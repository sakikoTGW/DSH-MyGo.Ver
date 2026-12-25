/** Real installed PluginManager/Loader/HMR, Session and profile files. Only Creator output is scripted. */
import assert from "node:assert/strict";
import test from "node:test";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { installedPackageDir, officialModule } from "./native_profile.mjs";
import { installNativeActionCards, installNativePluginRecommendations } from "./native_actions.mjs";
import { installNativeCreationRecommendations } from "./native_actions_creation.mjs";
import { generatedBundleValidator } from "./native_actions_generated.mjs";

const runtimeRoot = process.env.DSH_RUNTIME_ROOT;
if (!runtimeRoot) throw new Error("Set DSH_RUNTIME_ROOT to the actual installed SDK before this composition suite.");
const sdk = async (name) => import(officialModule(runtimeRoot, name));
const [{ boot, initProfile, loadProfileDirectory, readProfileManifest, readProfilePatches },
  { default: PluginManager }, { default: Timer }, { default: Hmr }, sessionModule] = await Promise.all([
  sdk("dsh-app-boot"), sdk("dsh-plugin-manager"), sdk("cordis-plugin-timer"), sdk("dsh-hmr"), sdk("dsh-session"),
]);
const { Session } = sessionModule;
const FENCE = String.fromCharCode(96).repeat(3);
const fixtureRoot = resolve(fileURLToPath(new URL("../../../.research/creation-tests", import.meta.url)));

async function writeBundle(directory, name, { malformed = false } = {}) {
  await mkdir(directory, { recursive: true });
  await writeFile(join(directory, "package.json"), JSON.stringify({ name, version: "1.0.0", type: "module", exports: { ".": "./index.mjs" },
    dsh: { bundle: { patch: "./cordis.patch.yml" } } }), "utf8");
  await writeFile(join(directory, "cordis.patch.yml"), JSON.stringify([{ insert: [{ id: name + ":counter", name,
    ...(malformed ? { group: true, config: [{ id: "manager", name }] } : {}) }] }]), "utf8");
  await writeFile(join(directory, "index.mjs"), 'export function apply(ctx) { ctx.provide("creationCounter", { value: 7 }); }\n', "utf8");
}

function proposal(session, id, turn, action = "create_personalized_page", details = { slot: "sidebar-right", initialContent: "Count 7" }) {
  session.append("assistant/message", { turn, step: 0, stream: [], message: { id, role: "assistant", source: { kind: "model", provider: "fixture", model: "fixture" }, content: [{ type: "text",
    text: "Ready.\n\n" + FENCE + "action-card\n" + JSON.stringify({ action, title: "Counter", brief: "Keep a counter with initial value seven.", details }) + "\n" + FENCE }] } }, { surfaceOp: "append" });
}

async function setup(t, { malformed = false, pause = false, official = false, hmr = true, skills = false, officialSkillFirst = false } = {}) {
  await mkdir(fixtureRoot, { recursive: true });
  const home = await mkdtemp(join(fixtureRoot, "composition-"));
  const dir = join(home, "profile");
  const officialName = "@deepseek-ai/dsh-experimental-session-search";
  const anchor = official ? join(home, "installation", "package.json") : join(installedPackageDir(runtimeRoot, "@deepseek-ai/dsh"), "package.json");
  if (official) {
    await mkdir(join(home, "installation"), { recursive: true });
    await writeFile(anchor, JSON.stringify({ name: "fixture-installation", dependencies: { [officialName]: "1.0.0" } }), "utf8");
    await writeBundle(join(home, "installation", "node_modules", officialName), officialName);
  }
  initProfile(dir, []);
  await writeFile(join(dir, ".npmrc"), "offline=true\nignore-scripts=true\n", "utf8");
  await writeFile(join(dir, "cordis.yml"), JSON.stringify([{ id: "manager", name: "cordis:manager", config: { fallbackRegistries: [] } }]), "utf8");
  const profile = { name: "creation-composition", dir, home, cwd: home, patchPath: join(dir, "cordis.patch.yml"), installAnchor: anchor,
    startedBundles: loadProfileDirectory("dsh", dir, anchor).layers.map((layer) => layer.packageName), overlays: [], overlayPaths: [], telemetryDisabledEnv: undefined };
  let ctx;
  let pages;
  let recommendations;
  let cards;
  t.after(async () => {
    await pages?.close();
    await recommendations?.close();
    cards?.close();
    await ctx?.fiber.dispose();
    await rm(home, { recursive: true, force: true });
  });
  ctx = await boot("dsh", join(dir, "cordis.yml"), readProfilePatches("dsh", profile), (root) => {
    root.provide("profileContext", profile);
    root.provide("appReady", { onReady(listener) { listener(); return () => {}; } });
    Object.assign(root.loader.builtins, { manager: PluginManager });
  });
  const logs = [];
  ctx.on("plugin-manager/install-log", ({ text }) => { logs.push(text); });
  await ctx.plugin(Timer);
  if (hmr) {
    await ctx.plugin(Hmr, { root: [], ignored: [], debounce: 0 });
    await ctx.hmr.runExclusive(async () => {});
  }
  const session = Session.create("creation-root", undefined, { version: 4, id: "creation-root", createdAt: Date.now(), isSeeded: false, cwd: home });
  let liveSession = session;
  const agent = { id: session.id, get session() { return liveSession; } };
  const agents = new Map([[agent.id, agent]]);
  const guards = new Set();
  ctx.provide("agents", { get: (id) => agents.get(id), list: () => [...agents.values()] });
  ctx.provide("sessionController", { async inspect(id) {
    assert.equal(id, agent.id);
    return { meta: liveSession.header, inheritedEventCount: liveSession.inheritedEventCount, events: liveSession.snapshotEvents() };
  } });
  ctx.provide("tools", { guard(fn) { guards.add(fn); return () => { guards.delete(fn); }; } });
  const starts = [];
  const started = Promise.withResolvers();
  ctx.provide("subagents", { async startActivation(spec) {
    starts.push(spec);
    assert.equal(spec.provider, "spawn");
    assert.equal(spec.request.parent, agent);
    assert.equal(spec.request.agentPreset, "cordis");
    assert.equal(spec.request.outputSchema.required[0], "ready");
    const instructions = JSON.parse(spec.request.prompt[0].text);
    assert.equal(instructions.initialContent, "Count 7");
    assert.equal(instructions.location.request ?? instructions.location, spec.testLocation ?? "page");
    await writeBundle(spec.request.cwd, instructions.packageName, { malformed });
    const result = Promise.withResolvers();
    let disposed = false;
    started.resolve();
    if (!pause) result.resolve({ output: [], stopReason: "completed", structured: { ready: true } });
    return { childId: spec.childId, result: result.promise, async dispose() {
      if (disposed) return;
      disposed = true;
      result.resolve({ output: [], stopReason: "cancelled" });
    } };
  } });
  let releaseOfficialSkill;
  const registerOfficialSkill = () => {
    const candidate = { name: "personalized-pages", description: "Official personalized page planning", provider: "dsh-personalized-pages", source: "bundled", rank: 600, locator: null, invocation: { modelInvocable: true, userInvocable: false } };
    return ctx.skills.registerProvider(() => ({
      name: candidate.provider,
      list: async () => [candidate],
      async get() { const { rank: _rank, locator: _locator, ...summary } = candidate; return { ...summary, content: "Official personalized page instructions" }; },
    }));
  };
  if (skills) {
    const { default: Skills } = await sdk("dsh-skill");
    await ctx.plugin(Skills);
    if (officialSkillFirst) releaseOfficialSkill = registerOfficialSkill();
  }
  cards = installNativeActionCards(ctx, { sessionModule });
  recommendations = installNativePluginRecommendations(ctx, cards);
  pages = await installNativeCreationRecommendations(ctx, cards, { runtimeRoot });
  return { ctx, home, dir, agent, cards, pages, recommendations, officialName, starts, logs, started: started.promise, guards, agents,
    registerOfficialSkill, releaseOfficialSkill,
    async receipt(id = "creation-card") { return (await cards.view(agent.id)).decisions[id]; },
    async reloadSession() {
      const file = join(home, "session-replay.json");
      await writeFile(file, JSON.stringify({ header: liveSession.header, events: liveSession.snapshotEvents() }), "utf8");
      const persisted = JSON.parse(await readFile(file, "utf8"));
      liveSession = Session.create(agent.id, persisted.events, persisted.header);
      return liveSession;
    },
  };
}

test("Create installs a queryable entity; Undo removes it; Restore uses its retained profile copy after source deletion", { timeout: 120_000 }, async (t) => {
  const f = await setup(t);
  proposal(f.agent.session, "creation-card", 0);
  assert.equal((await f.ctx.pluginManager.listBundles()).some((bundle) => bundle.name.startsWith("@dsh-local/view-")), false);
  assert.deepEqual(await f.cards.act(f.agent.id, "creation-card", "create", { slot: "page" }), { status: "accepted" });
  await f.pages.drain();
  let receipt = await f.receipt();
  assert.equal(receipt.phase, "installed", JSON.stringify({ receipt, logs: f.logs }));
  assert.equal(receipt.data.application, "applied");
  const name = receipt.data.bundleName;
  const installed = (await f.ctx.pluginManager.listBundles()).find((bundle) => bundle.name === name);
  assert.equal(installed?.installed, true);
  assert.equal(installed.enabled, true);
  assert.equal(f.ctx.get("creationCounter").value, 7);
  assert.ok(readProfileManifest("dsh", f.dir).dsh.profile.bundles.includes(name));
  await rm(f.starts[0].request.cwd, { recursive: true });
  await f.reloadSession();
  assert.equal((await f.receipt()).phase, "installed");
  assert.equal((await f.cards.act(f.agent.id, "creation-card", "undo")).decision.phase, "removed");
  assert.notEqual((await f.ctx.pluginManager.listBundles()).find((bundle) => bundle.name === name)?.installed, true);
  assert.equal(f.ctx.get("creationCounter"), undefined);
  assert.equal(readProfileManifest("dsh", f.dir).dsh.profile.bundles.includes(name), false);
  await f.reloadSession();
  assert.equal((await f.cards.act(f.agent.id, "creation-card", "restore")).decision.phase, "installed");
  assert.equal((await f.ctx.pluginManager.listBundles()).find((bundle) => bundle.name === name)?.installed, true);
  assert.equal(f.ctx.get("creationCounter").value, 7);
  assert.equal(f.starts.length, 1, "Restore must not start a second Creator");
  await f.cards.record(f.agent.id, { ...await f.receipt(), phase: "installing" });
  await f.reloadSession();
  await f.pages.recover(f.agent.id);
  assert.equal((await f.receipt()).phase, "installed", "Interrupted install reconciles against the real profile");
  await f.pages.close();
  assert.equal(f.guards.size, 0);
  assert.equal((await f.cards.act(f.agent.id, "creation-card", "undo")).status, "refused");
});

test("Creator cancellation, interrupted replay and missing retained source never invent an installed entity", { timeout: 30_000 }, async (t) => {
  const f = await setup(t, { pause: true });
  proposal(f.agent.session, "creation-card", 0);
  await f.cards.act(f.agent.id, "creation-card", "create", { slot: "page" });
  await f.started;
  assert.deepEqual(await f.cards.act(f.agent.id, "creation-card", "cancel"), { status: "accepted" });
  await f.pages.drain();
  assert.equal((await f.receipt()).phase, "cancelled");
  assert.equal((await f.ctx.pluginManager.listBundles()).some((bundle) => bundle.name.startsWith("@dsh-local/view-")), false);
  await f.cards.record(f.agent.id, { ...await f.receipt(), phase: "creating" });
  await f.reloadSession();
  await f.pages.recover(f.agent.id);
  assert.equal((await f.receipt()).phase, "interrupted");
  await f.cards.record(f.agent.id, { ...await f.receipt(), phase: "removed" });
  assert.deepEqual(await f.cards.act(f.agent.id, "creation-card", "restore"), { status: "refused", reason: "source-missing" });
});

test("Generated nested foreign rows are rejected before profile installation", { timeout: 30_000 }, async (t) => {
  const f = await setup(t, { malformed: true });
  proposal(f.agent.session, "creation-card", 0);
  await f.cards.act(f.agent.id, "creation-card", "create", { slot: "page" });
  await f.pages.drain();
  assert.equal((await f.receipt()).phase, "failed");
  assert.equal((await f.ctx.pluginManager.listBundles()).some((bundle) => bundle.name.startsWith("@dsh-local/view-")), false);
  assert.equal(readProfileManifest("dsh", f.dir).dsh.profile.bundles.length, 0);
});

test("Plugin Enable changes the real profile, replays its receipt and reconciles an unconfirmed selection", { timeout: 30_000 }, async (t) => {
  const f = await setup(t, { official: true, hmr: false });
  proposal(f.agent.session, "plugin-card", 0, "enable_official_plugin", { name: f.officialName });
  assert.equal((await f.recommendations.describe(f.agent.id, "plugin-card")).enabled, false);
  const outcome = await f.cards.act(f.agent.id, "plugin-card", "enable");
  assert.equal(outcome.status, "settled");
  assert.equal(outcome.decision.phase, "enabled", JSON.stringify(outcome));
  assert.equal(outcome.decision.data.application, "restart-required");
  assert.ok(readProfileManifest("dsh", f.dir).dsh.profile.bundles.includes(f.officialName));
  assert.equal((await f.ctx.pluginManager.listBundles()).find((bundle) => bundle.name === f.officialName).enabled, true);
  await f.reloadSession();
  assert.deepEqual(await f.cards.act(f.agent.id, "plugin-card", "enable"), outcome);
  await f.cards.record(f.agent.id, { cardId: "plugin-card", action: "enable_official_plugin", phase: "unconfirmed" });
  await f.reloadSession();
  assert.equal((await f.cards.act(f.agent.id, "plugin-card", "enable")).decision.phase, "enabled");
  await f.recommendations.close();
  assert.deepEqual(await f.cards.act(f.agent.id, "plugin-card", "enable"), { status: "refused", reason: "unavailable" });
});

test("Closing a Creator aborts its local job, records interruption and unregisters the kind", { timeout: 30_000 }, async (t) => {
  const f = await setup(t, { pause: true });
  proposal(f.agent.session, "creation-card", 0);
  await f.cards.act(f.agent.id, "creation-card", "create", { slot: "page" });
  await f.started;
  await f.pages.close();
  assert.equal((await f.receipt()).phase, "interrupted");
  assert.equal(f.guards.size, 0);
  assert.deepEqual(await f.cards.act(f.agent.id, "creation-card", "create", { slot: "page" }), { status: "refused", reason: "unavailable" });
});

test("Installed parsers reject unbuilt client entries and patch replacement operations", async (t) => {
  await mkdir(fixtureRoot, { recursive: true });
  const directory = await mkdtemp(join(fixtureRoot, "validator-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const name = "@dsh-local/view-test";
  await writeBundle(directory, name);
  const validate = generatedBundleValidator(runtimeRoot);
  await validate(directory, name);
  const manifest = JSON.parse(await readFile(join(directory, "package.json"), "utf8"));
  manifest.dsh.client = { platform: "web" };
  await writeFile(join(directory, "package.json"), JSON.stringify(manifest), "utf8");
  await assert.rejects(() => validate(directory, name), /runtime entry/);
  delete manifest.dsh.client;
  await writeFile(join(directory, "package.json"), JSON.stringify(manifest), "utf8");
  await writeFile(join(directory, "cordis.patch.yml"), JSON.stringify([{ replace: [{ id: "manager", name }] }]), "utf8");
  await assert.rejects(() => validate(directory, name), /only insert/);
});

test("Native personalized skill coexists with the official provider in either activation order and restores on unload", { timeout: 30_000 }, async (t) => {
  for (const officialSkillFirst of [true, false]) {
    await t.test(officialSkillFirst ? "official before native" : "official after native", async (t) => {
      const f = await setup(t, { skills: true, officialSkillFirst });
      let release = f.releaseOfficialSkill;
      if (!release) {
        assert.equal((await f.ctx.skills.get("personalized-pages")).provider, "dsh-mygo-personalized-pages");
        release = f.registerOfficialSkill();
      }
      assert.equal((await f.ctx.skills.get("personalized-pages")).provider, "dsh-personalized-pages");
      release();
      const fallback = await f.ctx.skills.get("personalized-pages");
      assert.equal(fallback.provider, "dsh-mygo-personalized-pages");
      assert.match(fallback.content, /Existing capabilities/);
      release = f.registerOfficialSkill();
      await f.pages.close();
      assert.equal((await f.ctx.skills.get("personalized-pages")).provider, "dsh-personalized-pages", "closing the native owner must preserve the official provider");
      release();
      assert.equal(await f.ctx.skills.get("personalized-pages"), undefined);
    });
  }
});
