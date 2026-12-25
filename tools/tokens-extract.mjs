// Generate the official design-token table from ui-theme's CSS.
// Usage: node tools/tokens-extract.mjs [--check]
import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const stylesDir = join(root, '.research/upstream/dsh-full/packages/client/ui-theme/src/styles');
const cssPath = join(stylesDir, 'design-platform.css');
const target = join(root, 'internal/plugins/shared/primitives/tokens_generated.go');
const source = readFileSync(cssPath, 'utf8').replace(/\r\n/g, '\n');
const otherCSS = readdirSync(stylesDir)
  .filter((name) => name.endsWith('.css') && name !== 'design-platform.css')
  .map((name) => readFileSync(join(stylesDir, name), 'utf8').replace(/\r\n/g, '\n'));

function blocks(selector) {
  const out = [];
  const pattern = new RegExp('(?:^|\\n)' + selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\s*\\{', 'g');
  for (const match of source.matchAll(pattern)) {
    const open = source.indexOf('{', match.index);
    let depth = 0;
    for (let i = open; i < source.length; i++) {
      if (source[i] === '{') depth++;
      if (source[i] === '}') { depth--; if (depth === 0) { out.push(source.slice(open + 1, i)); break; } }
    }
  }
  if (out.length === 0) throw new Error('missing block ' + selector);
  return out;
}

const declarations = (text) => {
  const out = new Map();
  for (const match of text.matchAll(/(--dsw-[a-z0-9-]+)\s*:\s*([^;]+);/g)) {
    out.set(match[1], match[2].trim());
  }
  return out;
};

const light = new Map();
for (const css of otherCSS) {
  for (const [name, value] of declarations(css)) light.set(name, value);
}
for (const text of blocks('body')) {
  for (const [name, value] of declarations(text)) light.set(name, value);
}
const dark = new Map(light);
for (const text of blocks('body[data-ds-dark-theme]')) {
  for (const [name, value] of declarations(text)) dark.set(name, value);
}
// Conditional surfaces (glass/tint variants) live in their own selector blocks;
// keep every declared name even when it does not belong to the two base themes.
for (const [name, value] of declarations(source)) {
  if (!light.has(name)) { light.set(name, value); dark.set(name, value); }
}

const resolveValue = (value, table, seen = new Set()) => {
  const varMatch = value.match(/^var\((--[a-z0-9-]+)\)$/);
  if (!varMatch) return value;
  const name = varMatch[1];
  if (seen.has(name)) return value;
  const next = table.get(name);
  if (next === undefined) return value;
  return resolveValue(next, table, new Set([...seen, name]));
};

const resolved = (table) => {
  const out = new Map();
  for (const [name, value] of table) out.set(name, resolveValue(value, table));
  return out;
};
const lightResolved = resolved(light);
const darkResolved = resolved(dark);
const names = [...new Set([...lightResolved.keys(), ...darkResolved.keys()])].sort();

const goString = (text) => JSON.stringify(text).replace(/\u007f/g, '\\x7f');
const entries = (items) => {
  const width = Math.max(...items.map(([name]) => goString(name).length));
  return items.map(([name, value]) => {
    const key = goString(name);
    return '\t' + key + ':' + ' '.repeat(width - key.length + 1) + goString(value) + ',';
  }).join('\n');
};
const body = [
  'package primitives',
  '',
  '// BEGIN GENERATED DESIGN TOKENS',
  '// DesignTokenNames lists every --dsw-* token declared by ui-theme, light first;',
  '// LightDesignTokens and DarkDesignTokens are their resolved values for the two',
  '// official appearances. Regenerate with tools/tokens-extract.mjs.',
  'var DesignTokenNames = []string{',
  names.map((name) => '\t' + goString(name) + ',').join('\n'),
  '}',
  '',
  'var LightDesignTokens = map[string]string{',
  entries([...lightResolved.entries()].sort()),
  '}',
  '',
  'var DarkDesignTokens = map[string]string{',
  entries([...darkResolved.entries()].sort()),
  '}',
  '',
  '// END GENERATED DESIGN TOKENS',
  '',
].join('\n');
const check = process.argv.includes('--check');
if (check) {
  const current = readFileSync(target, 'utf8').replace(/\r\n/g, '\n');
  if (current !== body) throw new Error('tokens_generated.go is out of date');
} else {
  writeFileSync(target, body);
}
console.log(JSON.stringify({ names: names.length, light: lightResolved.size, dark: darkResolved.size }, null, 1));
