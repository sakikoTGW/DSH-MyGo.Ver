// Rebuild the DOM-free official layout bundle from the checked-in source.
// Tooling dependency: esbuild (the official checkout already installs it).
import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'
import { readFile, writeFile } from 'node:fs/promises'
import { createHash } from 'node:crypto'
import path from 'node:path'
const root = fileURLToPath(new URL('../../', import.meta.url))
const require = createRequire(import.meta.url)
let esbuild
try { esbuild = require('esbuild') } catch { esbuild = require(path.join(root, '.tmp/dsh-genui/node_modules/esbuild')) }
const sources = ['blocks/diagram/layout.ts', 'blocks/diagram/geometry.ts', 'genui-runtime/limits.ts']
const hashes = {}
for (const name of sources) hashes[name] = createHash('sha256').update(await readFile(path.join(root, 'internal/features/genui/vendor/diagram', name))).digest('hex')
const license = await readFile(path.join(root, 'internal/features/genui/vendor/LICENSE-dsh-genui-diagram.txt'), 'utf8')
await esbuild.build({ entryPoints: [path.join(root, 'tools/genui-diagram/entry.ts')], outfile: path.join(root, 'internal/features/genui/vendor/diagram-layout.js'), bundle: true, platform: 'neutral', format: 'iife', globalName: 'MyGoOfficialDiagram', target: 'es2020', legalComments: 'none', banner: { js: `/*!\n${license}\nOfficial source SHA-256: ${JSON.stringify(hashes)}\n*/` } })
await writeFile(path.join(root, 'internal/features/genui/vendor/diagram/source-sha256.json'), JSON.stringify(hashes, null, 2) + '\n')
console.log(JSON.stringify({ officialSources: hashes, bundle: 'internal/features/genui/vendor/diagram-layout.js' }))
