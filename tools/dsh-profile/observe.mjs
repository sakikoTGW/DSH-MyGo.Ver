// Imported only by a disposable copy of the MyGo adapter. Neither the app nor
// the installed runtime imports this module in normal use.
import { Session } from "node:inspector/promises";
import { writeFileSync } from "node:fs";
import { basename } from "node:path";
import { fileURLToPath } from "node:url";
import { performance } from "node:perf_hooks";

const mode = process.env.MYGO_SURVEY_MODE;
const spans = new WeakMap();
const phases = {};
const ms = () => Math.round(performance.now() * 10) / 10;
const memory = () => {
  const { rss, heapUsed, external } = process.memoryUsage();
  return { rss, heapUsed, external };
};
let session, snapshot, samples, restore;

export async function start() {
  if (mode !== "samples") return;
  session = new Session();
  session.connect();
  await session.post("Profiler.enable");
  await session.post("Profiler.setSamplingInterval", { interval: 1000 });
  await session.post("HeapProfiler.startSampling", { samplingInterval: 16384 });
  await session.post("Profiler.start");
}

export function mark(name) {
  phases[name] = ms();
}

// Record the existing promise and observe its completion; never wait for
// dependencies inline, or change the value the Loader sees.
export async function track(loaderURL) {
  if (mode !== "graph") return;
  const { Entry } = await import(loaderURL);
  const initial = Entry.prototype.init;
  if (typeof initial !== "function") throw Error("Unrecognized Cordis Entry.init");
  Entry.prototype.init = function (...args) {
    const span = { start: ms() };
    const pending = initial.apply(this, args);
    if (!spans.has(this)) {
      spans.set(this, span);
      pending.then(() => {
        span.loaded = ms();
        this.fiber?.await().then(() => { span.settled = ms(); }, () => {});
      }, () => {});
    }
    return pending;
  };
  restore = () => { Entry.prototype.init = initial; };
}

// Use the closest package on the JS stack, retaining runtime infrastructure
// as its own category. Never divide shared packages among their entries.
function owner(url) {
  const matches = [...(url || "").replaceAll("\\", "/").matchAll(/\/node_modules\/((?:@[^/]+\/)?[^/]+)/g)];
  if (matches.length) return matches.at(-1)[1];
  if (url?.startsWith("file:")) return "(adapter)";
}

export function summarize(cpu, heap) {
  const byPackage = new Map();
  const functions = new Map();
  function add(key, field, value) {
    if (!byPackage.has(key)) byPackage.set(key, { name: key, ticks: 0, bytes: 0 });
    byPackage.get(key)[field] += value;
  }
  const nodes = new Map(cpu.nodes.map(n => [n.id, n]));
  function visit(n, parent, isCPU, inherited = []) {
    const here = owner(n.callFrame.url);
    const key = here || parent;
    let stack = inherited;
    if (isCPU && here?.startsWith("@deepseek-ai/") && /^[a-zA-Z_$][\w$]*$/.test(n.callFrame.functionName)) {
      const label = here + "/" + n.callFrame.functionName;
      if (!stack.includes(label)) stack = [...stack, label];
    }
    const amount = isCPU ? n.hitCount : n.selfSize;
    if (amount) add(key || "(unattributed)", isCPU ? "ticks" : "bytes", amount);
    if (isCPU && amount) for (const label of stack) functions.set(label, (functions.get(label) ?? 0) + amount);
    for (const child of n.children ?? []) visit(isCPU ? nodes.get(child) : child, key, isCPU, stack);
  }
  visit(cpu.nodes[0], null, true);
  visit(heap.head, null, false);
  return {
    packages: [...byPackage.values()].sort((a,b) => b.ticks - a.ticks || b.bytes - a.bytes),
    inclusive: Object.fromEntries([...functions].sort((a,b) => b[1]-a[1]).slice(0, 50)),
  };
}

export async function atReady(root, bootCache) {
  mark("ready");
  snapshot = { phases, memory: memory(), cpu: process.cpuUsage(), bootCache };
  if (session) {
    const cpu = await session.post("Profiler.stop");
    const heap = await session.post("HeapProfiler.stopSampling");
    session.disconnect();
    samples = summarize(cpu.profile, heap.profile);
  }
  if (mode === "graph") snapshot.mounted = [...root.loader.entries()]
    .filter(e => !e.options.group && e.fiber?.state === 2).map(e => e.id);
}

function cleanName(name) {
  return name.startsWith("file:") ? "(adapter)/" + basename(fileURLToPath(name)) : name;
}

function graph(root, inventory, protectedPlugins) {
  const loader = root.loader;
  const records = new Map([...loader.entries()].filter(e => !e.options.group).map(e => [e.id, e]));
  const entries = inventory.entries.map(({ entryId: id, moduleName: name, enabled, fiberPhase: state }) => {
    const e = records.get(id);
    if (!e || e.options.name !== name) throw Error("Loader/inventory mismatch " + id);
    const span = spans.get(e);
    return { id, name: cleanName(name), enabled, state, protected: protectedPlugins?.has(name) ?? null, span, provides: [], needs: [] };
  });
  if (records.size !== entries.length || !entries.some(e => e.span)) throw Error("Loader entries not covered by probe");
  const table = new Map(entries.map(e => [e.id, e]));
  const fibers = new Set();
  for (const e of records.values()) if (e.fiber) fibers.add(e.fiber.ctx.fiber);
  for (const runtime of root.registry.values()) for (const f of runtime.fibers) fibers.add(f);
  const seen = new Set();
  for (const f of fibers) {
    if (f.uid == null || seen.has(f.uid)) continue;
    seen.add(f.uid);
    const entry = table.get(loader.locate(f));
    if (!entry) continue;
    const main = f.uid === records.get(entry.id).fiber?.uid;
    if (f.state === 2) {
      for (const impl of f.provisions) {
        if (impl.ctx.fiber.uid === f.uid && !entry.provides.includes(impl.name)) entry.provides.push(impl.name);
      }
    }
    for (const service of Object.keys(f.inject)) {
      const impl = f.committed?.[service];
      const provider = impl && loader.locate(impl.ctx.fiber);
      const source = !impl ? null : table.has(provider) ? provider : "(runtime)";
      const kind = main ? "main" : "child";
      if (!entry.needs.some(n => n.kind === kind && n.service === service && n.source === source))
        entry.needs.push({ kind, service, source });
    }
  }
  const presets = (inventory.agentPresets ?? []).map(p => ({
    id: p.id, default: !!p.isDefault, broken: !!p.broken, rows: p.rows.map(({ moduleName, enabled, entryId, fiberPhase }) =>
      ({ name: cleanName(moduleName), enabled: typeof enabled === "boolean" ? enabled : null, id: entryId, state: fiberPhase })),
  }));
  return { entries, presets };
}

export async function finish(root, bundleURL) {
  const data = { mode, ...snapshot, idle: memory() };
  if (mode === "graph") {
    restore();
    const inv = await root.get("pluginInventory").list();
    const { PROTECTED_PLUGINS } = await import(bundleURL);
    data.graph = graph(root, inv, PROTECTED_PLUGINS);
    data.modules = root.get("clientModules").graph().entries.map(e => e.id);
  }
  if (mode === "plain" && root.get("pluginManager")) {
    const manager = root.get("pluginManager");
    data.catalog = [];
    for (let i = 0; i < 2; i++) {
      const before = ms();
      const [bundles, plugins] = await Promise.all([manager.listBundles(), manager.listPlugins()]);
      data.catalog.push({ ms: Math.round(ms() - before), bundles: bundles.length, plugins: plugins.length });
    }
  }
  if (samples) data.samples = samples;
  writeFileSync(process.env.MYGO_SURVEY_FILE, JSON.stringify(data), {flag: "wx"});
}
