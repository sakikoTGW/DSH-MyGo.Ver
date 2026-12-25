import assert from "node:assert/strict";

export const round = value => Math.round(value * 10) / 10;
export const median = values => {
  if (!values.length) return null;
  const a = [...values].sort((x,y) => x - y);
  return round((a[Math.floor((a.length - 1)/2)] + a[Math.floor(a.length/2)]) / 2);
};
const unique = values => [...new Set(values)].sort();
const rootServices = ["sessionController", "typertGateway", "clientModules"];

function bound(entries, name) {
  const providers = entries.filter(e => e.provides.includes(name));
  assert.equal(providers.length, 1, "Expected a single Host provider for " + name + ". Check the current bridge first.");
  return providers[0].id;
}

export function closure(start, entries) {
  const found = new Set(start);
  for (const id of found) {
    const entry = entries.get(id);
    assert(entry, "Unknown service provider: " + id);
    for (const dep of entry.needs) {
      if (dep.kind === "main" && dep.source && dep.source !== "(runtime)") found.add(dep.source);
    }
  }
  return found;
}

function modulePackage(name) {
  if (name.startsWith("(adapter)")) return "(adapter)";
  return name.split("/").slice(0, name.startsWith("@") ? 2 : 1).join("/");
}

function bundleCosts(runs) {
  const samples = runs.map(r => {
    const { packages, inclusive } = r.samples;
    const total = packages.reduce((sum, p) => sum + p.ticks, 0);
    assert(total > 0);
    return { byName: new Map(packages.map(p => [p.name, p])), total, inclusive };
  });
  const packages = unique(samples.flatMap(s => [...s.byName.keys()])).map(name => ({
    name,
    cpu: median(samples.map(s => 100 * (s.byName.get(name)?.ticks ?? 0) / s.total)),
    kib: median(samples.map(s => (s.byName.get(name)?.bytes ?? 0) / 1024)),
  })).sort((a,b) => b.cpu - a.cpu || b.kib - a.kib);
  const functions = Object.keys(samples[0].inclusive)
    .filter(name => samples.every(s => Object.hasOwn(s.inclusive, name)))
    .map(name => ({ name, cpu: median(samples.map(s => 100 * s.inclusive[name] / s.total)) }))
    .sort((a,b) => b.cpu - a.cpu);
  return { packages, functions };
}

export function analyze({ dsh, cordis, node, platform, compileCache, runs }) {
  const plain = runs.filter(r => r.mode === "plain");
  const graphs = runs.filter(r => r.mode === "graph");
  const samples = runs.filter(r => r.mode === "samples");
  assert(plain.length >= 2 && graphs.length && samples.length);
  const graph = inspectGraphs(graphs);
  const { packages, functions } = bundleCosts(samples);
  for (const p of packages) p.ids = graph.entries.filter(e => e.package === p.name).map(e => e.id);
  return { dsh, cordis, node, platform, compileCache, ...graph, packages, functions,
    graphRuns: graphs.length, sampleRuns: samples.length,
    plain: plain.map(({ phases, memory, idle, catalog, cpu, bootCache }) => ({ phases, memory, idle, catalog, cpu, bootCache })) };
}

// Upgrade checks need the actual dependency and preset graph but no CPU or
// heap profiling. Keep the same provider, coverage and consistency checks.
export function inspectGraphs(graphs) {
  assert(graphs.length, "Missing Host graph");
  const { entries, presets } = graphs[0].graph;
  const table = new Map(entries.map(e => [e.id, e]));
  assert.equal(table.size, entries.length);
  const roots = rootServices.map(service => bound(entries, service));
  const core = closure(roots, table);
  const times = new Map(entries.map(e => [e.id, []]));
  const signature = e => JSON.stringify([e.name, e.state, e.enabled, e.protected,
    unique(e.provides), e.needs.map(n => JSON.stringify(n)).sort()]);
  for (const run of graphs) {
    assert.deepEqual(unique(run.graph.entries.map(e => e.id)), unique([...table.keys()]));
    assert.equal(run.graph.entries.length, entries.length);
    assert.deepEqual(run.graph.presets, presets, "Preset compositions changed between runs");
    assert.deepEqual(unique(run.modules), unique(graphs[0].modules));
    assert.deepEqual(unique(run.mounted), unique(graphs[0].mounted));
    for (const e of run.graph.entries) {
      assert.equal(signature(e), signature(table.get(e.id)), "Graph changed between runs at " + e.id);
      if (e.state === "active") {
        assert(e.span && e.span.settled >= e.span.loaded && e.span.loaded >= e.span.start, "Incomplete timing: " + e.id);
        assert(!e.needs.some(n => n.kind === "main" && !n.source), "Unbound main injection: " + e.id);
        times.get(e.id).push(e.span.settled - e.span.start);
      }
      for (const dep of e.needs) {
        if (dep.source && dep.source !== "(runtime)") {
          assert(table.get(dep.source)?.provides.includes(dep.service), "Missing provider: " + dep.source + "/" + dep.service);
        }
      }
    }
  }
  const rows = entries.map(({span, ...e}) => {
    const direct = entries.filter(other => other.id !== e.id && other.needs.some(n =>
      n.kind === "main" && n.source === e.id)).map(d => d.id);
    const inPresets = presets.filter(p => p.rows.some(item => item.state === "active" && item.name === e.name)).map(p => p.id);
    const via = rootServices.filter((_, i) => closure([roots[i]], table).has(e.id));
    const tier = e.state !== "active" ? "inactive" : core.has(e.id) ? "core"
      : e.protected ? "protected" : direct.length ? "shared" : "review";
    return { ...e, ready: graphs[0].mounted.includes(e.id), package: modulePackage(e.name),
      tier, via, inPresets, direct, ms: median(times.get(e.id)) };
  });
  return { entries: rows, presets, roots, modules: unique(graphs[0].modules) };
}

// Stable keys matter across upgrades. Timings are intentionally excluded from
// this structural comparison. No credential, session, environment or config fields.
export function compare(previous, current) {
  const changes = [];
  function diff(scope, before, after, key, project) {
    const older = new Map(before.map(v => [key(v), project(v)]));
    const newer = new Map(after.map(v => [key(v), project(v)]));
    for (const id of unique([...older.keys(), ...newer.keys()])) {
      if (JSON.stringify(older.get(id)) !== JSON.stringify(newer.get(id))) {
        changes.push({ scope, id, before: older.get(id) ?? null, after: newer.get(id) ?? null });
      }
    }
  }
  diff("host", previous.entries, current.entries, e => e.id, e => ({
    name: e.name, enabled: e.enabled, state: e.state, ready: e.ready, protected: e.protected,
    provides: unique(e.provides), needs: e.needs.map(n => [n.kind, n.service, n.source]).sort(),
  }));
  diff("preset", previous.presets, current.presets, p => p.id, p => [p.default, p.broken, p.rows]);
  diff("client", previous.modules, current.modules, m => m, m => m);
  return changes;
}

const csv = rows => "\uFEFF" + rows.map(row => row.map(v => {
  const value = String(v ?? "");
  return '"' + value.replaceAll('"', '""') + '"';
}).join(",")).join("\r\n") + "\r\n";

export const tiers = { core: "启动依赖", protected: "管理器保护", shared: "有直接依赖方", review: "需要核对副作用", inactive: "顶层未活动" };
export function tables(report) {
  const cost = new Map(report.packages.map(p => [p.name, p]));
  return {
    "plugins.csv": csv([["Host ID","模块","启用","握手时活动","清单状态","分类","管理器保护","启动链","服务","直接依赖方","同模块活动预设","激活跨度中位数 ms","归属包","包采样占比 %（不可跨行累加）","包存活分配采样 KiB（不可跨行累加）"],
      ...report.entries.map(e => [e.id,e.name,e.enabled,e.ready,e.state,tiers[e.tier],e.protected,e.via.join(" "),e.provides.join(" "),e.direct.join(" "),e.inPresets.join(" "),e.ms,e.package,cost.get(e.package)?.cpu,cost.get(e.package)?.kib])]),
    "services.csv": csv([["依赖方","层级","服务","实际提供方"],
      ...report.entries.flatMap(e => e.needs.map(n => [e.id,n.kind,n.service,n.source ?? "(unbound)"]))]),
    "presets.csv": csv([["预设","默认","预设错误","条目","模块","启用","状态"],
      ...report.presets.flatMap(p => p.rows.map(r => [p.id,p.default,p.broken,r.id,r.name,r.enabled,r.state]))]),
    "packages.csv": csv([["包","启动 CPU 样本占比中位数 %","启动结束存活分配采样中位数 KiB","对应 Host ID"],
      ...report.packages.map(p => [p.name,p.cpu,p.kib,p.ids.join(" ")])]),
  };
}
