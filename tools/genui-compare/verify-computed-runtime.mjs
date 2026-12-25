import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { gunzipSync } from 'node:zlib';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const base = path.join(root, 'internal/features/genui');
const vendor = path.join(base, 'vendor/computed');
const read = name => fs.readFileSync(path.join(vendor, name), 'utf8');
const before = {
  intl: Object.getOwnPropertyDescriptors(Intl),
  number: Object.getOwnPropertyDescriptors(Number.prototype),
  api: Object.getOwnPropertyDescriptor(globalThis, '__nativeComputed'),
};
const started = performance.now();
const factory = Function('source', fs.readFileSync(path.join(base, 'computed_runtime_browser.js'), 'utf8'));
const runtime = factory(read('runtime.js'));
const initializedMs = performance.now() - started;
const names = JSON.parse(read('locales.json'));
const loaded = new Set();
function locale(kind, name) {
  const key = `${kind}-${name}`;
  if (loaded.has(key)) return;
  runtime.loadLocale(gunzipSync(fs.readFileSync(path.join(vendor, `locale-data/${key}.js.gz`))).toString('utf8'));
  loaded.add(key);
}
locale('number', 'en');
locale('plural', 'en');
const reference = JSON.parse(read('intl-reference.json'));
for (const [index, row] of reference.cases.entries()) {
  const [number, plural] = JSON.parse(runtime.api.localeNames(row.format.locale ?? '', JSON.stringify(names.Number ?? names.number), JSON.stringify(names.Plural ?? names.plural)));
  locale('number', number);
  locale('plural', plural);
  const spec = { computed: [{ id: 'value', expr: String(row.value), format: row.format }], items: [] };
  const result = JSON.parse(runtime.api.evaluate(JSON.stringify(spec), '{}'));
  assert.equal(result.formatted.value, row.expected, `${index}: ${JSON.stringify(row.format)} errors=${JSON.stringify(result.errors)}`);
}
const spec = {
  computed: [{ id: 'total', expr: 'price*qty', format: { locale: 'de-DE', style: 'currency', currency: 'EUR' } }],
  items: [{ type: 'input', id: 'price', inputType: 'number', value: '12' }, { type: 'input', id: 'qty', inputType: 'number', value: '3' }, { type: 'button', id: '{{total}}', label: 'CHECK {{total}}' }],
};
const first = JSON.parse(runtime.api.evaluate(JSON.stringify(spec), '{}'));
assert.equal(first.values.total, 36);
assert.equal(first.formatted.total, '36,00\u00a0€');
const updated = JSON.parse(runtime.api.evaluate(JSON.stringify(spec), '{"price":"20","qty":"4"}'));
assert.equal(updated.values.total, 80);
assert.equal(updated.formatted.total, '80,00\u00a0€');
const resolved = JSON.parse(runtime.api.resolve(JSON.stringify(spec), JSON.stringify(updated)));
assert.equal(resolved.spec.items[2].label, 'CHECK 80,00\u00a0€');
assert.equal(resolved.spec.items[2].id, '{{total}}');
for (const value of ['', ' ', '2', '1.2e3']) assert.equal(runtime.api.validDecimal(value), true, value);
for (const value of ['NaN', 'Infinity', '1x']) assert.equal(runtime.api.validDecimal(value), false, value);
assert.deepEqual(Object.getOwnPropertyDescriptors(Intl), before.intl, 'host Intl descriptors changed');
assert.deepEqual(Object.getOwnPropertyDescriptors(Number.prototype), before.number, 'host Number.prototype changed');
assert.deepEqual(Object.getOwnPropertyDescriptor(globalThis, '__nativeComputed'), before.api, 'private API leaked to host');
console.log(JSON.stringify({ pass: true, cases: reference.cases.length, oracle: { node: reference.node, icu: reference.icu }, initializedMs, totalMs: performance.now() - started, loadedLocales: loaded.size, hostGlobalsUnchanged: true }, null, 2));
