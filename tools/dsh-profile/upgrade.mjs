// node tools/dsh-profile/upgrade.mjs <baseline-root> <candidate-root> [changes.json]
import assert from "node:assert/strict";
import { writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { measure } from "./measure.mjs";
import { compare, inspectGraphs } from "./report.mjs";

// Keep structural changes visible even when a candidate fails a desktop
// requirement. Optional child services and changes of provider are allowed.
export function desktopIssues(graph) {
  const issues = [];
  for (const id of graph.roots) {
    const entry = graph.entries.find(e => e.id === id);
    if (!entry?.enabled || entry.state !== "active" || !entry.ready) issues.push("Host not ready: " + id);
  }
  for (const entry of graph.entries) {
    if (entry.enabled && entry.state === "failed") issues.push("Host failed: " + entry.id);
  }
  for (const id of ["standard", "ptc", "cordis", "minimal"]) {
    if (!graph.presets.some(p => p.id === id && !p.broken)) issues.push("Unavailable preset: " + id);
  }
  const defaults = graph.presets.filter(p => p.default);
  if (defaults.length !== 1 || defaults[0].id !== "standard") issues.push("Expected standard as the default preset");
  for (const name of ["chat", "trajectory"]) {
    if (!graph.modules.includes("@deepseek-ai/dsh-client-ui-" + name)) issues.push("Missing client module: " + name);
  }
  return issues;
}

async function inspect(path) {
  const { dsh, cordis, runs } = await measure(resolve(path), ["graph"]);
  const graph = inspectGraphs(runs);
  return { dsh, cordis, ...graph };
}

if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) {
  const [baseline, candidate, output] = process.argv.slice(2);
  assert(baseline && candidate, "supply baseline and candidate DSH roots");
  const before = await inspect(baseline);
  const after = await inspect(candidate);
  const changes = compare(before, after);
  const summary = g => ({ dsh: g.dsh, cordis: g.cordis, issues: desktopIssues(g) });
  const report = { baseline: summary(before), candidate: summary(after), changes };
  if (output) writeFileSync(output, JSON.stringify(report, null, 2) + "\n");
  console.log(JSON.stringify({ ...report, changes: changes.length }));
  for (const { scope, id, before, after } of changes) {
    console.log(scope, before === null ? "+" : after === null ? "-" : "~", id);
  }
  if (report.baseline.issues.length || report.candidate.issues.length) process.exitCode = 1;
}
