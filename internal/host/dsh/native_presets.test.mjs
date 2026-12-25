import assert from 'node:assert/strict';
import { appendFileSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';
import { installedPackageDir, officialModule, resolveNativeProfile } from './native_profile.mjs';

const runtime = process.env.DSH_MYGO_RUNTIME_ROOT;
const previous = process.env.DSH_PREVIOUS;
const web = runtime && installedPackageDir(runtime, '@deepseek-ai/dsh-web-app');
const declared = web && JSON.parse(readFileSync(join(web, 'package.json'), 'utf8')).dsh.bundle.patch
  .filter(file => file.startsWith('./presets/'));
const hasChat = declared?.includes('./presets/chat.patch.yml');
const retired = '@deepseek-ai/dsh-tool-subagent-control/list-agents';

function descendants(rows) {
  return rows.flatMap(row => [row, ...(Array.isArray(row.config) ? descendants(row.config) : [])]);
}

async function fixture(t) {
  const state = mkdtempSync(join(tmpdir(), 'mygo-preset-upgrade-'));
  t.after(() => rmSync(state, { recursive: true, force: true }));
  const yaml = createRequire(officialModule(runtime, 'dsh-config-editor'))('yaml');
  const parse = value => yaml.parseDocument(value, {
    customTags: [{ tag: 'tag:yaml.org,2002:js', resolve: value => value }],
  });
  const read = async (root = runtime) => {
    const { composeEntries, loadOverlayPatches } = await import(officialModule(root, 'dsh-app-boot'));
    const launch = await resolveNativeProfile(root, state, state);
    const layers = launch.resolvedProfile.profile.layers.map(layer => layer.patches);
    layers.push(launch.resolvedProfile.profile.patches);
    for (const path of launch.patchFiles ?? []) layers.push(loadOverlayPatches('dsh-mygo', path));
    return composeEntries(layers);
  };
  await read();
  const path = join(state, 'profiles', 'native-desktop', 'cordis.patch.yml');
  return { state, path, read, yaml, parse };
}

test('native stock presets follow the installed official declarations', { skip: !runtime }, async t => {
  const f = await fixture(t);
  const entries = await f.read();
  assert.doesNotMatch(readFileSync(f.path, 'utf8'), /id: preset-/, 'fresh profiles must not copy installed presets');
  const launch = await resolveNativeProfile(runtime, f.state, f.state);
  const { loadProfileDirectory } = await import(officialModule(runtime, 'dsh-app-boot'));
  const reloaded = loadProfileDirectory('dsh-mygo', launch.resolvedProfile.profile.dir, launch.resolvedProfile.installAnchor);
  assert.ok(reloaded.layers.some(layer => layer.packageName === '@dsh-mygo/native-agent-presets'), 'official ConfigEditor reload must retain the current preset bundle');
  const originals = declared.map(file => f.parse(readFileSync(join(web, file), 'utf8')).toJS()[0].insert[0]);
  assert.deepEqual(entries.filter(row => row.name === '@deepseek-ai/dsh-agent-preset').map(row => row.id),
    originals.map(row => row.id));
  for (const original of originals) {
    const id = original.config.id;
    const current = entries.filter(row => row.id === `preset-${id}`);
    assert.equal(current.length, 1, `duplicate/missing official ${id} declaration`);
    const advertised = descendants(current[0].config.plugins);
    const official = descendants(original.config.plugins);
    assert.deepEqual(advertised.map(row => [row.id, row.name]), official.map(row => [row.id, row.name]));
    if (id === 'chat') assert.deepEqual(advertised.find(row => row.id === 'tool-registry-native').config.allow, ['web_search', 'web_fetch']);
    assert.equal(advertised.some(row => row.name === retired), false);
  }
});

test('chat follows the installed version without rewriting selected defaults or disabled overrides',
  { skip: !hasChat || !previous }, async t => {
    const f = await fixture(t);
    appendFileSync(f.path, `
- id: agent-preset-registry
  config:
    default: standard
    selectedDefault: chat
`);
    const current = entries => {
      const { selectedDefault, default: fallback } = entries.find(row => row.id === 'agent-preset-registry').config;
      return selectedDefault ?? fallback;
    };
    assert.equal(current(await f.read()), 'chat');
    const old = await f.read(previous);
    assert.equal(old.some(row => row.id === 'preset-chat'), false);
    assert.equal(current(old), 'standard');
    assert.match(readFileSync(f.path, 'utf8'), /selectedDefault: chat/);
    assert.equal(current(await f.read()), 'chat');
    appendFileSync(f.path, '\n- id: preset-chat\n  disabled: true\n');
    await f.read(previous);
    const next = await f.read();
    assert.equal(next.find(row => row.id === 'preset-chat').disabled, true);
    assert.equal(current(next), 'standard');
  });

test('a custom preset registered before a new official ID keeps its own definition and alias',
  { skip: !hasChat }, async t => {
    const f = await fixture(t);
    appendFileSync(f.path, `
- insert:
    - id: local-mode
      name: '@deepseek-ai/dsh-agent-preset'
      config:
        id: chat
        name: My chat
        plugins: []
`);
    for (const root of previous ? [previous, runtime, previous] : [runtime]) {
      const rows = (await f.read(root)).filter(row => row.config?.id === 'chat');
      assert.deepEqual(rows.map(row => [row.id, row.config.name, row.config.plugins]), [['local-mode', 'My chat', []]]);
    }
  });

test('legacy stock presets migrate retired entries without losing user changes', { skip: !runtime }, async t => {
  const f = await fixture(t);
  const source = join(installedPackageDir(runtime, '@deepseek-ai/dsh-web-app'), 'presets', 'standard.patch.yml');
  const legacy = f.parse(readFileSync(source, 'utf8'));
  const declaration = legacy.contents.items[0].get('insert').items[0];
  const plugins = declaration.get('config').get('plugins');
  const visit = rows => {
    for (const row of rows.items) {
      if (row.get('id') === 'persona') row.get('config').set('prefix', 'Keep the user persona');
      if (row.get('id') === 'tool-subagent') {
        const config = row.get('config');
        config.delete('modelSelection');
        config.delete('modelDiscovery');
        config.set('modelSelectionSettings', true);
      }
      if (f.yaml.isSeq(row.get('config'))) visit(row.get('config'));
    }
  };
  visit(plugins);
  plugins.add(legacy.createNode({ id: 'tool-subagent-list-agents', name: retired }));
  plugins.add(legacy.createNode({ id: 'user-extra-plugin', name: '@local/keep-this-plugin', config: { enabled: true } }));
  // A later explicit user override must retain precedence over the old insert.
  const override = declaration.clone();
  override.delete('name');
  override.get('config').set('name', 'User standard label');
  legacy.contents.add(override);
  legacy.contents.add(legacy.createNode({ insert: [{
    id: 'preset-user-custom', name: '@deepseek-ai/dsh-agent-preset',
    config: { id: 'user-custom', name: 'Custom preset', plugins: [] },
  }] }));
  const untouched = '\n# preserve unrelated user settings\n- id: native-test-expression\n  config:\n    token: !!js process.env.MYGO_TEST_SECRET\n';
  const profile = f.parse(readFileSync(f.path, 'utf8'));
  for (const patch of profile.contents.items) {
    if (!f.yaml.isMap(patch) || !f.yaml.isSeq(patch.get('insert'))) continue;
    const rows = patch.get('insert');
    rows.items = rows.items.filter(row => !f.yaml.isMap(row) || row.get('id') !== 'preset-standard');
  }
  const original = String(profile) + '\n' + String(legacy) + untouched;
  writeFileSync(f.path, original);
  const migrated = await f.read();
  const current = migrated.filter(row => row.id === 'preset-standard');
  assert.equal(current.length, 1, 'migration must not insert a second stock declaration');
  assert.equal(current[0].config.name, 'User standard label');
  const rows = descendants(current[0].config.plugins);
  assert.equal(rows.some(row => row.name === retired), false, 'removed export still reaches the preset loader');
  const subagent = rows.find(row => row.id === 'tool-subagent');
  assert.equal(subagent.config.modelSelection, true, 'legacy child model selection was lost');
  assert.equal(Object.hasOwn(subagent.config, 'modelSelectionSettings'), false);
  assert.equal(rows.find(row => row.id === 'persona').config.prefix, 'Keep the user persona');
  assert.equal(rows.find(row => row.id === 'user-extra-plugin').config.enabled, true);
  assert.equal(migrated.find(row => row.id === 'preset-user-custom').config.name, 'Custom preset');
  const saved = readFileSync(f.path, 'utf8');
  assert.equal(readFileSync(f.path + '.preset-migration.bak', 'utf8'), original, 'migration must retain the original user profile');
  assert.match(saved, /# preserve unrelated user settings/);
  assert.match(saved, /!!js process\.env\.MYGO_TEST_SECRET/);
  await f.read();
  assert.equal(readFileSync(f.path, 'utf8'), saved, 'profile migration is not idempotent');
});
