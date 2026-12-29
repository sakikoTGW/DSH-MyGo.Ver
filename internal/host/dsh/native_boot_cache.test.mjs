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

test("only the boot version file can prime a direct read before resolution", t => {
  const { cache, runtime, manifest: other, paths, reads } = fixture(t);
  const pkg = join(runtime, "node_modules", "@deepseek-ai", "dsh-app-boot");
  const manifest = join(pkg, "package.json");
  fs.mkdirSync(pkg, { recursive: true });
  fs.writeFileSync(manifest, original);
  for (let i = 0; i < 2; i++) assert.equal(cache.read(other, "utf8"), original);
  assert.equal(reads.get(other), 2);
  for (let i = 0; i < 400; i++) assert.equal(cache.read(manifest, "utf8"), original);
  assert.equal(paths.get(pkg), 1);
  assert.equal(reads.get(manifest), 1);
  const replacement = join(pkg, "next.json");
  fs.writeFileSync(replacement, updated);
  fs.renameSync(replacement, manifest);
  assert.equal(cache.read(manifest, "utf8"), updated);
  fs.unlinkSync(manifest);
  assert.throws(() => cache.read(manifest, "utf8"), { code: "ENOENT" });
  fs.writeFileSync(manifest, original);
  assert.equal(cache.read(manifest, "utf8"), original);
  cache.clear();
  const count = reads.get(manifest);
  for (let i = 0; i < 2; i++) assert.equal(cache.read(manifest, "utf8"), original);
  assert.equal(reads.get(manifest), count + 2);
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

test("canonical packages share a parent scan without accepting links or short spellings", t => {
  const { root, runtime, cache, paths } = fixture(t);
  const parent = join(runtime, "node_modules", "@deepseek-ai");
  const first = join(parent, "first");
  const second = join(parent, "other-directory");
  for (const dir of [first, second]) fs.mkdirSync(dir, { recursive: true });
  assert.equal(cache.realpath(first), first);
  assert.equal(cache.realpath(second), second);
  assert.equal(cache.jsRealpath(second), second);
  assert.equal(paths.has(second), false);
  assert.deepEqual(cache.jsRealpath(second, "buffer"), fs.realpathSync(second, "buffer"));
  assert.deepEqual(cache.realpath(second, "buffer"), fs.realpathSync.native(second, "buffer"));
  if (process.platform === "win32") {
    for (const name of ["Other-Directory", "OTHER-~1"]) {
      const alias = join(parent, name);
      if (fs.existsSync(alias)) {
        assert.equal(cache.jsRealpath(alias), fs.realpathSync(alias));
        assert.equal(cache.realpath(alias), fs.realpathSync.native(alias));
      } else assert.throws(() => cache.realpath(alias), { code: "ENOENT" });
      assert.equal(paths.get(alias), 1);
    }
  }
  const relocated = join(root, "relocated");
  fs.renameSync(parent, relocated);
  fs.symlinkSync(relocated, parent, process.platform === "win32" ? "junction" : "dir");
  // Same leaf identity, but the parent has become a link.
  assert.equal(cache.realpath(second), fs.realpathSync.native(second));
  assert.equal(cache.jsRealpath(second), fs.realpathSync(second));
});

test("a linked node_modules parent invalidates a previously canonical scope", t => {
  const { root, runtime, cache, pkg, manifest, reads } = fixture(t);
  assert.equal(cache.realpath(pkg), pkg);
  assert.equal(cache.read(manifest, "utf8"), original);
  const parent = join(runtime, "node_modules");
  const moved = join(root, "elsewhere");
  fs.renameSync(parent, moved);
  fs.symlinkSync(moved, parent, process.platform === "win32" ? "junction" : "dir");
  assert.equal(cache.read(manifest, "utf8"), original);
  assert.equal(reads.get(manifest), 2);
  assert.equal(cache.jsRealpath(pkg), fs.realpathSync(pkg));
  assert.equal(cache.realpath(pkg), fs.realpathSync.native(pkg));
});

test("a failed parent enumeration falls back to the requested realpath operation", t => {
  const { runtime } = fixture(t);
  const parent = join(runtime, "node_modules");
  const first = join(parent, "first"), second = join(parent, "next");
  for (const child of [first, second]) fs.mkdirSync(child);
  let scans = 0;
  const cache = createBootCache(runtime, {
    ...fs,
    readdirSync() { scans++; throw new Error("unavailable"); },
  });
  assert.equal(cache.realpath(first), first);
  assert.equal(cache.jsRealpath(second), fs.realpathSync(second));
  assert.equal(cache.realpath(second), fs.realpathSync.native(second));
  assert.equal(scans, 1);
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
test("installed package directories match native and JavaScript resolution", {
  skip: process.platform !== "win32" || !runtime,
}, t => {
  const modules = join(runtime, "node_modules");
  const dirs = [modules, join(modules, "@deepseek-ai")].flatMap(parent =>
    fs.readdirSync(parent, { withFileTypes: true }).filter(e => e.isDirectory() && !e.name.startsWith("@"))
      .map(e => join(parent, e.name)));
  const measure = (native, plain) => {
    const start = performance.now();
    const result = [native, plain, plain].map(fn => dirs.map(dir => fn(dir)));
    return { result, ms: (performance.now() - start).toFixed(1) };
  };
  const cache = createBootCache(runtime);
  const baseline = measure(fs.realpathSync.native, fs.realpathSync);
  const cached = measure(cache.realpath, cache.jsRealpath);
  cache.clear();
  assert.deepEqual(cached.result, baseline.result);
  t.diagnostic(dirs.length + " directories, uncached " + baseline.ms + "ms, cached " + cached.ms + "ms");
});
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
    assert.notEqual(view.default, fs);
    assert.equal(view.default.readFileSync, view.readFileSync);
    assert.equal(view.default.writeFileSync, fs.writeFileSync);
    assert.notEqual(view.existsSync, fs.existsSync);
    assert.notEqual(view.readFileSync, nativeRead);
    assert.notEqual(view.realpathSync, nativeReal);
  }
  const plugin = await import("data:text/javascript,export {default,existsSync,readFileSync,realpathSync} from 'node:fs'");
  assert.equal(plugin.default, fs);
  assert.equal(plugin.existsSync, fs.existsSync);
  assert.equal(plugin.readFileSync, nativeRead);
  assert.equal(plugin.realpathSync, nativeReal);
  assert.equal(fs.readFileSync, nativeRead);
  assert.equal(fs.realpathSync, nativeReal);
  sdk.releaseBootCache?.();
  assert.equal(view.default, fs);
  assert.equal(view.existsSync, fs.existsSync);
  assert.equal(view.readFileSync, nativeRead);
  assert.equal(view.realpathSync, nativeReal);
});
