import assert from "node:assert/strict";
import fs, { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createRequire, syncBuiltinESMExports } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import test from "node:test";
import { installedPackageDir, officialModule, resolveNativeProfile, runtimeHas } from "./native_profile.mjs";

function runtimeFixture(t) {
  const root = mkdtempSync(join(tmpdir(), "mygo-runtime-layout-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const pkg = (dir, manifest) => {
    mkdirSync(dir, { recursive: true });
    writeFileSync(join(dir, "package.json"), JSON.stringify(manifest));
    return dir;
  };
  const dsh = pkg(join(root, "node_modules", "@deepseek-ai", "dsh"), { name: "@deepseek-ai/dsh" });
  return { root, dsh, pkg };
}

test("a project install resolves the hoisted package", (t) => {
  const { root, pkg } = runtimeFixture(t);
  const hoisted = pkg(join(root, "node_modules", "@deepseek-ai", "dsh-llm"), { name: "@deepseek-ai/dsh-llm" });
  assert.equal(installedPackageDir(root, "@deepseek-ai/dsh-llm"), hoisted);
});

test("a global npm install resolves the package nested under dsh", (t) => {
  // npm install -g keeps the kernel's dependencies inside its own folder.
  const { root, dsh, pkg } = runtimeFixture(t);
  const nested = pkg(join(dsh, "node_modules", "@deepseek-ai", "dsh-platform-client"), {
    name: "@deepseek-ai/dsh-platform-client",
    exports: { ".": "./lib/index.js", "./headers": "./lib/headers.js" },
  });
  assert.equal(installedPackageDir(root, "@deepseek-ai/dsh-platform-client"), nested);
  assert.equal(runtimeHas(root, "@deepseek-ai/dsh-platform-client/headers"), true);
  assert.equal(runtimeHas(root, "@deepseek-ai/dsh-platform-client/missing"), false);
});

test("the copy the kernel imports wins over a hoisted duplicate", (t) => {
  const { root, dsh, pkg } = runtimeFixture(t);
  pkg(join(root, "node_modules", "@deepseek-ai", "dsh-llm"), { name: "@deepseek-ai/dsh-llm", version: "1.0.0" });
  const nested = pkg(join(dsh, "node_modules", "@deepseek-ai", "dsh-llm"), { name: "@deepseek-ai/dsh-llm", version: "2.0.0" });
  assert.equal(installedPackageDir(root, "@deepseek-ai/dsh-llm"), nested);
});

test("a package the runtime lacks reports the hoisted path and no specifier", (t) => {
  const { root } = runtimeFixture(t);
  const expected = join(root, "node_modules", "@deepseek-ai", "dsh-absent");
  assert.equal(installedPackageDir(root, "@deepseek-ai/dsh-absent"), expected);
  assert.equal(dirname(expected), join(root, "node_modules", "@deepseek-ai"));
  assert.equal(runtimeHas(root, "@deepseek-ai/dsh-absent"), false);
});

const installedRuntime = process.env.DSH_MYGO_RUNTIME_ROOT;
const registryId = "agent-preset-registry";
test("native uploads enforce SDK limits, preserve failures, cancel receipts and refresh owned code", { skip: !installedRuntime }, async (t) => {
  const { state, path } = await installedProfile(t);
  const uploadPath = join(dirname(path), "file-uploads.mjs");
  const current = readFileSync(uploadPath, "utf8");
  writeFileSync(uploadPath, "// adapter from an older desktop build\n");
  const profile = readFileSync(path, "utf8");
  await resolveNativeProfile(installedRuntime, state, state);
  assert.equal(readFileSync(uploadPath, "utf8"), current);
  assert.equal(readFileSync(path, "utf8"), profile, "adapter refresh must preserve settings");
  const { apply } = await import(new URL("file:///" + uploadPath.replaceAll("\\", "/")));
  const agent = { id: "upload-session", session: { header: { origin: "user" } } };
  let service, writes = 0;
  const ref = { attachmentId: "image", mediaType: "image/png", name: "image.png" };
  const attachments = {
    imageLimits: { mediaTypes: ["image/png"], maxImageBytes: 8, maxMessageImageBytes: 4 },
    isAttachmentError: error => error?.attachment === true,
    async saveImages() { writes++; return [ref]; },
  };
  const ctx = {
    agents: new Map([[agent.id, agent]]), attachments,
    provide(_name, value) { service = value; },
    effect() {}, on() {},
  };
  apply(ctx);
  const upload = (bytes, signal) => service.uploadImageStream({
    sessionId: agent.id, mediaType: "image/png", signal,
    data: { async *[Symbol.asyncIterator]() { yield new Uint8Array(bytes); } },
  });
  await assert.rejects(upload(5), error => error.code === "session/attachment-invalid" && error.details.reason === "IMAGE_TOO_LARGE");
  assert.equal(writes, 0, "oversized bytes must not reach storage");
  attachments.imageLimits.maxMessageImageBytes = 16;
  await assert.rejects(upload(9), error => error.details.reason === "IMAGE_TOO_LARGE");
  const stored = await upload(4);
  assert.ok(stored.receiptId);
  assert.deepEqual(stored.image, ref);
  attachments.saveImages = async () => { throw Object.assign(new Error("invalid image content"), { attachment: true, code: "INVALID_IMAGE" }); };
  await assert.rejects(upload(4), error => error.code === "session/attachment-invalid" && error.details.reason === "INVALID_IMAGE" && error.message === "invalid image content");
  attachments.saveImages = async () => { throw new Error("storage unavailable"); };
  await assert.rejects(upload(4), error => error.code === "gateway/internal" && error.message.includes("storage unavailable"));
  const controller = new AbortController();
  attachments.saveImages = async () => { controller.abort(); return [ref]; };
  await assert.rejects(upload(4, controller.signal), error => error.name === "AbortError" || error.message.includes("AbortError"));
});

const registryPackage = "@deepseek-ai/dsh-agent-preset-registry";

async function installedProfile(t) {
  const state = mkdtempSync(join(tmpdir(), "mygo-registry-profile-"));
  t.after(() => rmSync(state, { recursive: true, force: true }));
  const launch = await resolveNativeProfile(installedRuntime, state, state);
  const { composeEntries, loadOverlayPatches } = await import(officialModule(installedRuntime, "dsh-app-boot"));
  const yaml = createRequire(officialModule(installedRuntime, "dsh-config-editor"))("yaml");
  const path = join(state, "profiles", "native-desktop", "cordis.patch.yml");
  const layers = launch.resolvedProfile.profile.layers.map(layer => layer.patches);
  const compose = () => composeEntries([...layers, loadOverlayPatches("dsh-mygo", path)]);
  return { state, path, compose, yaml };
}

test("desktop startup checks unchanged patch markers in one read and propagates read errors", { skip: !installedRuntime }, async (t) => {
  const { state, path } = await installedProfile(t);
  const original = readFileSync(path, "utf8");
  // Count only the initial contiguous checks. The following migrations
  // and the SDK must remain free to read the latest file again.
  let reads = 0, finished = false, denied = false;
  const error = Object.assign(new Error("profile unavailable"), { code: "EACCES" });
  const read = fs.readFileSync;
  const probe = t.mock.method(fs, "readFileSync", (file, ...args) => {
    if (file === path && denied) throw error;
    if (file !== path && reads) finished = true;
    if (file === path && !finished) reads++;
    return read(file, ...args);
  });
  try {
    syncBuiltinESMExports();
    await resolveNativeProfile(installedRuntime, state, state);
    assert.equal(reads, 1);
    denied = true;
    await assert.rejects(resolveNativeProfile(installedRuntime, state, state), cause => cause === error);
  } finally {
    probe.mock.restore();
    syncBuiltinESMExports();
  }
  assert.equal(readFileSync(path, "utf8"), original);
});

test("legacy desktop rows append in order and preserve later user edits", { skip: !installedRuntime }, async (t) => {
  const { state, path } = await installedProfile(t);
  const legacy = "# user settings\n- id: deepseek-account\n  disabled: true\n\n";
  writeFileSync(path, legacy);
  await resolveNativeProfile(installedRuntime, state, state);
  const index = join(state, "session-query", "index.sqlite").replaceAll("\\", "/");
  const terminal = runtimeHas(installedRuntime, "@deepseek-ai/dsh-api-terminal-controller")
    ? "\n- insert:\n    - id: terminal-controller\n      name: '@deepseek-ai/dsh-api-terminal-controller'" : "";
  const expected = legacy.trimEnd() + "\n- id: session-query-sqlite\n  config:\n    path: " + JSON.stringify(index)
    + "\n    openAt: first-search" + terminal
    + "\n- insert:\n    - id: client-modules\n      name: '@deepseek-ai/dsh-client-modules'\n";
  assert.equal(readFileSync(path, "utf8"), expected);
  const edited = expected + "\n# another change\n";
  writeFileSync(path, edited);
  await resolveNativeProfile(installedRuntime, state, state);
  assert.equal(readFileSync(path, "utf8"), edited);
});

test("an installed native profile composes one writable registry row", { skip: !installedRuntime }, async (t) => {
  const { path, compose } = await installedProfile(t);
  const registries = compose().filter(row => row.id === registryId);
  assert.equal(registries.length, 1, "base and native profile must not insert the same registry twice");
  assert.equal(registries[0].config.default, "standard");
  assert.notEqual(registries[0].disabled, true);
});

test("a registry override from a newer base survives a runtime switch", { skip: !installedRuntime }, async (t) => {
  const { state, path, compose, yaml } = await installedProfile(t);
  const doc = yaml.parseDocument(readFileSync(path, "utf8"), {
    customTags: [{ tag: "tag:yaml.org,2002:js", resolve: value => value }],
  });
  // 0.2.3 provides the registry itself. Its saved patch only overrides the
  // base row, which does not exist when the same profile runs on 0.2.2.
  doc.contents.items = doc.contents.items.filter(item => item.get("id") !== registryId);
  for (const item of doc.contents.items) {
    const insert = item.get("insert");
    if (yaml.isSeq(insert)) insert.items = insert.items.filter(row => row.get("id") !== registryId);
  }
  const row = doc.createNode({ id: registryId, name: registryPackage, config: { default: "standard" }, disabled: false });
  row.commentBefore = " saved registry";
  doc.add(row);
  doc.add(doc.createNode({ id: registryId, config: { default: "standard", selectedDefault: "ptc" } }));
  writeFileSync(path, String(doc));
  const others = () => compose().filter(entry => entry.id !== registryId);
  const before = others();
  await resolveNativeProfile(installedRuntime, state, state);
  const registries = compose().filter(entry => entry.id === registryId);
  assert.equal(registries.length, 1, "the four presets need a live registry even after a downgrade");
  assert.equal(registries[0].name, registryPackage);
  assert.equal(registries[0].disabled, false);
  assert.deepEqual(registries[0].config, { default: "standard", selectedDefault: "ptc" });
  assert.deepEqual(others(), before);
  const migrated = readFileSync(path, "utf8");
  assert.match(migrated, /# saved registry/);
  await resolveNativeProfile(installedRuntime, state, state);
  assert.equal(readFileSync(path, "utf8"), migrated);
});

test("an installed legacy profile keeps user overrides, expressions and comments during registry migration", { skip: !installedRuntime }, async (t) => {
  for (const laterOverride of [false, true]) await t.test(laterOverride ? "later user override" : "saved insert configuration", async (t) => {
    const { state, path, compose, yaml } = await installedProfile(t);
    const document = yaml.parseDocument(readFileSync(path, "utf8"), {
      customTags: [{ tag: "tag:yaml.org,2002:js", resolve: value => value }],
    });
    // Reconstruct the pre-fix profile from the real generated document, retaining
    // all its presets and !!js expressions rather than testing a reduced mock.
    document.contents.items = document.contents.items.filter(item => !yaml.isMap(item) || item.get("id") !== registryId);
    for (const item of document.contents.items) {
      const insert = yaml.isMap(item) && item.get("insert");
      if (yaml.isSeq(insert)) insert.items = insert.items.filter(row => !yaml.isMap(row) || row.get("id") !== registryId);
    }
    const inserted = document.createNode({ id: registryId, name: registryPackage, config: { default: "cordis", selectedDefault: "ptc" } });
    inserted.commentBefore = " registry configuration saved by the user";
    document.contents.items[0].get("insert").items.push(inserted);
    if (laterOverride) document.add(document.createNode({ id: registryId, config: { default: "standard", selectedDefault: "minimal" } }));
    const legacy = String(document) + "\n# keep this unrelated runtime expression\n- id: native-test-expression\n  config:\n    token: !!js process.env.MYGO_TEST_SECRET\n";
    writeFileSync(path, legacy);
    const previous = compose();
    await resolveNativeProfile(installedRuntime, state, state);
    const migrated = readFileSync(path, "utf8");
    const current = compose();
    const registries = current.filter(row => row.id === registryId);
    assert.equal(registries.length, 1, "legacy insert must not duplicate a registry supplied by the base");
    assert.deepEqual(registries[0].config, laterOverride ? { default: "standard", selectedDefault: "minimal" } : { default: "cordis", selectedDefault: "ptc" });
    assert.notEqual(registries[0].disabled, true);
    assert.deepEqual(current.filter(row => row.id !== registryId), previous.filter(row => row.id !== registryId));
    assert.match(migrated, /# registry configuration saved by the user/);
    assert.match(migrated, /# keep this unrelated runtime expression/);
    assert.match(migrated, /!!js process\.env\.MYGO_TEST_SECRET/);
    await resolveNativeProfile(installedRuntime, state, state);
    assert.equal(readFileSync(path, "utf8"), migrated, "migration must be idempotent");
  });
});
