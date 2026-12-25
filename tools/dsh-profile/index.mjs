import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { measure } from "./measure.mjs";
import { analyze, compare, tables, tiers } from "./report.mjs";

const args = process.argv.slice(2);
const options = {};
while (args[0]?.startsWith("--")) {
  const flag = args.shift();
  if (flag === "--compile-cache") options.compileCache = true;
  else if (flag === "--no-boot-cache") options.bootCache = false;
  else throw Error("Unknown option: " + flag);
}
const [source, output, baseline] = args;
if (!source || !output) throw Error("Usage: node tools/dsh-profile/index.mjs [--compile-cache] [--no-boot-cache] <runtime-root|snapshot.json> <output-directory> [earlier-report.json]");
const load = path => JSON.parse(readFileSync(path, "utf8"));
const modes = ["plain", ...Array(3).fill(["plain","graph","samples"]).flat()];
const snapshot = source.endsWith(".json") ? load(source) : await measure(resolve(source), modes, options);
const report = analyze(snapshot);
const prior = baseline ? load(baseline) : null;
const changes = prior ? compare(prior, report) : null;
if (prior) report.baseline = prior.dsh;
const files = { "report.json": JSON.stringify(report, null, 2), ...tables(report) };
if (changes) files["changes.json"] = JSON.stringify(changes, null, 2);
const html = readFileSync(new URL("./viewer.html", import.meta.url), "utf8");
const payload = JSON.stringify({ report, tiers, changes }).replaceAll("<", "\\u003c");
files["index.html"] = html.replace("/*PAYLOAD*/", () => payload);
for (const [name, value] of Object.entries(files)) {
  if (/file:\/{2}|[A-Za-z]:[\\/]|mygo-survey-[\w-]{6}|\\{2}Users\\{2}/i.test(name === "index.html" ? payload : value))
    throw Error("Local path detected in " + name);
}
mkdirSync(output, {recursive:true});
for (const [name, value] of Object.entries(files)) writeFileSync(join(output, name), value);
console.log("DSH", report.dsh, "Host", report.entries.length, "presets", report.presets.length, "clients", report.modules.length,
  "changes", changes?.length ?? "no baseline", resolve(output));
