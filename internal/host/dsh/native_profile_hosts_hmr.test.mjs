import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import test from "node:test";
import { installedPackageDir, officialModule, prepareNativeHostReload, refreshNativeHostProfile, resolveNativeProfile } from "./native_profile.mjs";

const runtime = process.env.DSH_MYGO_RUNTIME_ROOT;

test("real PluginManager and HMR reload refreshed native upload layers without duplicate services", { skip: !runtime, timeout: 20_000 }, async t => {
  const state = mkdtempSync(join(tmpdir(), "mygo-native-host-manager-"));
  let ctx;
  t.after(async () => {
    await ctx?.fiber.dispose();
    rmSync(state, { recursive: true, force: true });
  });
  const launch = await resolveNativeProfile(runtime, state, state);
  const managed = launch.resolvedProfile.profile;
  const original = readFileSync(managed.patchPath, "utf8");
  const [{ boot, initProfile, loadProfileDirectory, readProfilePatches }, { default: PluginManager }, { default: Hmr }, { default: Timer }, { FileUploads }] = await Promise.all([
    import(officialModule(runtime, "dsh-app-boot")), import(officialModule(runtime, "dsh-plugin-manager")),
    import(officialModule(runtime, "dsh-hmr")), import(officialModule(runtime, "cordis-plugin-timer")),
    import(officialModule(runtime, "dsh-client-file-upload")),
  ]);
  // Keep the actual package-manager/HMR profile limited to upload rows; the
  // full native profile remains a source fixture, so no user kernel starts.
  const dir = join(state, "reload-probe");
  const bundleName = "@dsh-mygo/upload-reload-probe";
  initProfile(dir, [bundleName]);
  const bundleDir = join(dir, "node_modules", bundleName);
  mkdirSync(bundleDir, { recursive: true });
  writeFileSync(join(bundleDir, "package.json"), JSON.stringify({ name: bundleName, version: "1.0.0", private: true,
    dsh: { bundle: { patch: "./cordis.patch.yml" } } }));
  const refresh = async enabled => {
    writeFileSync(managed.patchPath, original + "\n- " + JSON.stringify({ insert: enabled ? [{ id: "optional-live", name: "@deepseek-ai/dsh-experimental-liveshare" }] : [] }) + "\n");
    const plan = await refreshNativeHostProfile(runtime, managed.dir);
    const rows = plan.patches.flatMap(patch => patch.insert ?? []).filter(row => ["file-uploads", "file-upload"].includes(row.id));
    const patches = [{ insert: rows }];
    writeFileSync(join(bundleDir, "cordis.patch.yml"), JSON.stringify(patches));
    return { patches };
  };
  await refresh(false);
  const rootPath = join(dir, "cordis.yml");
  writeFileSync(rootPath, "[]\n");
  const profile = { name: "native-upload-reload-probe", dir, home: state, cwd: state, patchPath: join(dir, "cordis.patch.yml"),
    installAnchor: launch.resolvedProfile.installAnchor, startedBundles: loadProfileDirectory("fixture", dir, launch.resolvedProfile.installAnchor).layers.map(row => row.packageName),
    overlays: [], overlayPaths: [], telemetryDisabledEnv: undefined };
  const uploadRoutes = new Set();
  ctx = await boot("fixture", rootPath, readProfilePatches("fixture", profile), root => {
    root.provide("profileContext", profile);
    root.provide("appReady", { onReady(listener) { listener(); return () => {}; } });
    root.provide("agents", new Map());
    root.provide("attachments", {});
    root.provide("commands", { registerFileReceiptResolver() { return () => {}; } });
    root.provide("connection", { fetch: { register(route) {
      if (route.path === "/api/session/uploadFileBinary") uploadRoutes.add(route);
      return () => uploadRoutes.delete(route);
    } } });
  }, pathToFileURL(join(installedPackageDir(runtime, "@deepseek-ai/dsh"), "package.json")).href);
  await ctx.plugin(PluginManager, { fallbackRegistries: [] });
  await ctx.plugin(Timer);
  await ctx.plugin(Hmr, { root: [], ignored: [], debounce: 0 });
  await ctx.hmr.runExclusive(async () => {});
  assert.equal(ctx.fileUploads instanceof FileUploads, false);
  for (const enabled of [true, false]) {
    const result = await ctx.hmr.runExclusive(async () => {
      await prepareNativeHostReload(ctx, await refresh(enabled));
      return ctx.pluginManager.reload();
    });
    assert.deepEqual(result.warnings, []);
    assert.ok(result.restartReason === undefined || result.restartReason === "module-comparison");
    assert.equal(ctx.fileUploads instanceof FileUploads, enabled);
    assert.equal(typeof ctx.fileUploads.prompt, "function");
    assert.equal(uploadRoutes.size, enabled ? 1 : 0);
    assert.equal([...ctx.loader.entries()].filter(row => row.options.id === "file-uploads" && row.fiber?.state === 2).length, 1);
  }
});
