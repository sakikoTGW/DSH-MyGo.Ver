import test from "node:test";
import assert from "node:assert/strict";
import { closure, analyze, compare, inspectGraphs, tables } from "./report.mjs";
import { desktopIssues } from "./upgrade.mjs";

function fixture() {
  const entries = ["sessionController","clientModules","typertGateway","optional"].map((service, i) => ({
    id: service, name: "@scope/bundle/"+i, state: "active", enabled: true, protected: false,
    provides: [service], needs: [], span: { start: 2, loaded: 3, settled: 5 },
  }));
  entries[0].needs = [
    {kind:"main",service:"typertGateway",source:"typertGateway"},
    {kind:"child",service:"optional",source:"optional"},
  ];
  const graph = { mode:"graph", graph:{entries,presets:[]}, modules:["a"], mounted:entries.map(e=>e.id) };
  return { runs: [{mode:"plain"}, {mode:"plain"}, graph, structuredClone(graph),
    { mode:"samples", samples:{packages:[{name:"@scope/bundle",ticks:15,bytes:2048}],inclusive:{}} }] };
}
test("closure follows committed main dependencies only and handles cycles", () => {
  const rows = fixture().runs[2].graph.entries;
  rows[2].needs = [{kind:"main",service:"sessionController",source:"sessionController"}];
  const map = new Map(rows.map(e => [e.id, e]));
  assert.deepEqual([...closure(["sessionController"],map)],["sessionController","typertGateway"]);
});
test("sampling stays at package scope even when the module has several subpaths", () => {
  const report = analyze(fixture());
  assert.equal(report.packages.length,1);
  assert.equal(report.packages[0].ids.length,4);
  assert.equal(report.packages[0].kib,2);
  assert.equal(report.entries[3].tier,"review");
  assert.equal(report.entries[3].direct.length,0);
  assert.equal(report.entries[2].direct[0],"sessionController");
  assert.equal(tables(report)["services.csv"].trim().split("\n").length,3);
});
test("upgrade checks run without profiling and distinguish missing services from optional changes", () => {
  const run = fixture().runs[2];
  run.graph.presets = ["standard", "minimal", "ptc", "cordis"].map(id =>
    ({ id, default: id === "standard", broken: false, rows: [] }));
  run.modules = ["@deepseek-ai/dsh-client-ui-chat", "@deepseek-ai/dsh-client-ui-trajectory"];
  run.graph.entries[0].needs[1].source = null;
  const graph = inspectGraphs([run]);
  assert.deepEqual(desktopIssues(graph), []);
  graph.entries[0].ready = false;
  graph.entries[3].state = "failed";
  graph.presets[1].broken = true;
  graph.presets[2].default = true;
  graph.modules.pop();
  assert.deepEqual(desktopIssues(graph), [
    "Host not ready: sessionController", "Host failed: optional", "Unavailable preset: minimal",
    "Expected standard as the default preset", "Missing client module: trajectory",
  ]);
  run.graph.entries[0].needs[0].source = null;
  assert.throws(() => inspectGraphs([run]), /Unbound main injection/);
});
test("a changing graph, absent providers and missing spans are reported", () => {
  for (const change of [e => { e.state="failed"; }, e => { e.provides=[]; }, e=>{ delete e.span; }]) {
    const input=fixture();
    change(input.runs[3].graph.entries[0]);
    assert.throws(()=>analyze(input));
  }
});
test("upgrade compares bindings, presets and client modules without flagging time noise", () => {
  const previous=analyze(fixture());
  const current=structuredClone(previous);
  current.entries.reverse();
  current.entries[0].ms=800;
  assert.deepEqual(compare(previous,current),[]);
  current.entries.at(-1).needs[0].source="other";
  current.presets.push({id:"extra",rows:[]});
  current.modules=[];
  assert.deepEqual(compare(previous,current).map(c=>c.scope),["host","preset","client"]);
})
