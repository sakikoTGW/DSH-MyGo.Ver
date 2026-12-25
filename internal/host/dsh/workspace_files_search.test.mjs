import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createAdministration } from "./administration.mjs";
import { createSessionInspector } from "./native_compat.mjs";
import { installedPackageDir, officialModule, resolveNativeProfile } from "./native_profile.mjs";

const runtime = process.env.DSH_MYGO_RUNTIME_ROOT;
const request = (sessionId, extra = {}) => ({ sessionId, query: "needle", excludedPaths: [], includeHidden: false, respectGitignore: false, ...extra });

test("installed workspace Files search uses the real scoped Gateway and filesystem", { skip: !runtime, timeout: 60_000 }, async t => {
  const scratch = mkdtempSync(join(tmpdir(), "mygo-files-search-"));
  const projects = [join(scratch, "first"), join(scratch, "second")];
  for (const project of projects) mkdirSync(project);
  mkdirSync(join(projects[0], "needle-dir"));
  writeFileSync(join(projects[0], "needle-dir", "one.txt"), "first workspace\n");
  writeFileSync(join(projects[0], "needle-file.txt"), "first file\n");
  writeFileSync(join(projects[1], "needle-second.txt"), "second workspace\n");
  process.env.DSH_HOME = join(scratch, "state");
  process.env.DSH_AGENTS_HOME = join(scratch, "agents");
  process.env.DSH_TELEMETRY_DISABLED = "1";
  process.env.DSH_PERMISSION_MODE = "read-only";
  for (const key of Object.keys(process.env)) {
    if (/(_API_KEY|_AUTH_TOKEN|_ACCESS_TOKEN|_SECRET|_CREDENTIALS?|^GH_TOKEN$|^GITHUB_TOKEN$)/i.test(key)) delete process.env[key];
  }
  const environment = {
    get(name) { const value = process.env[name]; return value === undefined ? undefined : { value, source: "process" }; },
    getFrom(name, sources) { return sources.includes("process") ? this.get(name) : undefined; },
  };
  let root, admin;
  t.after(async () => {
    try { await admin?.close(); }
    finally {
      try { await root?.fiber.dispose(); }
      finally { rmSync(scratch, { recursive: true, force: true }); }
    }
  });
  const stage = name => process.stderr.write(`[workspace-files-search] ${name}\n`);
  stage("prepare isolated native profile");
  const launch = await resolveNativeProfile(runtime, process.env.DSH_HOME);
  const { runProfile } = await import(officialModule(runtime, "dsh", "lib/profile-boot.js"));
  globalThis.__DSH_NATIVE_INTERACTIONS = { approval: (_request, next) => next(), question: (_request, next) => next() };
  stage("boot installed profile");
  ({ ctx: root } = await runProfile({ ...launch, environment, args: [] }));
  stage("profile booted");
  // This unmanaged test profile leaves optional client Hosts unmounted.
  // Compose the actual installed Files service and its generated Host artifact.
  if (!root.get("workspaceFiles")) {
    const { default: WorkspaceFiles } = await import(officialModule(runtime, "dsh-api-workspace-files"));
    await root.plugin(WorkspaceFiles, { search: {} });
    const { TYPERT } = await import(officialModule(runtime, "dsh-api-workspace-files", "lib/typert.host.js"));
    root.typert.register(TYPERT);
  }
  const inspect = await createSessionInspector(root, runtime);
  admin = await createAdministration(root, {
    runtimeRoot: runtime, administration: false, managed: false, emitEvent() {},
    assertSession: async sessionId => {
      const inspection = await inspect(sessionId);
      assert.ok(projects.includes(inspection.meta.cwd), "session guard must resolve a fixture workspace");
      return inspection;
    },
  });
  const ids = [];
  for (const cwd of projects) ids.push((await root.sessionController.create({ cwd })).sessionId);
  const agentsBefore = root.agents.list().map(agent => agent.id).sort();
  const search = (sessionId, extra, signal) => admin.call("workspaceFiles", "search", [request(sessionId, extra)], signal);

  await t.test("generated Host and Client declare a scope identity separate from the search request", async () => {
    const { TYPERT_REMOTE } = await import(officialModule(runtime, "dsh-api-workspace-files", "lib/typert.remote-client.js"));
    const host = root.typertGateway.resolveDescriptor("workspaceFiles", "search", "workspaceFiles/search");
    const client = TYPERT_REMOTE.methods["workspaceFiles/search"];
    for (const descriptor of [host, client]) {
      assert.equal(descriptor.parameters.length, 2);
      assert.equal(descriptor.parameters[0].wire, "workspaceFileScopeId");
      assert.equal(descriptor.parameters[0].lookup, "workspaceFileScope");
      assert.equal(descriptor.parameters[1].name, "request");
    }
    const manifest = JSON.parse(readFileSync(join(installedPackageDir(runtime, "@deepseek-ai/dsh-api-workspace-files"), "package.json"), "utf8"));
    t.diagnostic(`installed workspaceFiles runtime ${manifest.version}; generated Host/Client descriptors loaded`);
  });

  await t.test("dedicated and generic routes return actual file and directory types within each Session scope", async () => {
    const first = await search(ids[0]);
    assert.deepEqual(first, {
      matches: [{ path: "needle-dir", type: "directory" }, { path: "needle-file.txt", type: "file" }],
      truncated: false, incomplete: false,
    });
    const second = await search(ids[1]);
    assert.deepEqual(second.matches, [{ path: "needle-second.txt", type: "file" }]);
    const generic = await admin.call("remote", "invoke", [{ namespace: "workspaceFiles", method: "search", args: [ids[0], { query: "needle", excludedPaths: [], includeHidden: false, respectGitignore: false }] }]);
    assert.deepEqual(generic, first);
    assert.deepEqual((await search(ids[0], { excludedPaths: ["needle-dir"] })).matches, [{ path: "needle-file.txt", type: "file" }]);
    assert.deepEqual(root.agents.list().map(agent => agent.id).sort(), agentsBefore, "search must not create additional Agents");
  });

  await t.test("request protection and official missing Session failures remain observable", async () => {
    for (const change of [{ query: "  " }, { excludedPaths: null }, { includeHidden: "yes" }, { respectGitignore: 1 }, { sessionId: "" }]) {
      await assert.rejects(search(ids[0], change), { code: "native/bad-request" });
    }
    await assert.rejects(search("missing-files-session"), /session "missing-files-session" not found/);
    await assert.rejects(admin.call("remote", "invoke", [{ namespace: "workspaceFiles", method: "search", args: ["missing-files-session", { query: "needle", excludedPaths: [], includeHidden: false, respectGitignore: false }] }]), error => typeof error?.code === "string");
  });

  await t.test("Host filesystem errors are propagated instead of empty successful matches", async () => {
    rmSync(projects[1], { recursive: true });
    await assert.rejects(search(ids[1]), { code: "workspace-file/not-found" });
    writeFileSync(projects[1], "workspace root is now a regular file\n");
    await assert.rejects(search(ids[1]), { code: "workspace-file/not-directory" });
  });

  await t.test("cancellation reaches the actual ripgrep operation and preserves its reason", async () => {
    const before = new AbortController();
    const beforeReason = new Error("files search cancelled before invocation");
    before.abort(beforeReason);
    await assert.rejects(search(ids[0], {}, before.signal), error => error.code === "gateway/cancelled" && error.cause === beforeReason);
    const during = new AbortController();
    const duringReason = new Error("files search cancelled after real subprocess launch");
    const subprocess = root.get("subprocess");
    const spawn = subprocess.spawn;
    let launched = false;
    subprocess.spawn = async function (spec) {
      const child = await spawn.call(this, spec);
      launched = true;
      during.abort(duringReason);
      return child;
    };
    try {
      await assert.rejects(search(ids[0], {}, during.signal), error => error.code === "gateway/cancelled" && error.cause === duringReason);
      assert.equal(launched, true, "a real subprocess must have launched before cancellation");
    } finally { subprocess.spawn = spawn; }
    assert.equal((await search(ids[0])).matches.length, 2, "a cancelled request must not poison the next search");
  });
  stage("behavior checks finished");
});
