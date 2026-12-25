import assert from "node:assert/strict";
import fs from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { pathToFileURL } from "node:url";
import * as view from "./native_boot_cache.mjs";
import { createBootCache, loadProfileBoot } from "./native_boot_cache.mjs";

const original = '{"name":"@demo/foo","version":"1.0.0"}';
const updated = '{"name":"@demo/foo","version":"1.0.1"}';

function fixture(t) {
  const root = fs.realpathSync.native(fs.mkdtempSync(join(tmpdir(), "mygo-boot-cache-")));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const runtime = join(root, "runtime");
  const pkg = join(runtime, "node_modules", "@demo", "foo");
  const manifest = join(pkg, "package.json");
  fs.mkdirSync(pkg, { recursive: true });
  fs.writeFileSync(manifest, original);

  const reads = new Map();
  const paths = new Map();
  function count(calls, fn) {
    return (path, ...args) => {
      const key = String(path);
      calls.set(key, (calls.get(key) ?? 0) + 1);
      return fn(path, ...args);
    };
  }
  const io = {
    ...fs,
    realpathSync: Object.assign((...args) => fs.realpathSync(...args), {
      native: count(paths, fs.realpathSync.native),
    }),
    readFileSync: count(reads, fs.readFileSync),
  };
  return { cache: createBootCache(runtime, io), root, runtime, pkg, manifest, paths, reads };
}

test("boot caches package directories and UTF-8 manifests only until clear", t => {
  const { cache, pkg, manifest, paths, reads } = fixture(t);
  function lookup() {
    assert.equal(cache.realpath(pkg), pkg);
    assert.equal(cache.read(manifest, "utf8"), original);
  }
  lookup();
  lookup();
  assert.equal(paths.get(pkg), 1);
  assert.equal(reads.get(manifest), 1);
  cache.clear();
  lookup();
  lookup();
  assert.equal(paths.get(pkg), 3);
  assert.equal(reads.get(manifest), 3);
});

test("manifest probes see installs and removals and delegate ambiguous failures", t => {
  const { cache, manifest, runtime, root } = fixture(t);
  assert.equal(cache.exists(manifest), true);
  fs.unlinkSync(manifest);
  assert.equal(cache.exists(manifest), false);
  fs.writeFileSync(manifest, updated);
  assert.equal(cache.exists(manifest), true);
  let probes = 0;
  const fallback = createBootCache(runtime, {
    ...fs, statSync() { probes++; throw new Error("denied"); },
  });
  assert.equal(fallback.exists(manifest), true);
  assert.equal(fallback.exists(join(root, "package.json")), false);
  fallback.clear();
  assert.equal(fallback.exists(manifest), true);
  assert.equal(probes, 1);
});

test("boot notices a same-size manifest replaced by rename", t => {
  const { cache, pkg, manifest, reads } = fixture(t);
  const replacement = join(pkg, "next.json");
  fs.writeFileSync(replacement, updated);
  const stamp = new Date("2025-01-01T00:00:00Z");
  for (const file of [manifest, replacement]) fs.utimesSync(file, stamp, stamp);
  cache.realpath(pkg);
  assert.equal(cache.read(manifest, "utf8"), original);
  fs.renameSync(replacement, manifest);
  assert.equal(cache.read(manifest, "utf8"), updated);
  assert.equal(reads.get(manifest), 2);
});

test("boot bypasses other files and preserves native Buffer reads and paths", t => {
  const { cache, pkg, manifest, reads } = fixture(t);
  const other = join(pkg, "config.json");
  fs.writeFileSync(other, "{}");
  cache.realpath(pkg);
  assert.equal(cache.read(manifest, "utf8"), original);
  for (let i = 0; i < 2; i++) {
    assert.equal(cache.read(other, "utf8"), "{}");
    const bytes = cache.read(manifest);
    assert.deepEqual(bytes, Buffer.from(original));
    bytes.fill(0);
    assert.equal(cache.read(Buffer.from(manifest), "utf8"), original);
  }
  assert.equal(reads.get(other), 2);
  assert.equal(reads.get(manifest), 5);
});

test("boot bypasses user profiles and runtime package junctions targeting external files", t => {
  const { cache, root, runtime, paths, reads } = fixture(t);
  const profile = join(root, "profiles", "native-desktop");
  const outside = join(root, "runtime-other", "node_modules", "@demo", "linked");
  const link = join(runtime, "node_modules", "@demo", "linked");
  for (const dir of [profile, outside]) {
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(join(dir, "package.json"), original);
  }
  fs.symlinkSync(outside, link, process.platform === "win32" ? "junction" : "dir");
  for (const dir of [profile, link, outside]) {
    const manifest = join(dir, "package.json");
    const expected = fs.realpathSync.native(dir);
    for (let i = 0; i < 2; i++) {
      assert.equal(cache.realpath(dir), expected);
      assert.equal(cache.read(manifest, "utf8"), original);
    }
    assert.equal(paths.get(dir), 2);
    assert.equal(reads.get(manifest), 2);
  }
});

test("boot propagates missing manifest errors and retries after recreation", t => {
  const { cache, pkg, manifest } = fixture(t);
  cache.realpath(pkg);
  assert.equal(cache.read(manifest, "utf8"), original);
  fs.unlinkSync(manifest);
  assert.throws(() => cache.read(manifest, "utf8"), { code: "ENOENT", path: manifest });
  fs.writeFileSync(manifest, updated);
  assert.equal(cache.read(manifest, "utf8"), updated);
});

test("a directory replaced by a junction stops qualifying during boot", t => {
  const { cache, root, pkg, manifest, reads } = fixture(t);
  cache.realpath(pkg);
  assert.equal(cache.read(manifest, "utf8"), original);
  const outside = join(root, "other");
  fs.mkdirSync(outside);
  fs.writeFileSync(join(outside, "package.json"), updated);
  fs.renameSync(pkg, join(root, "old"));
  fs.symlinkSync(outside, pkg, process.platform === "win32" ? "junction" : "dir");
  assert.equal(cache.realpath(pkg), fs.realpathSync.native(outside));
  assert.equal(cache.read(manifest, "utf8"), updated);
  assert.equal(cache.read(manifest, "utf8"), updated);
  assert.equal(reads.get(manifest), 3);
});

test("an unrecognized app-boot entry imports the original filesystem", async t => {
  const { runtime } = fixture(t);
  const dir = join(runtime, "node_modules", "@deepseek-ai", "dsh-app-boot", "lib");
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(join(dir, "package.json"), '{"type":"module"}');
  const path = join(dir, "index.js");
  fs.writeFileSync(path, `import {readFileSync, realpathSync} from "node:fs";
    export function runProfile() { return {readFileSync, realpathSync}; }
    export function releaseBootCache() { throw Error("unrelated SDK export"); }`);
  const url = pathToFileURL(path).href;
  const loaded = await loadProfileBoot(url, runtime, url);
  assert.equal(loaded.releaseBootCache, undefined);
  assert.equal(loaded.runProfile().readFileSync, fs.readFileSync);
  assert.equal(loaded.runProfile().realpathSync, fs.realpathSync);
});

const runtime = process.env.DSH_MYGO_RUNTIME_ROOT;
test("the installed SDK keeps plugin imports native and restores bindings before ready", {
  skip: process.platform !== "win32" || !runtime,
}, async t => {
  const url = (pkg, file) => pathToFileURL(join(runtime, "node_modules", "@deepseek-ai", pkg, "lib", file)).href;
  const nativeRead = fs.readFileSync, nativeReal = fs.realpathSync;
  const sdk = await loadProfileBoot(url("dsh", "profile-boot.js"), runtime, url("dsh-app-boot", "index.js"));
  t.after(() => sdk.releaseBootCache?.());
  assert.equal(typeof sdk.runProfile, "function");
  if (process.env.MYGO_EXPECT_BOOT_CACHE === "1") assert.equal(typeof sdk.releaseBootCache, "function");
  if (sdk.releaseBootCache) {
    assert.notEqual(view.existsSync, fs.existsSync);
    assert.notEqual(view.readFileSync, nativeRead);
    assert.notEqual(view.realpathSync, nativeReal);
  }
  const plugin = await import("data:text/javascript,export {existsSync,readFileSync,realpathSync} from 'node:fs'");
  assert.equal(plugin.existsSync, fs.existsSync);
  assert.equal(plugin.readFileSync, nativeRead);
  assert.equal(plugin.realpathSync, nativeReal);
  assert.equal(fs.readFileSync, nativeRead);
  assert.equal(fs.realpathSync, nativeReal);
  sdk.releaseBootCache?.();
  assert.equal(view.existsSync, fs.existsSync);
  assert.equal(view.readFileSync, nativeRead);
  assert.equal(view.realpathSync, nativeReal);
});
