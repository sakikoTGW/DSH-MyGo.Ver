// Compare the two app-boot read paths with one fixed desktop profile.
// The observed time ends at the ready handshake. The subsequent turn, fork
// and inventory checks qualify the sample without entering the measurement.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { runHost, withProfile } from "../../scripts/check-dsh-compat.mjs";

const [, , sdk, payload, output, count = "3"] = process.argv;
assert(sdk && payload && output, "usage: paired-startup.mjs <DSH root> <primary-runtime> <new report.json> [pairs]");
assert.equal(process.platform, "win32");
const pairs = Number(count);
assert(Number.isInteger(pairs) && pairs >= 2 && pairs <= 20);
assert(!existsSync(output), "choose a new output file");
const root = resolve(sdk), primaryRuntime = resolve(payload);
const read = path => JSON.parse(readFileSync(path, "utf8"));
const version = read(join(root, "node_modules/@deepseek-ai/dsh/package.json")).version;
const manifest = read(join(primaryRuntime, "runtime.json"));
assert.equal(manifest.desktopVersion, version);
assert.equal(manifest.node, process.versions.node);
const source = fileURLToPath(new URL("../../internal/host/dsh/", import.meta.url));
const scratch = mkdtempSync(join(tmpdir(), "mygo-paired-"));
const cwd = join(scratch, "work");
const adapter = join(scratch, "bridge.mjs");
const report = { version, node: process.version, samples: [] };
let baseline;

function row({ entryId, moduleName, enabled, fiberPhase }) {
  // The two local adapters live under the per-run settings directory.
  const name = moduleName.startsWith("file:") ? "./" + moduleName.split("/").at(-1) : moduleName;
  return { entryId, name, enabled, fiberPhase };
}

async function sample(pair, cache) {
  // Change only a disposable bridge. Both arms link exactly the same SDK.
  const bridge = readFileSync(join(source, "bridge.mjs"), "utf8");
  const gate = 'unified ? officialModule(runtimeRoot, "dsh-app-boot") : undefined';
  assert.equal(bridge.split(gate).length, 2);
  const marker = 'await emitStartup("profile");';
  assert.equal(bridge.split(marker).length, 2);
  writeFileSync(adapter, bridge.replace(gate, cache ? gate : "undefined").replace(marker,
    'if (Boolean(releaseBootCache) !== ' + cache + ') throw new Error("unexpected app-boot read path");\n' + marker));
  assert.deepEqual(readdirSync(cwd), []);
  const run = { pair, cache };
  await withProfile(scratch, (dir, provider) => runHost({ root, version }, dir, false, provider, null, {
    unified: true, primaryRuntime, adapter, cwd,
    async verify({ readyMs, call, definitions }) {
      const inventory = await call("pluginInventory", "list");
      const entries = inventory.entries.map(row);
      const presets = inventory.agentPresets.map(p => ({ id: p.id, isDefault: p.isDefault, rows: p.rows.map(row) }));
      assert(definitions.some(tool => tool.name === "load_workspace_dependencies"));
      assert(!existsSync(join(dir, "workspace/dsh-runtimes/dsh-primary-runtime")));
      const contract = { entries, presets, definitions };
      if (baseline) assert.deepEqual(contract, baseline, "Host, preset or tool definitions diverged");
      else {
        baseline = contract;
        report.contract = {
          hostRows: entries.length, activeRows: entries.filter(e => e.fiberPhase === "active").length,
          presets: presets.map(p => p.id), tools: definitions.map(t => t.name),
          sha256: createHash("sha256").update(JSON.stringify(contract)).digest("hex"),
        };
      }
      run.readyMs = readyMs;
    },
  }));
  if (pair > 0) report.samples.push(run);
}

try {
  mkdirSync(cwd);
  mkdirSync(join(scratch, ".git"));
  for (const file of readdirSync(source)) {
    if (file.endsWith(".mjs") && !file.endsWith(".test.mjs")) copyFileSync(join(source, file), join(scratch, file));
  }
  for (let pair = 0; pair <= pairs; pair++) {
    // Discard one warm-up pair. Reverse the order on every subsequent pair.
    await sample(pair, pair % 2 === 0);
    await sample(pair, pair % 2 !== 0);
  }
  writeFileSync(output, JSON.stringify(report, null, 2) + "\n", { flag: "wx" });
  console.table(report.samples);
} finally {
  rmSync(scratch, { recursive: true, force: true, maxRetries: 4, retryDelay: 150 });
}
