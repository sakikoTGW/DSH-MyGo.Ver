import assert from "node:assert/strict";
import test from "node:test";
import { buildNativeHostPatches, optionalNativeHostFeatures, selectNativeViewerRows } from "./native_profile_hosts.mjs";

const liveshare = { id: "liveshare-share-host", name: "@deepseek-ai/dsh-experimental-liveshare" };
const chatImport = { id: "deepseek-chat-import", name: "@deepseek-ai/dsh-deepseek-chat-import" };
const rows = plan => plan.patches.flatMap(patch => patch.insert);
const dependency = (plan, id) => rows(plan).find(row => row.id === id);
const evaluateDisabled = (value, flags = {}) => value?.__jsExpr
  ? Function("flags", `return (${value.__jsExpr});`)(flags)
  : Boolean(value);

test("a new native profile adds the seven official Host providers behind eleven operations", () => {
  const plan = buildNativeHostPatches([]);
  assert.deepEqual(plan.added.map(row => row.id), [
    "file-reference-local", "ui-trajectory", "ui-plugin-manager", "session-reference",
    "office-kit", "workspace-controller", "workspace-files",
  ]);
  assert.deepEqual(dependency(plan, "office-kit").config, {
    outputDirectory: { __jsExpr: "dshHomePath('office-kit', 'outputs')" },
  });
  assert.equal(dependency(plan, "connection"), undefined);
  assert.equal(dependency(plan, "native-liveshare-viewer"), undefined);
  assert.ok(plan.added.every(row => !/web-server|webserver|chromium|browser|deepseek-chat-import|liveshare/.test(row.name)));
});

test("existing aliased, disabled and custom providers remain authoritative", () => {
  const entries = [
    { id: "my-files", name: "@deepseek-ai/dsh-api-workspace-files", disabled: true, config: { maxBytes: 17 } },
    { id: "office-kit", name: "./my-office.mjs", config: { private: true } },
    { id: "session-reference", name: "@deepseek-ai/dsh-session-reference", disabled: { __jsExpr: "flags.disabled" } },
  ];
  const before = structuredClone(entries);
  const plan = buildNativeHostPatches(entries);
  assert.equal(dependency(plan, "workspace-files"), undefined);
  assert.equal(dependency(plan, "office-kit"), undefined);
  assert.equal(dependency(plan, "session-reference"), undefined);
  assert.deepEqual(entries, before, "planning must not mutate user configuration");
  assert.equal(plan.skipped.filter(row => row.reason === "existing-entry").length, 3);
});

test("connection follows enabled optional consumers rather than package availability", () => {
  const seen = [];
  const available = name => { seen.push(name); return true; };
  assert.equal(dependency(buildNativeHostPatches([], { available }), "connection"), undefined);
  assert.ok(!seen.includes("@deepseek-ai/dsh-client-connection"), "installed optional packages alone must not activate dependencies");
  for (const feature of [liveshare, chatImport]) {
    const plan = buildNativeHostPatches([feature], { available });
    assert.equal(dependency(plan, "connection").name, "@deepseek-ai/dsh-client-connection");
    assert.equal(dependency(plan, "connection").disabled, undefined);
  }
  assert.equal(rows(buildNativeHostPatches([liveshare, chatImport])).filter(row => row.id === "connection").length, 1);
  assert.equal(dependency(buildNativeHostPatches([{ ...liveshare, disabled: true }, { ...chatImport, disabled: true }]), "connection"), undefined);
});

test("optional dependencies retain Loader expressions without evaluating them in the launcher", () => {
  const entries = [
    { ...liveshare, disabled: { __jsExpr: "flags.liveOff" } },
    { ...chatImport, disabled: { __jsExpr: "flags.importOff" } },
  ];
  const condition = dependency(buildNativeHostPatches(entries), "connection").disabled;
  for (const liveOff of [false, true]) for (const importOff of [false, true]) {
    assert.equal(evaluateDisabled(condition, { liveOff, importOff }), liveOff && importOff);
  }
  const neverEvaluate = { ...liveshare, disabled: { __jsExpr: "(() => { throw new Error('launcher must not evaluate user code'); })()" } };
  assert.doesNotThrow(() => buildNativeHostPatches([neverEvaluate]));
});

test("disabled parent groups do not activate optional Host dependencies", () => {
  const plan = buildNativeHostPatches([
    { id: "private", name: "cordis:group", group: true, disabled: true, config: [liveshare] },
  ]);
  assert.equal(plan.features.liveshare.enabled, false);
  assert.equal(dependency(plan, "connection"), undefined);
  const conditional = buildNativeHostPatches([
    { id: "conditional", name: "cordis:group", group: true, disabled: { __jsExpr: "flags.parentOff" }, config: [liveshare] },
  ]);
  assert.equal(evaluateDisabled(dependency(conditional, "connection").disabled, { parentOff: true }), true);
  assert.equal(evaluateDisabled(dependency(conditional, "connection").disabled, { parentOff: false }), false);
});

test("a runtime without a package omits only that Host and reports the missing dependency", () => {
  const absent = new Set(["@deepseek-ai/dsh-client-ui-trajectory", "@deepseek-ai/dsh-client-connection"]);
  const plan = buildNativeHostPatches([chatImport], { available: name => !absent.has(name) });
  assert.equal(dependency(plan, "ui-trajectory"), undefined);
  assert.equal(dependency(plan, "connection"), undefined);
  assert.ok(dependency(plan, "workspace-files"));
  assert.deepEqual(plan.skipped.filter(row => row.reason === "package-unavailable").map(row => row.id), ["ui-trajectory", "connection"]);
});

test("a user-owned connection is neither duplicated nor force-enabled", () => {
  const plan = buildNativeHostPatches([
    chatImport,
    { id: "private-connection", name: "@deepseek-ai/dsh-client-connection", disabled: true, config: { trustedHosts: ["private.example"] } },
  ]);
  assert.equal(dependency(plan, "connection"), undefined);
  assert.equal(plan.skipped.find(row => row.id === "connection").existingId, "private-connection");
});

test("the local viewer Host is selected only with LiveShare and follows its disabled condition", () => {
  const viewerModule = "file:///native-client/native_liveshare_viewer.mjs";
  assert.equal(dependency(buildNativeHostPatches([], { viewerModule }), "native-liveshare-viewer"), undefined);
  assert.equal(dependency(buildNativeHostPatches([chatImport], { viewerModule }), "native-liveshare-viewer"), undefined);
  const viewerConfig = { runtimeRoot: "E:/isolated-runtime" };
  const plan = buildNativeHostPatches([{ ...liveshare, disabled: { __jsExpr: "flags.liveOff" } }], { viewerModule, viewerConfig });
  assert.equal(dependency(plan, "native-liveshare-viewer").name, viewerModule);
  assert.deepEqual(dependency(plan, "native-liveshare-viewer").config, viewerConfig);
  assert.equal(evaluateDisabled(dependency(plan, "native-liveshare-viewer").disabled, { liveOff: true }), true);
  assert.equal(evaluateDisabled(dependency(plan, "native-liveshare-viewer").disabled, { liveOff: false }), false);
  assert.deepEqual(optionalNativeHostFeatures([chatImport]), {
    liveshare: { enabled: false, disabled: true },
    deepseekChatImport: { enabled: true, disabled: false },
  });
});

test("viewer selection reads official browser manifests and drops Web startup expressions", () => {
  const entries = [
    { id: "browser", name: "@deepseek-ai/dsh-browser", config: { theme: { __jsExpr: "flags.theme" } } },
    { id: "host", name: "@deepseek-ai/dsh-host-only" },
    { id: "web-runtime", name: "@deepseek-ai/dsh-web-app" },
    { id: "connection", name: "@deepseek-ai/dsh-client-connection", inject: ["webStartup"] },
    { id: "unsafe-config", name: "@deepseek-ai/dsh-unsafe", config: { origin: { __jsExpr: "ctx.webStartup.publicUrl" } } },
    { id: "subpath", name: "@deepseek-ai/dsh-browser/startup" },
  ];
  const before = structuredClone(entries);
  const selected = selectNativeViewerRows(entries, name => name === "@deepseek-ai/dsh-host-only"
    ? {} : { dsh: { client: { platform: "web" } } });
  assert.deepEqual(selected.map(row => row.id), ["browser"]);
  assert.deepEqual(selected[0].config, entries[0].config);
  assert.deepEqual(entries, before);
});

test("viewer rows are LiveShare-only defaults and do not duplicate existing or core providers", () => {
  const viewerRows = [
    { id: "ui-layout", name: "@deepseek-ai/dsh-client-ui-layout", config: { owned: true }, inject: ["host-setting"] },
    { id: "ui-chat", name: "@deepseek-ai/dsh-client-ui-chat" },
    { id: "office-kit", name: "@deepseek-ai/dsh-office-kit" },
  ];
  assert.equal(dependency(buildNativeHostPatches([], { viewerRows }), "ui-layout"), undefined);
  assert.equal(dependency(buildNativeHostPatches([chatImport], { viewerRows }), "ui-layout"), undefined);
  const plan = buildNativeHostPatches([liveshare, {
    id: "custom-chat", name: "@deepseek-ai/dsh-client-ui-chat", disabled: true, config: { custom: true },
  }], { viewerRows });
  assert.deepEqual(dependency(plan, "ui-layout"), viewerRows[0]);
  assert.equal(dependency(plan, "ui-chat"), undefined);
  assert.equal(rows(plan).filter(row => row.id === "office-kit").length, 1);
});

test("viewer conditions combine its official disabled expression with the optional feature", () => {
  const plan = buildNativeHostPatches([{ ...liveshare, disabled: { __jsExpr: "flags.liveOff" } }], { viewerRows: [{
    id: "conditional-browser", name: "@deepseek-ai/dsh-conditional-browser", disabled: { __jsExpr: "flags.browserOff" },
  }] });
  const condition = dependency(plan, "conditional-browser").disabled;
  for (const liveOff of [false, true]) for (const browserOff of [false, true]) {
    assert.equal(evaluateDisabled(condition, { liveOff, browserOff }), liveOff || browserOff);
  }
});

test("the official changed-files Host follows LiveShare and preserves existing providers", () => {
  assert.equal(dependency(buildNativeHostPatches([chatImport]), "workspace-changes"), undefined);
  const plan = buildNativeHostPatches([{ ...liveshare, disabled: { __jsExpr: "flags.liveOff" } }]);
  const host = dependency(plan, "workspace-changes");
  assert.equal(host.name, "@deepseek-ai/dsh-workspace-changes");
  assert.equal(evaluateDisabled(host.disabled, { liveOff: true }), true);
  assert.equal(evaluateDisabled(host.disabled, { liveOff: false }), false);
  const existing = buildNativeHostPatches([liveshare, { id: "private-changes", name: host.name, disabled: true }]);
  assert.equal(dependency(existing, "workspace-changes"), undefined);
});

test("native upload delegation follows the actual official provider and changes module identity", () => {
  const nativeUploadRow = { id: "file-uploads", name: "file:///profile/file-uploads.mjs" };
  const normal = dependency(buildNativeHostPatches([], { nativeUploadRow }), "file-uploads");
  assert.equal(normal.config.delegateOfficial, false);
  const delegated = dependency(buildNativeHostPatches([liveshare], { nativeUploadRow, viewerRows: [{
    id: "file-upload", name: "@deepseek-ai/dsh-client-file-upload",
  }] }), "file-uploads");
  assert.equal(delegated.config.delegateOfficial, true);
  assert.notEqual(normal.name, delegated.name, "mode identity must distinguish the reload handover");
  const disabled = dependency(buildNativeHostPatches([liveshare, {
    id: "official-uploads", name: "@deepseek-ai/dsh-client-file-upload", disabled: true,
  }], { nativeUploadRow }), "file-uploads");
  assert.equal(disabled.config.delegateOfficial, false);
});
