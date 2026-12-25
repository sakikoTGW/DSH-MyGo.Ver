// node scripts/check-single-dsh.mjs [--round-trip] <installed-dsh-root> [...]
// A normal run gives each version a clean profile. A round trip keeps one
// profile across upgrades and rollbacks. No desktop, real account or external model.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { promisify } from "node:util";
import { installedPackageDir } from "../internal/host/dsh/native_profile.mjs";
import { runHost, withProfile } from "./check-dsh-compat.mjs";

// Sample the Host PID only, after the turn, fork and plugin reload have settled.
// Private bytes are committed memory. The working set includes shared pages.
async function memory(pid) {
  if (process.platform !== "win32") return { sampled: false };
  assert(Number.isSafeInteger(pid) && pid > 0);
  await delay(3000);
  const { stdout } = await promisify(execFile)("powershell.exe", ["-NoProfile", "-NonInteractive", "-Command", `
    $ErrorActionPreference = 'Stop'
    $hostProcess = Get-Process -Id ${pid}
    for ($i = 0; $i -lt 5; $i++) {
      $hostProcess.Refresh()
      Write-Output "$($hostProcess.WorkingSet64) $($hostProcess.PrivateMemorySize64)"
      if ($i -lt 4) { Start-Sleep -Milliseconds 500 }
    }
  `], { windowsHide: true, timeout: 15000 });
  const samples = stdout.trim().split(/\r?\n/).map(line => line.split(" ").map(Number));
  assert.equal(samples.length, 5);
  assert(samples.every(row => row.length === 2 && row.every(n => Number.isSafeInteger(n) && n > 0)));
  const medianMiB = column => Math.round(samples.map(row => row[column]).sort((a, b) => a - b)[2] / 104857.6) / 10;
  return { samples: samples.length, medianWorkingSetMiB: medianMiB(0), medianPrivateMiB: medianMiB(1) };
}

async function verifyRoles({ call, request, modules }, { modern }, first, last) {
  const admin = (service, method, ...args) => request("admin-call", { service, method, args });
  // Interleave the two roles to catch accidentally shared request authorization.
  const denied = { code: "native/wrong-runtime" };
  const [account, doc, plugins, tasks] = await Promise.all([
    admin("account", "getState"), admin("settings", "describe"),
    admin("pluginManager", "listPlugins"), call("schedule", "catalog"),
    assert.rejects(call("settings", "describe"), denied),
    assert.rejects(admin("schedule", "catalog"), denied),
  ]);
  assert.equal(account.status, "signed-out");
  assert.equal(doc.writable, true);
  assert(doc.namespaces.some(n => n.ns === "ui-theme"));
  assert.deepEqual(tasks, []);
  const catalog = await call("session", "modelCatalog");
  assert(catalog.groups.some(group => group.models.length), "no selectable model");
  await call("session", "initializeDefaultModel");
  const bundles = await admin("pluginManager", "listBundles");
  assert(Array.isArray(bundles), "missing installed bundles");
  if (modern) {
    const { presets } = await call("agentPresets", "list");
    assert(presets.some(p => p.id === "chat" && !p.broken), "missing official chat preset");
    const { entries } = await call("pluginInventory", "list");
    const expected = ["dsh-deepseek-chat-import", "dsh-client-ui-react"];
    if (process.platform === "win32") expected.push("dsh-cua-windows");
    for (const pkg of expected) {
      assert(entries.some(e => e.moduleName === "@deepseek-ai/" + pkg && e.enabled && e.fiberPhase === "active"), pkg);
    }
    assert(!entries.some(e => e.moduleName === "@deepseek-ai/dsh-host-webserver" && e.fiberPhase === "active"));
    assert(modules().includes("@deepseek-ai/dsh-deepseek-chat-import"));
    const limits = await call("remote", "invoke", { namespace: "deepseekChatImport", method: "limits", args: [] });
    assert(limits.maxUploadBytes > 0);
  }

  // Observe both the ordinary workspace inventory and the active client graph.
  const name = "@deepseek-ai/dsh-client-ui-trajectory";
  const matches = plugins.filter(p => p.moduleName === name && !p.readOnlyReason);
  assert.equal(matches.length, 1, "expected one configurable official trajectory plugin");
  const [plugin] = matches;
  // Every non-final Host leaves this plugin disabled. Inspect the new Host
  // before toggling anything, including the graph consumed by the desktop.
  assert.equal(plugin.enabled, first, "trajectory preference lost across restarts");
  const { entries } = await call("pluginInventory", "list");
  const initial = entries.find(row => row.entryId === plugin.entryId);
  assert.equal(initial?.enabled, first, "trajectory inventory disagrees with plugin manager");
  assert.equal(initial.fiberPhase === "active", first, "unexpected trajectory activation");
  assert.equal(modules().includes(name), first, "unexpected trajectory client module");
  // Exercise a live toggle even when the final state equals the initial one.
  const changes = first === last ? [!first, last] : [last];
  for (const enabled of changes) {
    const changed = await admin("pluginManager", "setPluginEnabled", plugin.entryId, enabled);
    assert.equal(changed.application, "applied", JSON.stringify(changed));
    const deadline = performance.now() + 10000;
    for (;;) {
      const { entries } = await call("pluginInventory", "list");
      const current = entries.find(row => row.entryId === plugin.entryId);
      if (current?.enabled === enabled && (current.fiberPhase === "active") === enabled &&
          modules().includes(name) === enabled) break;
      assert(performance.now() < deadline, "trajectory did not switch to " + enabled + ": " + JSON.stringify(current));
      await delay(100);
    }
  }
  return { account: account.status, namespaces: doc.namespaces.length, plugins: plugins.length,
    schedules: tasks.length, wrongRuntimeRejections: 2, toggled: name, initialEnabled: first, changes };
}

const args = process.argv.slice(2);
const roundTrip = args[0] === "--round-trip";
if (roundTrip) args.shift();
assert(args.length >= (roundTrip ? 2 : 1), "supply installed DSH roots (at least two for --round-trip)");
const runtimes = args.map(arg => {
  const root = resolve(arg);
  const { version } = JSON.parse(readFileSync(join(installedPackageDir(root, "@deepseek-ai/dsh"), "package.json"), "utf8"));
  // The 0.2 line shipped chat import and CUA as separate bundles. Keep the
  // integrated desktop contract mandatory when testing future DSH releases.
  return { root, version, modern: !/^0\.2\./.test(version) };
});
const plans = roundTrip ? [[...runtimes, ...runtimes.slice(0, -1).reverse()]] : runtimes.map(r => [r]);
for (const plan of plans) {
  const scratch = mkdtempSync(join(tmpdir(), "mygo-single-"));
  try {
    await withProfile(scratch, async (dir, provider) => {
      const priorForks = [];
      for (const [i, runtime] of plan.entries()) {
        const hosts = [];
        const result = await runHost(runtime, dir, false, provider, priorForks, {
          unified: true,
          async verify(host) {
            const checks = await verifyRoles(host, runtime, i === 0, i === plan.length - 1);
            const usage = roundTrip ? { sampled: false } : await memory(host.pid);
            hosts.push({ pid: host.pid, readyMs: host.readyMs, ...checks, memory: usage });
          },
        });
        assert.equal(hosts.length, 1);
        if (runtime.modern && process.platform === "win32") assert(result.tools.includes("cua_run_code"), "missing Windows CUA tool");
        priorForks.push({ id: result.session, prompt: result.prompt });
        console.log(JSON.stringify({ version: runtime.version, hosts, modelTools: result.tools.length }));
      }
    });
  } finally {
    rmSync(scratch, { recursive: true, force: true, maxRetries: 3 });
  }
}
