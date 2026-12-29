import { existsSync, mkdirSync, readFileSync, renameSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { isAbsolute, join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { buildNativeHostPatches, NATIVE_HOST_SERVICES_BUNDLE, optionalNativeHostFeatures, selectNativeViewerRows } from "./native_profile_hosts.mjs";
export { buildNativeHostPatches, optionalNativeHostFeatures, selectNativeViewerRows } from "./native_profile_hosts.mjs";

const legacyTeamBundle = "@deepseek-ai/dsh-experimental-agent-team-profile";
const requiredHost = [
  ["client-modules", "@deepseek-ai/dsh-client-modules"],
  ["workspace", "@deepseek-ai/dsh-workspace"],
  ["native-session-stats", "@deepseek-ai/dsh-session-stats"],
  ["file-uploads", "./file-uploads.mjs"],
  ["bridge-interactions", "./interactions.mjs"],
  ["session-controller", "@deepseek-ai/dsh-api-session-controller", "        nativeOpen: false\n"],
  ["settings-controller", "@deepseek-ai/dsh-api-settings-controller"],
  ["account-controller", "@deepseek-ai/dsh-api-account-controller"],
  ["plugin-inventory", "@deepseek-ai/dsh-host-plugin-inventory"],
  ["schedule", "@deepseek-ai/dsh-schedule"],
  ["api-remotes", "@deepseek-ai/dsh-api-remotes"],
];

const managedHost = [
  ["agent-preset-registry", "@deepseek-ai/dsh-agent-preset-registry", "        default: standard\n"],
  ["cordis-host-runner", "@deepseek-ai/dsh-cordis-host-runner"],
  ["cordis-inspect-providers", "@deepseek-ai/dsh-tool-cordis/host"],
  ["subagent-model-selection-settings", "@deepseek-ai/dsh-tool-subagent/model-selection-settings"],
  // These are the published *host* entries registering official settings
  // schemas. No client bundles, connection plugins, or Web launcher mount.
  ["ui-theme", "@deepseek-ai/dsh-client-ui-theme"],
  ["locale", "@deepseek-ai/dsh-client-locale"],
  ["ui-chat", "@deepseek-ai/dsh-client-ui-chat"],
  ["ui-conversation", "@deepseek-ai/dsh-client-ui-conversation"],
  ["ui-settings", "@deepseek-ai/dsh-client-ui-settings"],
  ["ui-settings-account", "@deepseek-ai/dsh-client-ui-settings-account"],
];

const shellSettings = ["tool-bash", "tool-pwsh", "tool-jobs", "tool-fs", "tool-fs-search", "skill-filesystem", "tool-skill", "command-goal", "tool-goal", "plan-mode", "compaction-basic", "command-compact", "tool-result-pruner", "tool-subagent-control", "tool-subagent-list-agents", "tool-subagent", "tool-subagent-fork", "workflow-ptc", "tool-workflow", "agent-instructions", "tool-todo", "tool-web"];

// Version-dependent providers. Keep missing defaults below user overrides,
// and mask legacy registrations only while their official export is absent.
//   account-controller: 0.2.2 serves the `account` Remote from
//     @deepseek-ai/dsh-deepseek-account itself (lib/typert.remote-client.d.ts).
//   cordis-inspect-providers: 0.2.3 dropped the `./host` export and its Web row.
const versionedHostRows = new Map([
  ["account-controller", "@deepseek-ai/dsh-api-account-controller"],
  ["cordis-inspect-providers", "@deepseek-ai/dsh-tool-cordis/host"],
  ["ui-account-notifications", "@deepseek-ai/dsh-client-ui-account-notifications"],
]);

/**
 * The directory the installed kernel loads one package from.
 *
 * DSH resolves its own packages from its install anchor,
 * `@deepseek-ai/dsh/package.json`, in Node's node_modules lookup order
 * (dsh-app-boot `packageDirFromAnchor`). A project install hoists them to
 * `<root>/node_modules`; a global install (`npm install -g @deepseek-ai/dsh`)
 * keeps them under `<prefix>/node_modules/@deepseek-ai/dsh/node_modules`. The
 * same probe finds either layout, and the copy the kernel itself imports.
 * @param runtimeRoot - directory holding node_modules/@deepseek-ai/dsh.
 * @param name - package name, such as `@deepseek-ai/dsh-llm`.
 * @returns the package directory; the hoisted path when no copy exists.
 */
export function installedPackageDir(runtimeRoot, name) {
  const anchor = resolve(runtimeRoot, "node_modules", "@deepseek-ai", "dsh", "package.json");
  for (const searchPath of createRequire(anchor).resolve.paths(name) ?? []) {
    const candidate = join(searchPath, name);
    const path = join(candidate, "package.json");
    // Match the Windows boot resolver's single, link-following probe.
    if (process.platform === "win32") {
      try {
        if (statSync(path, { throwIfNoEntry: false })) return candidate;
        continue;
      } catch { /* let the original probe decide ambiguous errors */ }
    }
    if (existsSync(path)) return candidate;
  }
  return join(runtimeRoot, "node_modules", name);
}

/**
 * Whether the installed runtime can import one `@deepseek-ai/...` specifier.
 * A subpath must appear in the package's own `exports` map.
 * @param runtimeRoot - installed DSH project root.
 * @param specifier - package name, optionally with a subpath.
 * @returns true when the package and requested export exist.
 */
export function runtimeHas(runtimeRoot, specifier) {
  const [scope, name, ...rest] = specifier.split("/");
  let manifest;
  try { manifest = JSON.parse(readFileSync(join(installedPackageDir(runtimeRoot, scope + "/" + name), "package.json"), "utf8")); }
  catch { return false; }
  if (rest.length === 0) return true;
  return manifest.exports !== undefined && Object.hasOwn(manifest.exports, "./" + rest.join("/"));
}

function hostRowAvailable(runtimeRoot, [id, name]) {
  return !versionedHostRows.has(id) || runtimeHas(runtimeRoot, name);
}

// A later layer replaces the targeted fields only, so `disabled` turns the
// stale row off without rewriting the seeded profile. Rebuilt every launch:
// pointing MyGo back at an older runtime enables the row again.
async function runtimeCompatibilityLayer(runtimeRoot, entries) {
  // Match the composed module name too. A custom provider may reuse its ID.
  const disabled = entries.filter(({ id, name }) =>
    versionedHostRows.has(id) && versionedHostRows.get(id) === name && !runtimeHas(runtimeRoot, name));
  const patches = disabled.map(({ id }) => ({ id, disabled: true }));
  const presetFallback = unavailablePresetDefault(entries);
  if (presetFallback) patches.push(presetFallback);
  // 0.3 rejects nativeOpen on session-controller, even when false. Move it
  // only in this launch's layer so 0.2 can still read the same editable file.
  const files = "@deepseek-ai/dsh-api-workspace-files";
  const sessions = entries.filter(row => row.name === "@deepseek-ai/dsh-api-session-controller" &&
    row.config && Object.hasOwn(row.config, "nativeOpen"));
  if (sessions.length && runtimeHas(runtimeRoot, files + "/remote")) {
    const { default: remote } = await import(officialModule(runtimeRoot, "dsh-api-workspace-files", "lib/typert.remote-client.js"));
    if (remote.descriptors.some(d => d.namespace === "desktopFiles" && d.method === "open")) {
      for (const { id, config } of sessions) {
        const { nativeOpen, ...rest } = config;
        patches.push({ id, config: rest });
        const target = entries.find(row => row.name === files);
        if (target && !Object.hasOwn(target.config ?? {}, "nativeOpen")) {
          patches.push({ id: target.id, config: { ...target.config, nativeOpen } });
        }
      }
    }
  }
  return JSON.stringify(patches) + "\n";
}

// Without a browser transport, the native adapter provides upload storage and
// receipts directly. With LiveShare it decorates the official FileUploads Host,
// retaining that service's identity, HTTP route and staged Session state.
const fileUploads = `import { randomUUID } from "node:crypto";
import { RemoteError, remoteErrorOf } from __DSH_UPLOAD_PROTOCOL__;
export const name = "file-uploads";
export const inject = ["agents", "attachments", "commands"];
export function apply(ctx, config = {}) {
  const mode = new URL(import.meta.url).searchParams.get("delegateOfficial");
  const defaultDelegate = mode?.startsWith("conditional:")
    ? [...ctx.get("loader").entries()].some(entry => entry.options.name === "@deepseek-ai/dsh-client-file-upload" && !entry.disabled)
    : mode === "true";
  const delegateOfficial = config.delegateOfficial ?? defaultDelegate;
  let staged = new WeakMap();
  let agentResolution = { resolver: undefined };
  const stagedOf = (agent) => {
    let map = staged.get(agent.session);
    if (map === undefined) { map = new Map(); staged.set(agent.session, map); }
    return map;
  };
  const attachmentError = (message, reason) => new RemoteError("session/attachment-invalid", message, { reason });
  const store = async (agent, save) => {
    assertOrdinary(agent);
    try { return await save(); }
    catch (error) {
      if (remoteErrorOf(error) !== undefined) throw error;
      if (ctx.attachments.isAttachmentError(error)) throw attachmentError(error.message, error.code);
      throw new RemoteError("gateway/internal", "failed to store file upload: " + String(error), {}, { cause: error });
    }
  };
  const resolveAgent = async (sessionId) => {
    const live = ctx.agents.get(sessionId);
    if (live !== undefined) return live;
    if (agentResolution.resolver === undefined) {
      throw Object.assign(new Error("session is not attached"), { code: "session/not-found", sessionId });
    }
    return agentResolution.resolver(sessionId);
  };
  const assertOrdinary = (agent) => {
    if (agent.session.header.origin === "subagent") {
      throw new RemoteError("subagent/attachment-invalid", "subagent conversations do not accept file uploads", { reason: "SUBAGENT_FILE_UNSUPPORTED" });
    }
  };
  const stage = (agent, attachment, encodedImage) => {
    if (ctx.agents.get(agent.id) !== agent) {
      throw Object.assign(new Error("session was disposed before its file upload completed"), { code: "session/not-found", sessionId: agent.id });
    }
    const receiptId = randomUUID();
    stagedOf(agent).set(receiptId, { attachment, encodedImage });
    return receiptId;
  };
  // Match the official Session-controller and command receipt contract.
  const resolve = (agent, receiptId) => staged.get(agent.session)?.get(receiptId)?.attachment;
  const retire = (session, requestId) => {
    const map = staged.get(session);
    if (map === undefined) return;
    for (const [receiptId, upload] of map) {
      if (upload.requestId === requestId) map.delete(receiptId);
    }
    if (map.size === 0) staged.delete(session);
  };
  const chunks = async (data, limit, signal) => {
    const parts = [];
    let length = 0;
    for await (const part of data) {
      if (signal !== undefined) signal.throwIfAborted();
      length += part.byteLength;
      if (limit !== undefined && length > limit) throw attachmentError("Image exceeds the configured byte limit.", "IMAGE_TOO_LARGE");
      parts.push(part);
    }
    const bytes = new Uint8Array(length);
    let offset = 0;
    for (const part of parts) { bytes.set(part, offset); offset += part.byteLength; }
    return bytes;
  };
  const nativeService = {
    registerAgentResolver(fn) {
      const registration = agentResolution;
      if (registration.resolver !== undefined) throw new Error("file-upload: Agent resolver is already registered");
      registration.resolver = fn;
      return () => { if (registration.resolver === fn) registration.resolver = undefined; };
    },
    async upload(agent, request, signal) {
      if (signal !== undefined) signal.throwIfAborted();
      const file = await store(agent, () => ctx.attachments.admitEncodedFile({
        data: request.data,
        ...(request.name === undefined ? {} : { name: request.name }),
      }));
      return { receiptId: stage(agent, { type: "file", attachment: file }), file };
    },
    async uploadStream(request) {
      const agent = await resolveAgent(request.sessionId);
      const file = await store(agent, () => ctx.attachments.saveFileStream({
        data: request.data,
        ...(request.signal === undefined ? {} : { signal: request.signal }),
        ...(request.name === undefined ? {} : { name: request.name }),
      }));
      return { receiptId: stage(agent, { type: "file", attachment: file }), file };
    },
    async uploadImageStream(request) {
      const agent = await resolveAgent(request.sessionId);
      const limits = ctx.attachments.imageLimits;
      const mediaType = limits.mediaTypes.find((type) => type === request.mediaType);
      if (mediaType === undefined) throw attachmentError("Image type is not accepted by this deployment.", "UNSUPPORTED_IMAGE_TYPE");
      const { data, refs } = await store(agent, async () => {
        const data = await chunks(request.data, Math.min(limits.maxImageBytes, limits.maxMessageImageBytes), request.signal);
        request.signal?.throwIfAborted();
        const refs = await ctx.attachments.saveImages([{
          data,
          mediaType,
          ...(request.name === undefined ? {} : { name: request.name }),
        }]);
        request.signal?.throwIfAborted();
        return { data, refs };
      });
      const encodedImage = { type: "image", mediaType: request.mediaType, data: Buffer.from(data).toString("base64"), ...(refs[0].name === undefined ? {} : { name: refs[0].name }) };
      return { receiptId: stage(agent, { type: "image", attachment: refs[0], encodedBytes: data.byteLength }, encodedImage), image: refs[0] };
    },
    resolve,
    // Preserve encoded images for older controllers as well as the official
    // receipt path used by the current controller and command services.
    async prompt(request, signal) {
      if (signal !== undefined) signal.throwIfAborted();
      const agent = await resolveAgent(request.sessionId);
      const imageReceipts = [];
      const content = request.content.map(part => {
        if (part?.type !== "file") return part;
        const upload = staged.get(agent.session)?.get(part.receiptId);
        if (upload?.encodedImage === undefined) return part;
        imageReceipts.push(part.receiptId);
        return upload.encodedImage;
      });
      if (imageReceipts.length === 0) return ctx.get("sessionController").prompt(request, signal);
      const binding = ctx.get("fileUploads").bindPrompt(agent, [...new Set(imageReceipts)], request.requestId);
      try {
        const answer = await ctx.get("sessionController").prompt({ ...request, content }, signal);
        binding.commit();
        return answer;
      } finally {
        binding[Symbol.dispose]();
      }
    },
    bindPrompt(agent, receiptIds, requestId) {
      const map = staged.get(agent.session);
      const bound = receiptIds.map((receiptId) => {
        const upload = map === undefined ? undefined : map.get(receiptId);
        if (upload === undefined) throw attachmentError("file is not staged", "FILE_NOT_STAGED");
        return { upload, previous: upload.requestId };
      });
      for (const { upload } of bound) upload.requestId = requestId;
      let settled = false;
      return {
        commit() { settled = true; },
        [Symbol.dispose]() {
          if (settled) return;
          for (const { upload, previous } of bound) {
            if (previous === undefined) delete upload.requestId;
            else upload.requestId = previous;
          }
        },
      };
    },
    retirePrompt(agent, requestId) { retire(agent.session, requestId); },
  };
  if (delegateOfficial) {
    ctx.inject(["fileUploads"], child => {
      const service = child.fileUploads;
      staged = service.stagedFiles;
      agentResolution = service.agentResolution;
      child.effect(() => {
        const previous = Object.fromEntries(Object.keys(nativeService).map(key => [key, Object.getOwnPropertyDescriptor(service, key)]));
        Object.assign(service, nativeService);
        return () => {
          for (const [key, descriptor] of Object.entries(previous)) {
            if (descriptor === undefined) delete service[key];
            else Object.defineProperty(service, key, descriptor);
          }
        };
      }, "file-upload: native service methods");
    });
  } else {
    ctx.provide("fileUploads", nativeService);
    ctx.effect(() => ctx.commands.registerFileReceiptResolver((agent, receiptId) => {
      const part = resolve(agent, receiptId);
      return part?.type === "file" ? part.attachment : undefined;
    }), "file-upload: command file receipt resolver");
  }
  ctx.effect(() => ctx.on("session/event", (session, event) => {
    if (event.type !== "user/message" || event.data.source?.kind !== "user" || typeof event.data.source?.rpcId !== "string") return;
    retire(session, event.data.source.rpcId);
  }), "file-upload: retire receipts");
  ctx.effect(() => ctx.on("session/disposed", (session) => { staged.delete(session); }), "file-upload: dispose staging");
}
`;
const interactions = `export const name = "bridge-interactions";
export function apply(ctx) {
  const bridge = globalThis.__DSH_NATIVE_INTERACTIONS;
  if (!bridge) throw new Error("native interaction bridge was not installed");
  ctx.on("approval/request", (request, next) => bridge.approval(request, next));
  ctx.on("user-questions/request", (request, next) => bridge.question(request, next));
  bridge.watchComputerUse?.(ctx);
}
`;

// Only these four presets were ever seeded as editable inserts by MyGo.
// A later official ID may already belong to a user-created preset.
const legacyPresetInserts = new Set(["standard", "ptc", "minimal", "cordis"]);
const nativePresetPluginName = "@deepseek-ai/dsh-agent-preset";

function unavailablePresetDefault(entries) {
  const registry = entries.find(row => row.id === "agent-preset-registry" &&
    row.name === "@deepseek-ai/dsh-agent-preset-registry" && row.disabled !== true);
  const config = registry?.config;
  if (config?.selectedDefault !== "chat") return;
  const active = id => entries.some(row => row.name === nativePresetPluginName &&
    row.config?.id === id && row.disabled !== true);
  // An older installation cannot start new Sessions under the chat preset.
  // Preserve both the user's selection and all recorded Session compositions.
  if (!active("chat") && active(config.default ?? "standard")) {
    const { selectedDefault, ...rest } = config;
    return { id: registry.id, config: rest };
  }
}

function presetYamlDocument(yaml, source, label) {
  const document = yaml.parseDocument(source, {
    customTags: [{ tag: "tag:yaml.org,2002:js", resolve: value => value }],
  });
  if (document.errors[0]) throw document.errors[0];
  if (!yaml.isSeq(document.contents)) throw new Error(`${label} must be a YAML sequence`);
  return document;
}

// The preset, registry and uploads migrations visit the same YAML in order.
// Share the syntax tree within one boot only. Read the file each time so a
// migration or edit replaces the tree before the next visitor runs.
function nativePatchReader(runtimeRoot, path) {
  const yaml = createRequire(officialModule(runtimeRoot, "dsh-config-editor"))("yaml");
  let last;
  return label => {
    const source = readFileSync(path, "utf8");
    if (last?.source !== source) {
      last = { yaml, source, document: presetYamlDocument(yaml, source, label) };
    }
    return last;
  };
}

function findPresetDeclaration(yaml, document, name) {
  for (const patch of document.contents.items) {
    const inserted = yaml.isMap(patch) && patch.get("insert", true);
    if (!yaml.isSeq(inserted)) continue;
    for (const row of inserted.items) {
      if (yaml.isMap(row) && row.get("id") === `preset-${name}` && row.get("name") === nativePresetPluginName) return row;
    }
  }
  throw new Error(`Official preset ${JSON.stringify(name)} has no declaration`);
}

function isRetiredPresetPlugin(yaml, row) {
  return yaml.isMap(row) && row.get("name") === "@deepseek-ai/dsh-tool-subagent-control/list-agents";
}

// Only migrate confirmed removed exports and renamed configuration. Unrelated
// tools, expressions, custom presets and explicit later overrides stay owned by users.
function migratePresetPluginList(yaml, plugins) {
  let changed = false;
  for (let index = 0; index < plugins.items.length;) {
    const row = plugins.items[index];
    if (isRetiredPresetPlugin(yaml, row)) {
      plugins.items.splice(index, 1);
      changed = true;
      continue;
    }
    if (!yaml.isMap(row)) { index++; continue; }
    const config = row.get("config", true);
    if (row.get("id") === "tool-subagent" && yaml.isMap(config) && config.has("modelSelectionSettings")) {
      const selection = config.get("modelSelectionSettings", true);
      config.delete("modelSelectionSettings");
      if (!config.has("modelSelection")) config.set("modelSelection", selection);
      if (config.get("modelSelection") === true && !config.has("modelDiscovery")) config.set("modelDiscovery", true);
      changed = true;
    }
    if ((row.get("group") === true || row.get("name") === "cordis:group") && yaml.isSeq(config)) {
      changed = migratePresetPluginList(yaml, config) || changed;
    }
    index++;
  }
  return changed;
}

function clonePresetValue(value) {
  return value && typeof value.clone === "function" ? value.clone() : value;
}

function presetPairKey(pair) {
  return pair.key && typeof pair.key === "object" && "value" in pair.key ? pair.key.value : pair.key;
}

function mergePresetMap(yaml, document, current, legacy) {
  const merged = yaml.isMap(current) ? current.clone() : legacy.clone();
  for (const pair of legacy.items) {
    const key = presetPairKey(pair);
    const oldValue = pair.value;
    const currentValue = yaml.isMap(current) ? current.get(key, true) : undefined;
    if (key === "plugins" && yaml.isSeq(oldValue)) {
      merged.set(key, mergePresetPluginList(yaml, document, currentValue, oldValue));
    } else if (yaml.isMap(oldValue) && yaml.isMap(currentValue)) {
      merged.set(key, mergePresetMap(yaml, document, currentValue, oldValue));
    } else {
      merged.set(key, clonePresetValue(oldValue));
    }
  }
  return merged;
}

// An absent legacy plugin may be a user deletion. Preserve the old selection
// and ordering; only matching plugins inherit new official config defaults.
function mergePresetPluginList(yaml, document, current, legacy) {
  const merged = new yaml.YAMLSeq(document.schema);
  const currentRows = yaml.isSeq(current) ? current.items : [];
  for (const oldRow of legacy.items) {
    if (isRetiredPresetPlugin(yaml, oldRow)) continue;
    if (!yaml.isMap(oldRow)) { merged.add(clonePresetValue(oldRow)); continue; }
    const currentRow = currentRows.find(row => yaml.isMap(row) && row.get("id") === oldRow.get("id") && row.get("name") === oldRow.get("name"));
    const row = currentRow ? currentRow.clone() : oldRow.clone();
    for (const pair of oldRow.items) {
      const key = presetPairKey(pair);
      const previous = currentRow?.get(key, true);
      if (key === "config" && yaml.isSeq(pair.value) && (oldRow.get("group") === true || oldRow.get("name") === "cordis:group")) {
        row.set(key, mergePresetPluginList(yaml, document, previous, pair.value));
      } else if (yaml.isMap(pair.value) && yaml.isMap(previous)) {
        row.set(key, mergePresetMap(yaml, document, previous, pair.value));
      } else {
        row.set(key, clonePresetValue(pair.value));
      }
    }
    merged.add(row);
  }
  return merged;
}

function migrateNativePresetPatch(yaml, patchPath, source, document, official) {
  let changed = false;
  const next = [];
  for (const patch of document.contents.items) {
    if (!yaml.isMap(patch)) { next.push(patch); continue; }
    const insert = patch.get("insert", true);
    if (yaml.isSeq(insert)) {
      const kept = [], migrated = [];
      for (const row of insert.items) {
        const id = yaml.isMap(row) ? row.get("id") : undefined;
        const name = typeof id === "string" && id.startsWith("preset-") ? id.slice(7) : undefined;
        if (!official.has(name) || row.get("name") !== nativePresetPluginName) { kept.push(row); continue; }
        const override = row.clone();
        const config = override.get("config", true);
        const plugins = yaml.isMap(config) ? config.get("plugins", true) : undefined;
        if (yaml.isSeq(plugins)) {
          migratePresetPluginList(yaml, plugins);
          override.set("config", mergePresetMap(yaml, document, official.get(name).get("config", true), config));
        }
        migrated.push(override);
        changed = true;
      }
      if (migrated.length > 0) {
        if (kept.length > 0 || patch.items.length > 1) {
          const remaining = patch.clone();
          remaining.get("insert", true).items = kept;
          next.push(remaining);
        } else {
          if (patch.commentBefore) migrated[0].commentBefore = [patch.commentBefore, migrated[0].commentBefore].filter(Boolean).join("\n");
          if (patch.comment) migrated.at(-1).comment = [migrated.at(-1).comment, patch.comment].filter(Boolean).join("\n");
        }
        next.push(...migrated);
        continue;
      }
    }
    const id = patch.get("id");
    const name = typeof id === "string" && id.startsWith("preset-") ? id.slice(7) : undefined;
    const config = patch.get("config", true);
    const plugins = yaml.isMap(config) ? config.get("plugins", true) : undefined;
    if (official.has(name) && yaml.isSeq(plugins)) changed = migratePresetPluginList(yaml, plugins) || changed;
    next.push(patch);
  }
  if (!changed) return;
  document.contents.items = next;
  savePresetMigration(patchPath, "preset", source, document);
}

function savePresetMigration(patchPath, kind, source, document) {
  seed(`${patchPath}.${kind}-migration.bak`, source);
  const pending = `${patchPath}.${process.pid}.${kind}-migration.tmp`;
  try {
    writeFileSync(pending, String(document), { encoding: "utf8", mode: statSync(patchPath).mode & 0o777 });
    renameSync(pending, patchPath);
  } catch (error) {
    try { rmSync(pending, { force: true }); } catch { /* Retain the authoritative original. */ }
    throw error;
  }
}

// ConfigEditor reloads bundle layers from the profile manifest on every write.
// A build-owned bundle, refreshed from this installation at each boot, survives
// that reload while leaving the editable profile patch above the official defaults.
function refreshNativePresetBundle(runtimeRoot, profileDir, patchPath, readPatch) {
  const name = "@dsh-mygo/native-agent-presets";
  const dir = join(profileDir, "node_modules", name);
  mkdirSync(dir, { recursive: true });
  const refresh = (path, content) => {
    if (existsSync(path) && readFileSync(path, "utf8") === content) return;
    const pending = `${path}.${process.pid}.tmp`;
    writeFileSync(pending, content, { encoding: "utf8", mode: 0o600 });
    renameSync(pending, path);
  };
  const { yaml, source: userSource, document: user } = readPatch("Native profile patch");
  const custom = new Set();
  for (const patch of user.contents.items) {
    const inserted = yaml.isMap(patch) && patch.get("insert", true);
    if (!yaml.isSeq(inserted)) continue;
    for (const row of inserted.items) {
      if (!yaml.isMap(row)) continue;
      const id = row.get("id");
      const preset = row.get("name") === nativePresetPluginName;
      if (typeof id === "string" && id.startsWith("preset-")) {
        if (preset && legacyPresetInserts.has(id.slice(7))) continue;
        custom.add(id.slice(7));
      }
      const config = row.get("config", true);
      if (preset && yaml.isMap(config)) custom.add(config.get("id"));
    }
  }
  // Follow the installed Web bundle's order. Never import its UI or other
  // unrelated patches, and never resurrect undeclared files after a downgrade.
  const web = installedPackageDir(runtimeRoot, "@deepseek-ai/dsh-web-app");
  const declared = JSON.parse(readFileSync(join(web, "package.json"), "utf8")).dsh?.bundle?.patch;
  const official = new Map(), sources = [];
  for (const file of [declared].flat()) {
    const id = typeof file === "string" && /^\.\/presets\/([\w-]+)\.patch\.yml$/.exec(file)?.[1];
    if (!id || custom.has(id)) continue;
    if (official.has(id)) throw new Error(`Duplicate official preset ${id}`);
    const path = join(web, file);
    const source = readFileSync(path, "utf8");
    const document = presetYamlDocument(yaml, source, path);
    const row = findPresetDeclaration(yaml, document, id);
    official.set(id, row);
    // The bridge handles both blocking and timed questions. The installed
    // preset owns the model-facing schema, including any timeout option.
    sources.push(source.trimEnd());
  }
  if (!sources.length && !custom.size) throw new Error("Official Web bundle declares no agent presets");
  refresh(join(dir, "cordis.patch.yml"), (sources.join("\n\n") || "[]") + "\n");
  refresh(join(dir, "package.json"), JSON.stringify({ name, version: "1.0.0", private: true, dsh: { bundle: { patch: "./cordis.patch.yml" } } }, null, 2) + "\n");
  const manifestPath = join(profileDir, "package.json");
  const manifest = JSON.parse(readFileSync(manifestPath, "utf8"));
  const bundles = manifest.dsh?.profile?.bundles;
  if (!Array.isArray(bundles)) throw new Error("Native profile has no bundle list");
  if (!bundles.includes(name)) {
    bundles.push(name);
    refresh(manifestPath, JSON.stringify(manifest, null, 2) + "\n");
  }
  migrateNativePresetPatch(yaml, patchPath, userSource, user, official);
}

function migrateNativeUploadPatch(profileDir, parsePatches, readPatch) {
  const path = join(profileDir, "cordis.patch.yml");
  const { yaml, source, document } = readPatch("Native upload profile patch");
  const ownedNames = new Set(["./file-uploads.mjs", join(profileDir, "file-uploads.mjs"), pathToFileURL(join(profileDir, "file-uploads.mjs")).href]);
  const check = (row, nested = false) => {
    if (!yaml.isMap(row)) return;
    const id = row.get("id"), name = row.get("name");
    if (id === "file-uploads" && (nested || name !== undefined && !ownedNames.has(name))) {
      throw new Error("Native file-uploads row has a custom name or scope; cannot safely migrate the client-owned upload provider");
    }
    if (ownedNames.has(name) && id !== "file-uploads") {
      throw new Error("Native upload adapter has a custom row ID; cannot safely migrate the client-owned upload provider");
    }
    const config = row.get("config", true);
    if ((row.get("group") === true || row.get("name") === "cordis:group") && yaml.isSeq(config)) {
      for (const child of config.items) check(child, true);
    }
  };
  let ownedInserts = 0;
  for (const patch of document.contents.items) {
    check(patch);
    const insert = yaml.isMap(patch) && patch.get("insert", true);
    if (yaml.isSeq(insert)) for (const row of insert.items) {
      check(row);
      if (!yaml.isMap(row) || row.get("id") !== "file-uploads") continue;
      if (!ownedNames.has(row.get("name")) || ++ownedInserts > 1) {
        throw new Error("Native upload adapter has ambiguous insert rows; cannot safely migrate the client-owned upload provider");
      }
    }
  }
  const asOverride = row => {
    const override = row.clone();
    const pair = override.items.find(item => presetPairKey(item) === "name");
    const comments = [pair?.key?.commentBefore, pair?.key?.comment, pair?.value?.commentBefore, pair?.value?.comment].filter(Boolean);
    override.delete("name");
    if (comments.length > 0) override.commentBefore = [override.commentBefore, ...comments].filter(Boolean).join("\n");
    return override;
  };
  let changed = false;
  const next = [];
  for (const patch of document.contents.items) {
    const insert = yaml.isMap(patch) && patch.get("insert", true);
    if (!yaml.isSeq(insert)) {
      if (yaml.isMap(patch) && patch.get("id") === "file-uploads" && ownedNames.has(patch.get("name"))) {
        next.push(asOverride(patch));
        changed = true;
      } else next.push(patch);
      continue;
    }
    const overrides = [];
    insert.items = insert.items.filter(row => {
      if (!yaml.isMap(row) || row.get("id") !== "file-uploads") return true;
      overrides.push(asOverride(row));
      changed = true;
      return false;
    });
    if (overrides.length === 0) { next.push(patch); continue; }
    if (insert.items.length > 0 || patch.items.length > 1) next.push(patch);
    else {
      if (patch.commentBefore) overrides[0].commentBefore = [patch.commentBefore, overrides[0].commentBefore].filter(Boolean).join("\n");
      if (patch.comment) overrides.at(-1).comment = [overrides.at(-1).comment, patch.comment].filter(Boolean).join("\n");
    }
    next.push(...overrides);
  }
  if (!changed) return;
  document.contents.items = next;
  const pending = `${path}.${process.pid}.uploads-migration.tmp`;
  try {
    writeFileSync(pending, String(document), { encoding: "utf8", mode: statSync(path).mode & 0o777 });
    const patches = parsePatches("dsh-mygo", pending);
    return {
      patches,
      commit() {
        seed(`${path}.uploads-migration.bak`, source);
        renameSync(pending, path);
      },
      dispose() { rmSync(pending, { force: true }); },
    };
  } catch (error) {
    try { rmSync(pending, { force: true }); } catch { /* Keep the user's original file. */ }
    throw error;
  }
}

// Ask the installed SDK to check the manifest and entry points in place.
// The actual copy into this Host's home belongs to the first tool invocation.
export async function validatePrimaryRuntime(runtimeRoot, env = process.env) {
  const source = env.DSH_PRIMARY_RUNTIME;
  if (!source) return;
  try {
    if (!isAbsolute(source)) throw new Error("expected an absolute path");
    const sdk = await import(officialModule(runtimeRoot, "dsh-tool-workspace-dependencies"));
    await sdk.resolvePrimaryRuntime(source);
  } catch (error) {
    delete env.DSH_PRIMARY_RUNTIME;
    console.warn("MyGo: bundled workspace dependencies unavailable:", error.message);
  }
}

// Read only desktop-relevant parts of the installed composition. In 0.3
// import and CUA moved from separate bundles into this roster. Never load
// web-startup, its HTTP server or its automatic browser directory picker.
function installedNativeRows(runtimeRoot, appBoot, withViewer) {
  const dir = installedPackageDir(runtimeRoot, "@deepseek-ai/dsh-web-app");
  const empty = { defaults: [], viewerRows: [] };
  if (!existsSync(join(dir, "package.json"))) return empty;
  const manifest = JSON.parse(readFileSync(join(dir, "package.json"), "utf8"));
  if (!manifest.dsh?.bundle) return empty;
  const patches = appBoot.bundlePatchPaths(dir, manifest.dsh.bundle)
    .filter(path => !/[\\/]presets[\\/]/.test(path))
    .flatMap(path => appBoot.loadOverlayPatches("dsh-mygo", path));
  // The Web overrides of base/agent rows are irrelevant here. composeEntries
  // still applies any in-bundle overrides to the roster it inserts.
  const entries = appBoot.composeEntries([patches], () => {});
  // Browser presence belongs to the optional viewer. Its official device
  // hub and display rows come through selectNativeViewerRows below.
  const names = new Set(["dsh-deepseek-chat-import", "dsh-client-ui-react", "dsh-cua", "dsh-cua/runtime-group",
    "dsh-tool-workspace-dependencies", "dsh-skill-office", "dsh-deliverable-file-references",
    "dsh-action-cards", "dsh-plugin-recommendations", "dsh-creation-recommendations"]
    .map(name => "@deepseek-ai/" + name));
  const defaults = entries.filter(row => names.has(row.name));
  const viewerRows = withViewer ? selectNativeViewerRows(entries, name => {
    const path = join(installedPackageDir(runtimeRoot, name), "package.json");
    return existsSync(path) ? JSON.parse(readFileSync(path, "utf8")) : undefined;
  }) : [];
  return { defaults, viewerRows };
}

// Cordis updates a config change in place, but a name-only change does not
// reimport the module. User config may replace the mode-bearing default object;
// stop that old adapter before the complete next generation registers its owner.
// The official recompose path recreates the removed entry from its new options.
export async function prepareNativeHostReload(root, plan) {
  const next = plan.patches.flatMap(patch => patch.insert ?? []).find(row => row.id === "file-uploads");
  if (!next) return;
  const identity = name => {
    try {
      const url = new URL(name);
      url.searchParams.delete("delegateOfficial");
      return url.href;
    } catch { return undefined; }
  };
  const owned = identity(next.name);
  if (owned === undefined) return;
  const conditional = new URL(next.name).searchParams.get("delegateOfficial")?.startsWith("conditional:");
  for (const entry of root.get("loader")?.entries() ?? []) {
    if (entry.options.id !== next.id || identity(entry.options.name) !== owned) continue;
    if (entry.options.name === next.name && !conditional) continue;
    const unchangedCondition = entry.options.name === next.name && conditional;
    const include = entry.parent.tree.ctx.fiber.entry;
    const fiber = entry.fiber;
    entry.parent.remove(entry.options.id);
    await fiber?.await();
    if (unchangedCondition && include?.options.name === "cordis:include") {
      // Entry.update skips identical configs. The public fiber update still
      // reapplies the Include, without writing its file, and reevaluates !!js.
      await include.fiber.update(include.options.config, true);
    }
  }
}

// Refresh only the client-owned lower-priority layer. ConfigEditor reloads it
// through the ordinary manifest, so enabling an optional bundle can refresh
// dependencies without losing them on its next settings write. User patches
// stay above these defaults, including explicit disables and custom config.
export async function refreshNativeHostProfile(runtimeRoot, profileDir, options = {}) {
  const appBoot = await import(officialModule(runtimeRoot, "dsh-app-boot"));
  const { INSTALL_ANCHOR } = await import(officialModule(runtimeRoot, "dsh", "lib/profile-boot.js"));
  const profile = appBoot.loadProfileDirectory("dsh-mygo", profileDir, INSTALL_ANCHOR);
  return refreshHostLayers(runtimeRoot, profileDir, options, appBoot, profile);
}

function refreshHostLayers(runtimeRoot, profileDir, options, appBoot, profile,
    readPatch = nativePatchReader(runtimeRoot, join(profileDir, "cordis.patch.yml"))) {
  const { composeEntries } = appBoot;
  const migration = migrateNativeUploadPatch(profileDir, appBoot.loadOverlayPatches, readPatch);
  try {
    if (migration) profile.patches = migration.patches;
    const inherited = profile.layers.filter(layer => layer.packageName !== NATIVE_HOST_SERVICES_BUNDLE).map(layer => layer.patches);
    const nativeUploadRow = { id: "file-uploads", name: pathToFileURL(join(profileDir, "file-uploads.mjs")).href };
    const entries = composeEntries([...inherited, [{ insert: [nativeUploadRow] }], profile.patches], () => {});
    const localViewer = new URL("./native_liveshare_viewer.mjs", import.meta.url);
    const viewerModule = options.viewerModule ?? (existsSync(localViewer) ? localViewer.href : undefined);
    const { defaults, viewerRows } = installedNativeRows(runtimeRoot, appBoot, optionalNativeHostFeatures(entries).liveshare.enabled);
    const plan = buildNativeHostPatches(entries.filter(row => row.id !== nativeUploadRow.id), {
      defaults,
      composeDefaults: rows => composeEntries([...inherited, [{ insert: rows }], profile.patches], () => {}),
      available: name => runtimeHas(runtimeRoot, name),
      versionedRows: versionedHostRows,
      viewerModule,
      viewerConfig: { runtimeRoot, ...options.viewerConfig },
      viewerRows,
      nativeUploadRow,
    });
    const plannedUpload = plan.patches.flatMap(patch => patch.insert).find(row => row.id === nativeUploadRow.id);
    const effectiveUpload = composeEntries([...inherited, plan.patches, profile.patches], () => {}).find(row => row.id === nativeUploadRow.id);
    if (effectiveUpload?.disabled !== true) {
      const explicitMode = effectiveUpload?.config?.delegateOfficial;
      const nameOverride = effectiveUpload?.name !== plannedUpload?.name;
      if (explicitMode !== undefined && JSON.stringify(explicitMode) !== JSON.stringify(plannedUpload.config.delegateOfficial)
          || nameOverride && explicitMode === undefined && plannedUpload.config.delegateOfficial !== false) {
        throw new Error("Native file-uploads configuration conflicts with the official upload provider; preserve the client-owned module name and its delegateOfficial mode");
      }
    }
    const directory = join(profileDir, "node_modules", NATIVE_HOST_SERVICES_BUNDLE);
    mkdirSync(directory, { recursive: true });
    let changed = false;
    const refresh = (path, content) => {
      if (existsSync(path) && readFileSync(path, "utf8") === content) return;
      const pending = `${path}.${process.pid}.tmp`;
      try {
        writeFileSync(pending, content, { encoding: "utf8", mode: 0o600 });
        renameSync(pending, path);
        changed = true;
      } catch (error) {
        try { rmSync(pending, { force: true }); } catch { /* Keep the original layer. */ }
        throw error;
      }
    };
    const patchPath = join(directory, "cordis.patch.yml");
    refresh(patchPath, JSON.stringify(plan.patches, null, 2) + "\n");
    refresh(join(directory, "package.json"), JSON.stringify({
      name: NATIVE_HOST_SERVICES_BUNDLE, version: "1.0.0", private: true,
      dsh: { bundle: { patch: "./cordis.patch.yml" } },
    }, null, 2) + "\n");
    const manifestPath = join(profileDir, "package.json");
    const manifest = JSON.parse(readFileSync(manifestPath, "utf8"));
    const bundles = manifest.dsh?.profile?.bundles;
    if (!Array.isArray(bundles)) throw new Error("Native profile has no bundle list");
    const previousBundleCount = bundles.length;
    const base = bundles.indexOf("@deepseek-ai/dsh-base");
    const teamInBase = profile.layers.some(layer => layer.packageName === "@deepseek-ai/dsh-base" &&
      layer.patches.some(patch => patch.insert?.some(row => row.id === "agent-team" && row.name === "@deepseek-ai/dsh-agent-team")));
    const previousTeam = manifest.mygoTeamInBase;
    // 0.2.2's loader drops the old Team bundle from the writable manifest.
    // Restore its position only on a return from that layout. Never re-add a
    // bundle the user removed on a subsequent launch of the same old SDK.
    if (teamInBase) {
      manifest.mygoTeamInBase = true;
    } else if (base >= 0 && runtimeHas(runtimeRoot, legacyTeamBundle)) {
      if (previousTeam === true && !bundles.includes(legacyTeamBundle) && !entries.some(row =>
        ["agent-team", "tool-agent-team", "ui-agent-team"].includes(row.id) ||
        /^@deepseek-ai\/dsh-experimental-(?:tool-|client-ui-)?agent-team$/.test(row.name))) {
        bundles.splice(base + 1, 0, legacyTeamBundle);
      }
      delete manifest.mygoTeamInBase;
    }
    if (!bundles.includes(NATIVE_HOST_SERVICES_BUNDLE)) bundles.push(NATIVE_HOST_SERVICES_BUNDLE);
    if (bundles.length !== previousBundleCount || previousTeam !== manifest.mygoTeamInBase) {
      refresh(manifestPath, JSON.stringify(manifest, null, 2) + "\n");
    }
    if (migration) {
      migration.commit();
      changed = true;
    }
    return { ...plan, changed, patchPath, bundleDirectory: directory };
  } finally {
    migration?.dispose();
  }
}

const SESSION_QUERY_OVERRIDE_ID = "- id: session-query-sqlite\n  config:";

// sessionQueryOverride enables the official full-text Session search on the
// mounted query index. The derived index lives beside the runtime state; it is
// disposable and rebuilt from the Session logs.
function sessionQueryOverride(dshHome) {
  const path = join(dshHome, "session-query", "index.sqlite").replaceAll("\\", "/");
  return SESSION_QUERY_OVERRIDE_ID + "\n    path: " + JSON.stringify(path) + "\n    openAt: first-search\n";
}

// Share only the adjacent marker checks. Keep the fresh read before each
// legacy append, and recheck the file after a write before testing another row.
function ensureNativePatchRows(path, dshHome, existingDesktopPatch, terminalHost) {
  const read = () => readFileSync(path, "utf8");
  let source = read();
  if (existingDesktopPatch && !source.includes(SESSION_QUERY_OVERRIDE_ID)) {
    writeFileSync(path, read().trimEnd() + "\n" + sessionQueryOverride(dshHome), "utf8");
    source = read();
  }
  if (terminalHost && !source.includes("id: terminal-controller")) {
    writeFileSync(path, read().trimEnd()
      + "\n- insert:\n    - id: terminal-controller\n      name: '@deepseek-ai/dsh-api-terminal-controller'\n", "utf8");
    source = read();
  }
  if (!source.includes("id: client-modules")) {
    writeFileSync(path, read().trimEnd()
      + "\n- insert:\n    - id: client-modules\n      name: '@deepseek-ai/dsh-client-modules'\n", "utf8");
  }
}

function seed(path, data) {
  try { writeFileSync(path, data, { encoding: "utf8", flag: "wx", mode: 0o600 }); }
  catch (error) { if (error.code !== "EEXIST") throw error; }
}

export function officialModule(runtimeRoot, pkg, file = "lib/index.js") {
  return pathToFileURL(join(installedPackageDir(runtimeRoot, "@deepseek-ai/" + pkg), file)).href;
}

// A newer base declares a disabled registry, so it needs an override. On a
// switch back to an older base that same override has no target: the Session
// controller silently starts Agents without any preset or its tools.
function migratePresetRegistry(patchPath, baseEntries, readPatch) {
  const id = "agent-preset-registry";
  const inherited = baseEntries.some(row => row.id === id);
  const { yaml: { isMap, isSeq }, source, document } = readPatch("Native profile patch");
  const items = document.contents.items;
  const registry = row => isMap(row) && row.get("id") === id && row.get("name") === "@deepseek-ai/dsh-agent-preset-registry";
  if (!inherited) {
    // Restore only MyGo's full declaration, in place. An existing insert
    // (including a custom provider) and subsequent user overrides take priority.
    if (items.some(item => {
      const insert = isMap(item) && item.get("insert");
      return isSeq(insert) && insert.items.some(row => isMap(row) && row.get("id") === id);
    })) return;
    const index = items.findIndex(registry);
    if (index < 0) return;
    const insert = document.createNode({ insert: [] });
    insert.get("insert").add(items[index]);
    items[index] = insert;
    return savePresetMigration(patchPath, "registry", source, document);
  }
  let changed = false;
  for (let index = 0; index < items.length; index++) {
    const item = items[index];
    const insert = isMap(item) && !item.has("id") && item.get("insert");
    if (!isSeq(insert)) continue;
    const overrides = [];
    insert.items = insert.items.filter(row => {
      if (!registry(row)) return true;
      if (!row.has("disabled")) row.set("disabled", false);
      overrides.push(row);
      return false;
    });
    if (overrides.length === 0) continue;
    changed = true;
    if (insert.items.length === 0 && item.items.length === 1) {
      if (item.commentBefore) overrides[0].commentBefore = [item.commentBefore, overrides[0].commentBefore].filter(Boolean).join("\n");
      if (item.comment) overrides.at(-1).comment = [overrides.at(-1).comment, item.comment].filter(Boolean).join("\n");
      items.splice(index, 1, ...overrides);
      index += overrides.length - 1;
    } else {
      items.splice(index + 1, 0, ...overrides);
      index += overrides.length;
    }
  }
  if (changed) savePresetMigration(patchPath, "registry", source, document);
}

// Use one SDK-owned profile for settings and installed packages, with a separate
// DSH_HOME and cwd per process. Never copy credentials or borrow ~/.dsh.
export async function resolveNativeProfile(runtimeRoot, dshHome, managementHome) {
  const managed = managementHome !== undefined;
  if (managed) await validatePrimaryRuntime(runtimeRoot);
  const profileName = managed ? "native-desktop" : "native-runtime";
  const profileDir = join(managementHome ?? dshHome, "profiles", profileName);
  mkdirSync(profileDir, { recursive: true });
  const available = (row) => hostRowAvailable(runtimeRoot, row);
  const rows = requiredHost.filter(row => available(row) && (!managed || row[0] !== "file-uploads"));
  // The official Host plugin behind the rightbar terminal. The base bundle
  // provides subprocess, sandboxPolicy, workingDirectory and typert, so the
  // same TerminalController the Web app mounts is available here.
  const terminalHost = runtimeHas(runtimeRoot, "@deepseek-ai/dsh-api-terminal-controller");
  if (terminalHost) rows.push(["terminal-controller", "@deepseek-ai/dsh-api-terminal-controller"]);
  const notificationsHost = runtimeHas(runtimeRoot, "@deepseek-ai/dsh-client-ui-account-notifications");
  if (notificationsHost) rows.push(["ui-account-notifications", "@deepseek-ai/dsh-client-ui-account-notifications"]);
  if (managed) rows.push(...managedHost.filter(available));
  else rows.push(["tool-ask-user", "@deepseek-ai/dsh-tool-ask-user", "        mode: timed\n        timeout: -1\n"]);
  // Executable adapter code belongs to this build, unlike the writable profile.
  // Refresh it on upgrade so fixes also reach existing desktop installations.
  const uploadPath = join(profileDir, "file-uploads.mjs");
  const uploadSource = fileUploads.replace("__DSH_UPLOAD_PROTOCOL__", JSON.stringify(officialModule(runtimeRoot, "dsh-typert-protocol")));
  if (!existsSync(uploadPath) || readFileSync(uploadPath, "utf8") !== uploadSource) {
    const pending = uploadPath + "." + process.pid + ".tmp";
    writeFileSync(pending, uploadSource, { encoding: "utf8", mode: 0o600 });
    renameSync(pending, uploadPath);
  }
  seed(join(profileDir, "interactions.mjs"), interactions);
  const patchPath = join(profileDir, "cordis.patch.yml");
  // The old native-runtime file was regenerated at launch; keep that behavior
  // for standalone clients. A desktop profile is seeded once, never reset.
  const existingDesktopPatch = managed && existsSync(patchPath);
  if (!existingDesktopPatch) {
    let patch = "- insert:\n" + rows.map(([id, name, config]) =>
      `    - id: ${id}\n      name: '${name}'\n${config ? `      config:\n${config}` : ""}`,
    ).join("");
    if (managed) {
      // Select the official Team and Market host bundles, not their UI rows.
      for (const id of [...shellSettings, "ui-agent-team", "ui-plugin-market"]) patch += `- id: ${id}\n  disabled: true\n`;
      // Official presets are installed-version layers, followed by user overrides.
      patch += `- id: deepseek-account\n  config:\n    desktopPlatform: !!js "['win32','darwin'].includes(process.platform) ? process.platform : null"\n`;
      // The base bundle mounts the SQLite session-query index with openAt
      // "never", which the sidebar content search cannot use. This later layer
      // enables it with a disposable index next to this runtime's own state,
      // as the bundle's README directs (dsh-base/cordis.patch.yml:149-161).
      patch += sessionQueryOverride(dshHome);
    }
    if (managed) seed(patchPath, patch);
    else writeFileSync(patchPath, patch, "utf8");
  }
  ensureNativePatchRows(patchPath, dshHome, existingDesktopPatch, terminalHost);
  const bundles = ["@deepseek-ai/dsh-base"];
  // 0.2.2 retired the Team profile bundle and composes Team in dsh-base; its
  // loader also drops the retired name from an existing manifest.
  if (managed) {
    bundles.push(...[legacyTeamBundle, "@deepseek-ai/dsh-experimental-plugin-market-bundle"]
      .filter((bundle) => runtimeHas(runtimeRoot, bundle)));
  }
  seed(join(profileDir, "package.json"), JSON.stringify({
    name: "dsh-mygo-native-profile", private: true, type: "module",
    dsh: { profile: { bundles } },
  }, null, 2) + "\n");
  const readPatch = managed ? nativePatchReader(runtimeRoot, patchPath) : undefined;
  if (managed) refreshNativePresetBundle(runtimeRoot, profileDir, patchPath, readPatch);
  const patchFiles = [];
  mkdirSync(join(dshHome, "adapter"), { recursive: true });
  if (managed) {
    // A runtime-only path override is not part of the editable settings. The
    // SDK credentials provider watches and locks this single managed document.
    const overlay = join(dshHome, "adapter", "shared-profile.patch.yml");
    writeFileSync(overlay, `- id: credentials\n  config:\n    path: ${JSON.stringify(join(managementHome, ".credentials.yaml"))}\n`, "utf8");
    patchFiles.push(overlay);
  }
  const appBoot = await import(officialModule(runtimeRoot, "dsh-app-boot"));
  const { composeEntries, loadProfileDirectory, reportSkippedBundles } = appBoot;
  const { INSTALL_ANCHOR } = await import(officialModule(runtimeRoot, "dsh", "lib/profile-boot.js"));
  // Resolve bundles once per boot, including SDK migrations and version checks.
  // Keep this pass synchronous. Read the user layer after registry migration,
  // and let the SDK resolve the full profile again if we wrote any host layer.
  let profile = loadProfileDirectory("dsh-mygo", profileDir, INSTALL_ANCHOR, { userLayer: !managed });
  if (managed) {
    migratePresetRegistry(patchPath, composeEntries(profile.layers.map(layer => layer.patches)), readPatch);
    profile.patches = appBoot.loadOverlayPatches("dsh-mygo", patchPath);
    const { changed } = refreshHostLayers(runtimeRoot, profileDir, {}, appBoot, profile, readPatch);
    if (changed) profile = loadProfileDirectory("dsh-mygo", profileDir, INSTALL_ANCHOR);
  }
  reportSkippedBundles("dsh-mygo", profile);
  const compatibility = join(dshHome, "adapter", "runtime-compat.patch.yml");
  const entries = composeEntries([...profile.layers.map(layer => layer.patches), profile.patches], () => {});
  writeFileSync(compatibility, await runtimeCompatibilityLayer(runtimeRoot, entries), "utf8");
  patchFiles.push(compatibility);
  return { profile: profileName, patchFiles, resolvedProfile: { profile, installAnchor: INSTALL_ANCHOR } };
}
