import { spawn } from "node:child_process";
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { installedPackageDir } from "../../internal/host/dsh/native_profile.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const source = resolve(here, "../../internal/host/dsh");
const json = path => JSON.parse(readFileSync(path, "utf8"));
const version = (root, name) => json(join(installedPackageDir(root, "@deepseek-ai/" + name), "package.json")).version;

function adapter(dir, bootCache) {
  const target = join(dir, "adapter");
  mkdirSync(target);
  for (const name of readdirSync(source)) {
    if (name.endsWith(".mjs") && !name.endsWith(".test.mjs")) copyFileSync(join(source, name), join(target, name));
  }
  copyFileSync(join(here, "observe.mjs"), join(target, "observe.mjs"));
  const path = join(target, "bridge.mjs");
  let text = readFileSync(path, "utf8");
  function edit(marker, code) {
    if (text.split(marker).length !== 2) throw Error("Update survey adapter marker: " + marker);
    text = text.replace(marker, () => code);
  }
  edit('function emitStartup(phase) {', 'function emitStartup(phase) { survey.mark(phase);');
  edit('await emitStartup("bootstrap");', 'import * as survey from "./observe.mjs";\nawait survey.start();\nawait emitStartup("bootstrap");');
  edit('await emitStartup("plugins");', 'await survey.track(officialModule(runtimeRoot, "cordis-plugin-loader"));\nawait emitStartup("plugins");');
  edit('startupMs.flush =', 'survey.mark("flush");\nstartupMs.flush =');
  if (!bootCache) edit('unified ? officialModule(runtimeRoot, "dsh-app-boot") : undefined', 'undefined');
  edit('emit({ kind: "ready",', 'await survey.atReady(root, !!releaseBootCache);\nemit({ kind: "ready",');
  edit('const input = readline.createInterface', 'setTimeout(() => { void survey.finish(root, officialModule(runtimeRoot, "dsh-official-bundles")).catch(error => console.error(error)).finally(() => input.close()); }, 1600);\nconst input = readline.createInterface');
  writeFileSync(path, text);
  return path;
}

async function run(dir, runtime, path, mode, runId, compileCache) {
  const result = join(dir, "sample-" + runId + ".json");
  const working = join(dir, "work");
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) =>
    /^(path|pathext|systemroot|windir|comspec|programfiles.*|os|systemdrive|processor_architecture|number_of_processors)$/i.test(key)));
  Object.assign(env, {
    MYGO_SURVEY_MODE: mode, MYGO_SURVEY_FILE: result, HOME: dir, USERPROFILE: dir, APPDATA: join(dir, "appdata"), LOCALAPPDATA: join(dir, "local"),
    TEMP: join(dir, "temp"), TMP: join(dir, "temp"),
    ...(compileCache ? { NODE_COMPILE_CACHE: join(dir, "cache") } : {}),
    DSH_RUNTIME_ROOT: runtime, DSH_RUNTIME_HOME: join(dir, "home"), DSH_RUNTIME_MANAGEMENT_HOME: join(dir, "management"),
    DSH_RUNTIME_CWD: working, DSH_RUNTIME_UNIFIED: "1", DSH_RUNTIME_ADMINISTRATION: "0",
    DSH_TELEMETRY_DISABLED: "1", DSH_PERMISSION_MODE: "read-only", DSH_RUNTIME_INHERIT_CREDENTIALS: "0",
  });
  const child = spawn(process.execPath, [path], { cwd: working, windowsHide: true, env, stdio: ["pipe", "ignore", "pipe"] });
  let diagnostic = "", timeout = false;
  child.stderr.setEncoding("utf8").on("data", d => { diagnostic = (diagnostic + d).slice(-1800); });
  child.stdin.on("error", () => {});
  const timer = setTimeout(() => { timeout = true; child.kill(); }, 120000);
  try {
    return await new Promise((accept, reject) => {
      child.once("error", reject);
      child.once("exit", code => {
        child.stdin.destroy();
        child.stderr.destroy();
        try {
          if (code !== 0 || timeout) throw Error("bad exit");
          accept(json(result));
        } catch (error) {
          const failure = timeout ? "timed out after 120s" : "exit " + code;
          reject(Error(mode + " host failed, " + failure + "\n" + diagnostic, {cause: error}));
        }
      });
    });
  } finally { clearTimeout(timer); }
}

export async function measure(runtime, modes, { compileCache = process.platform !== "win32", bootCache = true } = {}) {
  const dir = mkdtempSync(join(tmpdir(), "mygo-survey-"));
  try {
    const profile = { dsh: version(runtime, "dsh"), cordis: version(runtime, "cordis"), node: process.version, platform: process.platform, compileCache, runs: [] };
    for (const name of ["cache", "work", "appdata", "local", "temp", "home", "management"]) mkdirSync(join(dir, name));
    const path = adapter(dir, bootCache);
    for (const mode of modes) {
      const data = await run(dir, runtime, path, mode, profile.runs.length, compileCache);
      console.log(mode, data.phases.ready + "ms", data.graph?.entries.length ?? data.samples?.packages.length ?? "");
      profile.runs.push(data);
    }
    return profile;
  } finally {
    rmSync(dir, { recursive: true, force: true, maxRetries: 4, retryDelay: 150 });
  }
}
