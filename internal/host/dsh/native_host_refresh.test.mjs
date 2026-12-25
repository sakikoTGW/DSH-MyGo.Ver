import assert from "node:assert/strict";
import test from "node:test";
import { AsyncLocalStorage } from "node:async_hooks";
import { EventEmitter } from "node:events";
import { mkdtempSync, readFileSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createNativeHostRefresh } from "./administration.mjs";
import { officialModule, resolveNativeProfile } from "./native_profile.mjs";

const runtime = process.env.DSH_MYGO_RUNTIME_ROOT;
test("native refresh leaves the emitter's HMR transaction, waits for its official file lock and updates dependencies", { skip: !runtime, timeout: 20_000 }, async t => {
  const state = mkdtempSync(join(tmpdir(), "mygo-native-refresh-queue-"));
  let refresh;
  t.after(async () => { await refresh?.close(); rmSync(state, { recursive: true, force: true }); });
  const launch = await resolveNativeProfile(runtime, state, state);
  const profile = launch.resolvedProfile.profile;
  const path = profile.patchPath, base = readFileSync(path, "utf8");
  const defaults = readFileSync(join(profile.dir, "node_modules", "@dsh-mygo", "native-host-services", "cordis.patch.yml"), "utf8");
  const events = new EventEmitter(), als = new AsyncLocalStorage(), delivered = [];
  let calls = 0, operations = Promise.resolve();
  const hmr = { runExclusive(operation) {
    assert.equal(als.getStore(), undefined, "the listener must not inherit the caller's HMR transaction");
    const task = operations.then(() => als.run(true, operation));
    operations = task.catch(() => {});
    return task;
  } };
  const root = {
    get: name => ({ profileContext: profile, hmr })[name],
    on(name, callback) { events.on(name, callback); return () => events.off(name, callback); },
    pluginManager: { async reload() { assert.equal(als.getStore(), true); calls++; return { warnings: [] }; } },
  };
  refresh = await createNativeHostRefresh(root, { runtimeRoot: runtime, emitEvent: event => delivered.push(event) });
  const { withFileLock } = await import(officialModule(runtime, "dsh-atomic-write"));
  await withFileLock(join(profile.dir, "package.json"), async () => {
    await hmr.runExclusive(async () => {
      writeFileSync(path, base + '\n- insert:\n    - id: fixture-import\n      name: "@deepseek-ai/dsh-deepseek-chat-import"\n');
      events.emit("plugin-manager/changed", { reason: "bundle" });
      assert.equal(refresh.revision, 1);
      assert.equal(calls, 0, "the event must not wait recursively on the emitter's file lock");
    });
  });
  await refresh.flush();
  assert.equal(calls, 1);
  assert.equal(delivered.at(-1).type, "native/host-services-refreshed");
  assert.equal(delivered.at(-1).raw.features.deepseekChatImport.enabled, true);
  const layerPath = join(profile.dir, "node_modules", "@dsh-mygo", "native-host-services", "cordis.patch.yml");
  assert.match(readFileSync(layerPath, "utf8"), /dsh-client-connection/);
  await withFileLock(join(profile.dir, "package.json"), async () => {
    writeFileSync(path, base);
    events.emit("plugin-manager/changed", { reason: "bundle" });
  });
  await refresh.flush();
  assert.equal(calls, 2);
  assert.equal(readFileSync(layerPath, "utf8"), defaults, "removing the custom entry restores this SDK's exact defaults");
  await refresh.schedule(true);
  assert.equal(calls, 3, "another Host may have refreshed the shared layer on disk while this Host still needs to apply it");
  await refresh.close();
  events.emit("plugin-manager/changed");
  assert.equal(refresh.revision, 3);
});
