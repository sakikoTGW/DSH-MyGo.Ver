import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import test from "node:test";
import { installedPackageDir, officialModule, prepareNativeHostReload, refreshNativeHostProfile, resolveNativeProfile, validatePrimaryRuntime } from "./native_profile.mjs";
import { NATIVE_HOST_SERVICES_BUNDLE } from "./native_profile_hosts.mjs";

const runtime = process.env.DSH_MYGO_RUNTIME_ROOT;
const sdkTest = (name, fn) => test(name, { skip: !runtime, timeout: 20_000 }, fn);
const liveRow = { id: "optional-live", name: "@deepseek-ai/dsh-experimental-liveshare" };
const importRow = { id: "optional-import", name: "@deepseek-ai/dsh-deepseek-chat-import" };
const inserted = plan => plan.patches.flatMap(patch => patch.insert ?? []);

async function fixture(t) {
  const state = mkdtempSync(join(tmpdir(), "mygo-native-hosts-"));
  t.after(() => rmSync(state, { recursive: true, force: true }));
  const launch = await resolveNativeProfile(runtime, state, state);
  const dir = launch.resolvedProfile.profile.dir;
  const path = join(dir, "cordis.patch.yml");
  const appBoot = await import(officialModule(runtime, "dsh-app-boot"));
  const anchor = launch.resolvedProfile.installAnchor;
  const load = () => appBoot.loadProfileDirectory("dsh-mygo", dir, anchor);
  const rows = () => {
    const profile = load();
    return appBoot.composeEntries([...profile.layers.map(layer => layer.patches), profile.patches], () => {});
  };
  const base = readFileSync(path, "utf8");
  const select = optional => writeFileSync(path, base + "\n- " + JSON.stringify({ insert: optional }) + "\n");
  return { state, dir, path, appBoot, anchor, load, rows, base, select };
}

sdkTest("native Office tools keep the SDK's first-call installer and respect disabled providers", async t => {
  const f = await fixture(t);
  const web = installedPackageDir(runtime, "@deepseek-ai/dsh-web-app");
  const roster = readFileSync(join(web, "cordis.patch.yml"), "utf8");
  if (!roster.includes("@deepseek-ai/dsh-tool-workspace-dependencies")) return t.skip("no official workspace runtime in this SDK");
  const office = rows => rows.find(row => row.id === "skill-office");
  const tools = rows => rows.filter(row => row.name === "@deepseek-ai/dsh-tool-workspace-dependencies");
  const initial = f.rows();
  assert.equal(tools(initial).length, 1);
  const [tool] = tools(initial);
  assert.equal(tool.disabled.__jsExpr, "!process.env.DSH_PRIMARY_RUNTIME");
  assert.equal(tool.config.source.__jsExpr, "process.env.DSH_PRIMARY_RUNTIME");
  assert.equal(tool.config.root.__jsExpr, "dshHomePath('dsh-runtimes', 'dsh-primary-runtime')");
  assert.match(office(initial).config.pythonEnvironment.__jsExpr, /DSH_PRIMARY_RUNTIME/);
  const edited = f.base + "\n- id: workspace-dependencies\n  disabled: true\n";
  writeFileSync(f.path, edited);
  await refreshNativeHostProfile(runtime, f.dir);
  assert.equal(tools(f.rows())[0].disabled, true);
  assert.equal(office(f.rows()).config.pythonEnvironment, "user");
  assert.equal(readFileSync(f.path, "utf8"), edited);
  const invalid = { DSH_PRIMARY_RUNTIME: f.state };
  await validatePrimaryRuntime(runtime, invalid);
  assert.equal(invalid.DSH_PRIMARY_RUNTIME, undefined);
});

sdkTest("managed desktop preserves official question schemas, delivery guidance and recommendation providers", async t => {
  const f = await fixture(t);
  const web = installedPackageDir(runtime, "@deepseek-ai/dsh-web-app");
  const roster = readFileSync(join(web, "cordis.patch.yml"), "utf8");
  const rows = f.rows();
  for (const key of ["action-cards", "plugin-recommendations", "creation-recommendations", "deliverable-file-references"]) {
    const name = "@deepseek-ai/dsh-" + key;
    assert.equal(rows.filter(row => row.name === name).length, Number(roster.includes(name)), key);
  }
  const presets = readFileSync(join(f.dir, "node_modules/@dsh-mygo/native-agent-presets/cordis.patch.yml"), "utf8");
  const patches = JSON.parse(readFileSync(join(web, "package.json"), "utf8")).dsh.bundle.patch;
  for (const file of [patches].flat().filter(file => file.startsWith("./presets/"))) {
    assert.ok(presets.includes(readFileSync(join(web, file), "utf8").trimEnd()), file);
  }
});

sdkTest("fresh native profiles expose all seven new providers without selecting optional bundles or a listener", async t => {
  const f = await fixture(t);
  const rows = f.rows();
  for (const id of ["file-reference-local", "ui-trajectory", "ui-plugin-manager", "session-reference", "office-kit", "workspace-controller", "workspace-files"]) {
    assert.equal(rows.filter(row => row.id === id).length, 1, id);
  }
  const web = readFileSync(join(installedPackageDir(runtime, "@deepseek-ai/dsh-web-app"), "cordis.patch.yml"), "utf8");
  const expectsImport = web.includes("@deepseek-ai/dsh-deepseek-chat-import");
  assert.equal(rows.some(row => row.id === "deepseek-chat-import"), expectsImport);
  assert.equal(rows.some(row => row.id === "connection"), expectsImport);
  assert.equal(rows.some(row => row.name === "@deepseek-ai/dsh-host-webserver"), false);
  assert.equal(rows.find(row => row.id === "native-liveshare-viewer"), undefined);
  assert.equal(rows.find(row => row.id === "ui-layout"), undefined);
  const upload = rows.find(row => row.id === "file-uploads");
  assert.equal(upload.config.delegateOfficial, false);
  assert.match(upload.name, /delegateOfficial=false$/);
  const manifest = JSON.parse(readFileSync(join(f.dir, "package.json"), "utf8"));
  assert.equal(manifest.dsh.profile.bundles.filter(name => name === NATIVE_HOST_SERVICES_BUNDLE).length, 1);
  assert.ok(!manifest.dsh.profile.bundles.includes("@deepseek-ai/dsh-web-app"));
  assert.ok(!manifest.dsh.profile.bundles.some(name => /liveshare|deepseek-chat-import/.test(name)));
  const second = await refreshNativeHostProfile(runtime, f.dir);
  assert.equal(second.changed, false);
  assert.equal(readFileSync(f.path, "utf8"), f.base);
});

sdkTest("managed profile warm loads respect user edits, local bundle changes and removal", async t => {
  const f = await fixture(t);
  const resolve = async () => {
    const { profile } = (await resolveNativeProfile(runtime, f.state, f.state)).resolvedProfile;
    assert.deepEqual(profile, f.load(), "startup must return the same profile as a fresh SDK read");
    return f.appBoot.composeEntries([...profile.layers.map(layer => layer.patches), profile.patches]);
  };
  const office = rows => rows.filter(row => row.name === "@deepseek-ai/dsh-office-kit");
  const name = "@dsh-mygo/test-local-office";
  const dir = join(f.dir, "node_modules", name);
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, "package.json"), JSON.stringify({
    name, version: "1.0.0", private: true, dsh: { bundle: { patch: "./cordis.patch.yml" } },
  }));
  const editBundle = outputDirectory => writeFileSync(join(dir, "cordis.patch.yml"), JSON.stringify([
    { insert: [{ id: "local-office", name: "@deepseek-ai/dsh-office-kit", config: { outputDirectory } }] },
  ]));
  const manifestPath = join(f.dir, "package.json");
  const manifest = JSON.parse(readFileSync(manifestPath, "utf8"));
  editBundle("A");
  manifest.dsh.profile.bundles.push(name);
  writeFileSync(manifestPath, JSON.stringify(manifest));

  // The first resolve must replace the generated default with the alias. The
  // warm resolve must return that same effective profile.
  const changed = await resolve();
  assert.deepEqual(office(changed).map(row => row.id), ["local-office"]);
  assert.equal(office(changed)[0].config.outputDirectory, "A");
  assert.notEqual(office(changed)[0].disabled, true);
  assert.deepEqual(await resolve(), changed);

  const userPatch = f.base + "\n- id: local-office\n  disabled: true\n";
  writeFileSync(f.path, userPatch);
  assert.equal(office(await resolve())[0].disabled, true);
  editBundle("B");
  const [edited] = office(await resolve());
  assert.equal(edited.config.outputDirectory, "B");
  assert.equal(edited.disabled, true);

  // Leave the package installed but remove it from the profile selection.
  const current = JSON.parse(readFileSync(manifestPath, "utf8"));
  current.dsh.profile.bundles = current.dsh.profile.bundles.filter(bundle => bundle !== name);
  writeFileSync(manifestPath, JSON.stringify(current));
  assert.deepEqual(office(await resolve()).map(row => row.id), ["office-kit"]);
  assert.equal(readFileSync(f.path, "utf8"), userPatch);
});

sdkTest("legacy native uploads migrate once while preserving user configuration, conditions and comments", async t => {
  const f = await fixture(t);
  const legacy = f.base + `\n# user upload preferences\n- insert:\n    - id: file-uploads\n      name: './file-uploads.mjs' # upload module note\n      disabled: !!js process.env.MYGO_UPLOADS_OFF === '1'\n      config:\n        custom: retained\n    - id: my-office\n      name: '@deepseek-ai/dsh-office-kit'\n      disabled: true\n      config:\n        outputDirectory: 'D:/private-output'\n- id: workspace-files\n  disabled: true\n`;
  writeFileSync(f.path, legacy);
  const manifestPath = join(f.dir, "package.json");
  const manifest = JSON.parse(readFileSync(manifestPath, "utf8"));
  manifest.userMetadata = { retained: true };
  writeFileSync(manifestPath, JSON.stringify(manifest));
  const plan = await refreshNativeHostProfile(runtime, f.dir);
  assert.equal(plan.changed, true);
  const migrated = readFileSync(f.path, "utf8");
  assert.match(migrated, /# user upload preferences/);
  assert.match(migrated, /# upload module note/);
  assert.match(migrated, /!!js process\.env\.MYGO_UPLOADS_OFF === '1'/);
  assert.equal(readFileSync(f.path + ".uploads-migration.bak", "utf8"), legacy);
  const rows = f.rows();
  const uploads = rows.filter(row => row.id === "file-uploads");
  assert.equal(uploads.length, 1);
  assert.deepEqual(uploads[0].config, { custom: "retained" });
  assert.deepEqual(uploads[0].disabled, { __jsExpr: "process.env.MYGO_UPLOADS_OFF === '1'" });
  assert.match(uploads[0].name, /delegateOfficial=false$/);
  assert.equal(rows.filter(row => row.name === "@deepseek-ai/dsh-office-kit").length, 1);
  assert.deepEqual(rows.find(row => row.id === "my-office").config, { outputDirectory: "D:/private-output" });
  assert.equal(rows.find(row => row.id === "my-office").disabled, true);
  assert.equal(rows.find(row => row.id === "workspace-files").disabled, true);
  assert.deepEqual(JSON.parse(readFileSync(manifestPath, "utf8")).userMetadata, { retained: true });
  assert.equal((await refreshNativeHostProfile(runtime, f.dir)).changed, false);
  assert.equal(readFileSync(f.path, "utf8"), migrated);
  assert.equal(readFileSync(f.path + ".uploads-migration.bak", "utf8"), legacy);
});

sdkTest("legacy upload name overrides retain settings and comments above the generated layer", async t => {
  const f = await fixture(t);
  const source = f.base + "\n- " + JSON.stringify({ insert: [liveRow] }) + `\n- id: file-uploads\n  # keep module choice note\n  name: './file-uploads.mjs' # keep inline upload note\n  config:\n    retained: true\n`;
  writeFileSync(f.path, source);
  await refreshNativeHostProfile(runtime, f.dir);
  const migrated = readFileSync(f.path, "utf8");
  assert.match(migrated, /# keep module choice note/);
  assert.match(migrated, /# keep inline upload note/);
  const row = f.rows().find(row => row.id === "file-uploads");
  assert.match(row.name, /delegateOfficial=true$/);
  assert.deepEqual(row.config, { retained: true });
  assert.equal(readFileSync(f.path + ".uploads-migration.bak", "utf8"), source);
});

sdkTest("uncertain upload identities and explicit delegation conflicts fail before changing user configuration", async t => {
  const f = await fixture(t);
  for (const row of [
    { id: "file-uploads" },
    { id: "file-uploads", name: "./user-upload.mjs" },
    { id: "custom-native-upload", name: "./file-uploads.mjs" },
    { id: "file-uploads", name: "./file-uploads.mjs", config: { delegateOfficial: false } },
  ]) {
    const source = f.base + "\n- " + JSON.stringify({ insert: [liveRow, row] }) + "\n";
    writeFileSync(f.path, source);
    await assert.rejects(refreshNativeHostProfile(runtime, f.dir), /cannot safely migrate|conflicts with the official upload provider/);
    assert.equal(readFileSync(f.path, "utf8"), source);
  }
});

sdkTest("optional refresh selects the official browser roster, keeps existing rows and survives an independent profile reload", async t => {
  const f = await fixture(t);
  const user = f.base + "\n- " + JSON.stringify({ insert: [liveRow, {
    id: "custom-layout", name: "@deepseek-ai/dsh-client-ui-layout", disabled: true, config: { private: "retained" },
  }] }) + "\n";
  writeFileSync(f.path, user);
  const plan = await refreshNativeHostProfile(runtime, f.dir);
  assert.equal(readFileSync(f.path, "utf8"), user);
  const rows = f.rows();
  assert.ok(rows.some(row => row.id === "connection"));
  assert.ok(rows.some(row => row.id === "native-liveshare-viewer"));
  assert.equal(rows.find(row => row.id === "workspace-changes").name, "@deepseek-ai/dsh-workspace-changes");
  assert.equal(rows.find(row => row.id === "native-liveshare-viewer").config.runtimeRoot, runtime);
  assert.equal(rows.find(row => row.id === "file-uploads").config.delegateOfficial, true);
  assert.equal(rows.filter(row => row.name === "@deepseek-ai/dsh-client-file-upload").length, 1);
  assert.equal(rows.filter(row => row.name === "@deepseek-ai/dsh-client-ui-layout").length, 1);
  assert.deepEqual(rows.find(row => row.id === "custom-layout").config, { private: "retained" });
  assert.equal(rows.find(row => row.id === "custom-layout").disabled, true);
  const browserRows = inserted(plan).filter(row => row.id !== "file-uploads");
  for (const row of browserRows) {
    assert.ok(!/\bwebStartup\b/.test(JSON.stringify(row)), row.id);
    assert.ok(!["web-startup", "web-runtime", "webserver"].includes(row.id));
  }
  assert.ok(rows.some(row => row.name === "@deepseek-ai/dsh-client-ui-chat"));
  assert.ok(rows.some(row => row.name === "@deepseek-ai/dsh-client-ui-workspace"));
  for (const added of plan.added) {
    assert.equal(rows.filter(row => row.name === added.name).length, 1, added.name);
  }
  f.select([importRow]);
  await refreshNativeHostProfile(runtime, f.dir);
  const importOnly = f.rows();
  assert.ok(importOnly.some(row => row.id === "connection"));
  assert.equal(importOnly.find(row => row.id === "ui-layout"), undefined);
  assert.equal(importOnly.find(row => row.id === "native-liveshare-viewer"), undefined);
  assert.equal(importOnly.find(row => row.id === "workspace-changes"), undefined);
  assert.equal(importOnly.find(row => row.id === "file-uploads").config.delegateOfficial, false);
  f.select([{ ...liveRow, disabled: true }, { ...importRow, disabled: true }]);
  await refreshNativeHostProfile(runtime, f.dir);
  assert.equal(f.rows().find(row => row.id === "connection"), undefined);
  assert.equal(f.rows().find(row => row.id === "file-upload"), undefined);
});

sdkTest("real Cordis reload keeps a single upload service and preserves native and official receipt consumers", async t => {
  const f = await fixture(t);
  const { boot, recomposeProfile } = f.appBoot;
  const [{ FileUploads }, { CommandRuntime }, { AttachmentStore }] = await Promise.all([
    import(officialModule(runtime, "dsh-client-file-upload")), import(officialModule(runtime, "dsh-commands")),
    import(officialModule(runtime, "dsh-attachment")),
  ]);
  const rootPath = join(f.state, "upload-only.yml");
  writeFileSync(rootPath, "[]\n");
  const uploadPatches = async (selected, custom = 0) => {
    f.select(selected);
    const plan = await refreshNativeHostProfile(runtime, f.dir);
    const rows = inserted(plan).filter(row => ["file-uploads", "file-upload"].includes(row.id));
    // Profile config replaces the default object; URL fallback must still work.
    rows.find(row => row.id === "file-uploads").config = { retained: custom };
    return [{ insert: rows }];
  };
  const events = [], commandFiles = [];
  const agent = { id: "fixture-upload", session: { header: { origin: "user" }, append(type, data) { events.push({ type, data }); } } };
  const agents = new Map([[agent.id, agent]]);
  const routes = new Set(), stored = [];
  let ctx, coldResolves = 0;
  t.after(async () => { await ctx?.fiber.dispose(); });
  const attachments = {
    imageLimits: { mediaTypes: ["image/png"], maxImageBytes: 8, maxMessageImageBytes: 4 },
    isAttachmentError: () => false,
    async saveFileStream(request) {
      for await (const chunk of request.data) stored.push(...chunk);
      return { attachmentId: "file-ref", name: request.name };
    },
    async saveImages() { return [{ attachmentId: "image-ref", mediaType: "image/png" }]; },
  };
  ctx = await boot("upload-fixture", rootPath, await uploadPatches([]), async root => {
    root.provide("agents", agents);
    root.provide("attachments", attachments);
    await root.plugin(CommandRuntime);
    root.commands.register({ name: "upload-fixture", description: "Receive one staged upload", input: { hint: "file", attachments: true },
      handler(invocation) { commandFiles.push(invocation.attachments); return { kind: "success" }; } });
    root.provide("connection", { fetch: { register(route) { routes.add(route); return () => routes.delete(route); } } });
    // Register before the adapter decorates the official service, as a waiting
    // SessionController may do. This resolver must survive adapter-only reloads.
    root.inject(["fileUploads"], child => child.effect(() => child.fileUploads.registerAgentResolver(async id => {
      assert.equal(id, agent.id);
      coldResolves++;
      agents.set(agent.id, agent);
      return agent;
    })));
  }, pathToFileURL(join(installedPackageDir(runtime, "@deepseek-ai/dsh"), "package.json")).href);
  assert.equal(ctx.fileUploads instanceof FileUploads, false);
  assert.equal(routes.size, 0);
  let iteration = 0;
  for (const enabled of [true, false, true, false]) {
    const selected = enabled ? [liveRow] : [];
    const patches = await uploadPatches(selected);
    await prepareNativeHostReload(ctx, { patches });
    const result = await recomposeProfile(ctx, patches, "upload-fixture");
    assert.deepEqual(result.warnings, []);
    assert.equal(ctx.fileUploads instanceof FileUploads, enabled);
    assert.equal(routes.size, enabled ? 1 : 0);
    assert.equal(typeof ctx.commands.fileReceipts.resolver, "function");
    for (const row of ctx.loader.entries()) if (["file-uploads", "file-upload"].includes(row.options.id)) {
      assert.equal(row.fiber.state, 2, row.options.id);
    }
    assert.equal(typeof ctx.fileUploads.prompt, "function", "native prompt decoration remains present");
    const receipt = await ctx.fileUploads.uploadStream({ sessionId: agent.id, name: "native.txt", data: { async *[Symbol.asyncIterator]() { yield new Uint8Array([1, 2, 3]); } } });
    const resolved = ctx.fileUploads.resolve(agent, receipt.receiptId);
    assert.deepEqual(resolved, { type: "file", attachment: { attachmentId: "file-ref", name: "native.txt" } });
    const admitted = await AttachmentStore.prototype.admitPromptContent.call(attachments, [resolved]);
    assert.deepEqual(admitted, [resolved], "real official prompt admission must retain the file part");
    const outcome = await ctx.commands.execute(agent, "/upload-fixture", [{ type: "file", receiptId: receipt.receiptId }], new AbortController().signal);
    assert.equal(outcome.result.kind, "success");
    assert.deepEqual(commandFiles.at(-1), [resolved]);
    if (enabled) {
      const service = ctx.fileUploads[Symbol.for("cordis.original")];
      const beforeCold = coldResolves;
      await recomposeProfile(ctx, await uploadPatches(selected, ++iteration), "upload-fixture");
      assert.equal(ctx.fileUploads[Symbol.for("cordis.original")], service, "only the native decorator should restart");
      assert.deepEqual(ctx.fileUploads.resolve(agent, receipt.receiptId), resolved, "pending receipts survive native decorator reload");
      agents.delete(agent.id);
      const route = [...routes][0];
      const response = await route.fetch(new Request("http://fixture/api/session/uploadFileBinary?sessionId=" + agent.id, {
        method: "POST", headers: { "content-type": "application/octet-stream" }, body: new Uint8Array([7, 8]),
      }));
      assert.equal(response.status, 200);
      assert.equal((await response.json()).ok, true);
      assert.equal(coldResolves, beforeCold + 1, "cold resolver survives native decorator reload");
    }
    await assert.rejects(ctx.fileUploads.uploadImageStream({ sessionId: agent.id, mediaType: "image/png", data: {
      async *[Symbol.asyncIterator]() { yield new Uint8Array(5); },
    } }), error => error.code === "session/attachment-invalid" && error.details.reason === "IMAGE_TOO_LARGE");
  }
  assert.ok(stored.includes(7), "the real official upload HTTP handler must reach the decorated native service");
  assert.equal(events.filter(event => event.type === "command/run").length, 4);
});

sdkTest("real Loader conditions change upload owner even when user config omits the delegation field", async t => {
  const f = await fixture(t);
  const { FileUploads } = await import(officialModule(runtime, "dsh-client-file-upload"));
  const path = join(f.state, "conditional-upload.yml");
  writeFileSync(path, "[]\n");
  f.select([{ ...liveRow, disabled: { __jsExpr: "ctx.get('mygoUploadOff')" } }]);
  const plan = await refreshNativeHostProfile(runtime, f.dir);
  const rows = inserted(plan).filter(row => ["file-uploads", "file-upload"].includes(row.id));
  rows.find(row => row.id === "file-uploads").config = { retained: true };
  const patches = [{ insert: rows }];
  let routes = 0;
  const ctx = await f.appBoot.boot("conditional-upload", path, patches, root => {
    root.provide("mygoUploadOff", true);
    root.provide("agents", new Map());
    root.provide("attachments", {});
    root.provide("commands", { registerFileReceiptResolver() { return () => {}; } });
    root.provide("connection", { fetch: { register() { routes++; return () => routes--; } } });
  }, pathToFileURL(join(installedPackageDir(runtime, "@deepseek-ai/dsh"), "package.json")).href);
  try {
    for (const disabled of [false, true, false, true]) {
      ctx.set("mygoUploadOff", disabled);
      await prepareNativeHostReload(ctx, { patches });
      const result = await f.appBoot.recomposeProfile(ctx, patches, "conditional-upload");
      assert.deepEqual(result.warnings, []);
      assert.equal(ctx.fileUploads instanceof FileUploads, !disabled);
      assert.equal(routes, disabled ? 0 : 1);
      assert.equal(typeof ctx.fileUploads.prompt, "function");
    }
  } finally { await ctx.fiber.dispose(); }
});

sdkTest("upload reload handover preserves an explicit custom provider", async t => {
  const f = await fixture(t);
  const plugin = join(f.state, "user-upload.mjs");
  writeFileSync(plugin, 'export function apply(ctx) { ctx.provide("fileUploads", { custom: true }); }\n');
  const path = join(f.state, "custom-upload.yml");
  writeFileSync(path, "[]\n");
  const ctx = await f.appBoot.boot("custom-upload", path, [{ insert: [{ id: "file-uploads", name: pathToFileURL(plugin).href }] }], undefined,
    pathToFileURL(join(installedPackageDir(runtime, "@deepseek-ai/dsh"), "package.json")).href);
  try {
    const plan = await refreshNativeHostProfile(runtime, f.dir);
    await prepareNativeHostReload(ctx, plan);
    assert.equal(ctx.fileUploads.custom, true);
    assert.equal([...ctx.loader.entries()].find(row => row.options.id === "file-uploads").fiber.state, 2);
  } finally { await ctx.fiber.dispose(); }
});
