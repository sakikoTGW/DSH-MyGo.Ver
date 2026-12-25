// Record the hashes of every promo artefact and the sources it came from.
// Run after scripts/export-promo-assets.ps1; never hand-edit promo/exports.json.
import { writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { MANIFEST_FILE, buildManifest } from './lib/promo-exports.mjs'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const manifest = await buildManifest(root)
const target = path.join(root, MANIFEST_FILE)
await writeFile(target, JSON.stringify(manifest, null, 2) + '\n', 'utf8')
const count = Object.keys(manifest.exports).length
console.log(`RECORDED ${MANIFEST_FILE}: ${count} artefacts.`)
