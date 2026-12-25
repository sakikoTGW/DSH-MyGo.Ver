// The native client reuses the official Host entries, independently of the
// browser Client half exported by some of the same packages.
export const NATIVE_HOST_SERVICES_BUNDLE = "@dsh-mygo/native-host-services";

const coreRows = [
  ["file-reference-local", "@deepseek-ai/dsh-file-reference-local"],
  ["ui-trajectory", "@deepseek-ai/dsh-client-ui-trajectory"],
  ["ui-plugin-manager", "@deepseek-ai/dsh-client-ui-plugin-manager"],
  ["session-reference", "@deepseek-ai/dsh-session-reference"],
  ["office-kit", "@deepseek-ai/dsh-office-kit", {
    outputDirectory: { __jsExpr: "dshHomePath('office-kit', 'outputs')" },
  }],
  ["workspace-controller", "@deepseek-ai/dsh-api-workspace-controller"],
  ["workspace-files", "@deepseek-ai/dsh-api-workspace-files"],
];

const featurePackages = {
  liveshare: "@deepseek-ai/dsh-experimental-liveshare",
  deepseekChatImport: "@deepseek-ai/dsh-deepseek-chat-import",
};

const dependencyTool = "@deepseek-ai/dsh-tool-workspace-dependencies";
const officeSkill = "@deepseek-ai/dsh-skill-office";
const desktopGate = "ctx.get('profileContext')?.name !== 'desktop' || !process.env.DSH_PRIMARY_RUNTIME";
const desktopPython = "ctx.get('profileContext')?.name === 'desktop' && process.env.DSH_PRIMARY_RUNTIME ? 'workspace-dependencies' : 'user'";

function isExpression(value) {
  return value !== null && typeof value === "object" && typeof value.__jsExpr === "string";
}

function disabledValue(value) {
  return isExpression(value) ? value : Boolean(value);
}

function combineDisabled(values, operator) {
  const identity = operator === "&&";
  const normalized = values.map(disabledValue);
  if (normalized.some(value => value === !identity)) return !identity;
  const expressions = normalized.filter(isExpression).map(value => value.__jsExpr);
  if (expressions.length === 0) return identity;
  return { __jsExpr: expressions.map(value => `Boolean((${value}))`).join(` ${operator} `) };
}

// Include ordinary groups, retaining their disabled conditions. Do not execute
// arbitrary user expressions while preparing a profile; the Loader owns them.
function scopedEntries(entries, parentDisabled = false) {
  return entries.flatMap(entry => {
    if (!entry || typeof entry !== "object") return [];
    const disabled = combineDisabled([parentDisabled, entry.disabled], "||");
    const row = { ...entry, disabled };
    if ((entry.group === true || entry.name === "cordis:group") && Array.isArray(entry.config)) {
      return [row, ...scopedEntries(entry.config, disabled)];
    }
    return [row];
  });
}

/**
 * Describe selected optional Host consumers, not merely installed packages.
 * enabled=true with an expression means conditionally enabled at Loader time.
 * The returned disabled expression can be reused by a dependent Host row.
 */
export function optionalNativeHostFeatures(entries) {
  const rows = scopedEntries(entries);
  return Object.fromEntries(Object.entries(featurePackages).map(([feature, name]) => {
    const consumers = rows.filter(row => row.name === name);
    const disabled = combineDisabled(consumers.map(row => row.disabled), "&&");
    return [feature, { enabled: disabled !== true, disabled }];
  }));
}

function usesWebStartup(value) {
  if (typeof value === "string") return /\bwebStartup\b/.test(value);
  if (Array.isArray(value)) return value.some(usesWebStartup);
  return value !== null && typeof value === "object"
    && Object.values(value).some(usesWebStartup);
}

// Read the official Web roster, not the Web launch surface. Keep dual-face
// entries only, so no startup, server, browser launch or preset rows leak in.
// Their configs and conditional disables stay owned by the official patch.
export function selectNativeViewerRows(entries, readManifest) {
  return scopedEntries(entries).filter(row => {
    if (typeof row.name !== "string" || !/^@deepseek-ai\/[^/]+$/.test(row.name)) return false;
    if (row.name === "@deepseek-ai/dsh-web-app" || usesWebStartup(row)) return false;
    return readManifest(row.name)?.dsh?.client?.platform === "web";
  });
}

/**
 * Build a lower-priority native Host layer from the composition without that
 * layer. Existing IDs/packages, including disabled or aliased user providers,
 * win. The caller must apply these defaults before the editable profile patch.
 *
 * available checks an installed official package/export; it never installs it.
 * viewerModule is an optional local Host module supplied by the native client.
 */
export function buildNativeHostPatches(entries, { available = () => true, viewerModule, viewerConfig, viewerRows = [], nativeUploadRow, versionedRows = [], defaults = [], composeDefaults } = {}) {
  const existing = scopedEntries(entries);
  const rows = [];
  const skipped = [];
  const addRow = row => {
    const { id, name } = row;
    const conflict = [...existing, ...rows].find(current => current.id === id || current.name === name);
    if (conflict) {
      skipped.push({ id, name, reason: "existing-entry", existingId: conflict.id });
      return;
    }
    if (name.startsWith("@deepseek-ai/") && !available(name)) {
      skipped.push({ id, name, reason: "package-unavailable" });
      return;
    }
    rows.push(structuredClone(row));
  };
  const add = (id, name, config, disabled = false) => addRow({
    id, name, ...(config ? { config } : {}), ...(disabled !== false ? { disabled } : {}),
  });
  for (const row of coreRows) add(...row);
  for (const [id, name] of versionedRows) add(id, name);
  // An override can disable an inherited row without inserting it. Use the
  // final composition for dependency selection, retaining user aliases.
  for (const row of defaults) {
    // Native hosts use the native-desktop profile. Adapt only the known
    // Desktop guard, keeping the installed source, installation root and
    // first-call behavior. Do not bypass new conditions after an SDK update.
    if (row.name === dependencyTool && row.disabled?.__jsExpr === desktopGate) {
      addRow({ ...row, disabled: { __jsExpr: "!process.env.DSH_PRIMARY_RUNTIME" } });
      continue;
    }
    if (row.name === officeSkill) continue;
    if (row.group && scopedEntries([row]).some(child =>
      existing.some(e => e.id === child.id || e.name === child.name))) continue;
    addRow(row);
  }
  const effective = defaults.length && composeDefaults ? composeDefaults(rows) : [...entries, ...rows];
  const office = defaults.find(row => row.name === officeSkill);
  if (office) {
    // Explicit user overrides, including a disabled tool, take priority.
    const tool = scopedEntries(effective).find(row => row.name === dependencyTool);
    if (office.config?.pythonEnvironment?.__jsExpr === desktopPython) {
      const pythonEnvironment = !tool || tool.disabled === true ? "user" :
        { __jsExpr: "process.env.DSH_PRIMARY_RUNTIME ? 'workspace-dependencies' : 'user'" };
      addRow({ ...office, config: { ...office.config, pythonEnvironment } });
    } else addRow(office);
  }
  const features = optionalNativeHostFeatures(effective);
  const consumers = Object.values(features).filter(feature => feature.enabled);
  for (const row of scopedEntries(effective)) {
    if (row.name === "@deepseek-ai/dsh-device-hub" && row.disabled !== true) consumers.push(row);
  }
  if (consumers.length > 0) {
    add("connection", "@deepseek-ai/dsh-client-connection", undefined,
      combineDisabled(consumers.map(feature => feature.disabled), "&&"));
  }
  if (features.liveshare.enabled) {
    add("workspace-changes", "@deepseek-ai/dsh-workspace-changes", undefined, features.liveshare.disabled);
    if (viewerModule) add("native-liveshare-viewer", viewerModule, viewerConfig, features.liveshare.disabled);
    for (const row of viewerRows) {
      const disabled = combineDisabled([features.liveshare.disabled, row.disabled], "||");
      const next = { ...row, ...(disabled !== false ? { disabled } : {}) };
      if (disabled === false) delete next.disabled;
      addRow(next);
    }
  }
  if (nativeUploadRow) {
    const provider = [...existing, ...rows].find(row => row.name === "@deepseek-ai/dsh-client-file-upload");
    const providerDisabled = provider ? disabledValue(provider.disabled) : true;
    const delegateOfficial = isExpression(providerDisabled)
      ? { __jsExpr: `!Boolean((${providerDisabled.__jsExpr}))` }
      : !providerDisabled;
    const moduleUrl = new URL(nativeUploadRow.name);
    moduleUrl.searchParams.set("delegateOfficial", isExpression(providerDisabled)
      ? `conditional:${providerDisabled.__jsExpr}` : String(delegateOfficial));
    addRow({ ...nativeUploadRow, name: moduleUrl.href, config: { delegateOfficial } });
  }
  return {
    patches: rows.length > 0 ? [{ insert: rows }] : [],
    features,
    added: rows.map(({ id, name }) => ({ id, name })),
    skipped,
  };
}
