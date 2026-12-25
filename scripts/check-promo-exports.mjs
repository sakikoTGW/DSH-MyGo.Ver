// Fail when a promo image or the promo long page is older than the copy it shows.
import { readFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { MANIFEST_FILE, checkManifest } from './lib/promo-exports.mjs'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
let recorded
try {
  recorded = JSON.parse(await readFile(path.join(root, MANIFEST_FILE), 'utf8'))
} catch {
  console.error(`RED promo exports: ${MANIFEST_FILE} is missing. Run ops\\export-promo.cmd, then node scripts/record-promo-exports.mjs.`)
  process.exit(1)
}

const problems = await checkManifest(root, recorded)
if (problems.length) {
  console.error('RED promo exports: the generated artefacts no longer match their sources.')
  for (const problem of problems) console.error(`  ${problem}`)
  console.error(`Regenerate them, then record: ops\\export-promo.cmd && node scripts/record-promo-exports.mjs`)
  process.exit(1)
}

console.log(`GREEN promo exports: ${Object.keys(recorded.exports).length} artefacts match the sources they were generated from.`)
