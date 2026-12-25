// Run with Bun: bun scripts/genui-icons.mjs [upstream checkout]
// Literal vector geometry from OpenAI Apps SDK UI; see basics_icons.LICENSE.
import { resolve, join } from 'node:path';
import { writeFile } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';
const root = resolve(import.meta.dir, '..');
const source = resolve(process.argv[2] ?? join(root, '.tmp/dsh-genui'));
const curated = await import(pathToFileURL(join(source, 'src/client/icons/icon-data.ts')).href);
const full = await import(pathToFileURL(join(source, 'src/client/icons/icon-data-full.ts')).href);
const merged = Object.assign({}, ...Object.values(full).filter(v => v && typeof v === 'object'), curated.ICONS);
const icons = Object.fromEntries(Object.entries(merged).filter(([,v]) => typeof v.viewBox === 'string' && Array.isArray(v.shapes)).sort(([a],[b]) => a.localeCompare(b)));
if (Object.keys(icons).length !== 749) throw new Error(`Expected 749 official vector icons, got ${Object.keys(icons).length}`);
const destination = join(root,'internal/features/genui/basics_icons.json');
await writeFile(destination, JSON.stringify(icons) + '\n');
console.log(`Wrote ${Object.keys(icons).length} official vector icons to ${destination}`);
