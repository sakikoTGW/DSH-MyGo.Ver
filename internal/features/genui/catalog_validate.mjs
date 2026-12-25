// Run from any directory with Node.js >= 22.7:
// node --experimental-transform-types internal/features/genui/catalog_validate.mjs
// The optional source argument is the upstream src/client directory. This
// script uses the actual upstream union, schema and guard, not a copied list.
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const sourceRoot = path.resolve(process.argv[2] ?? path.join(here, '../../../.tmp/dsh-genui/src/client'))
const catalogPath = path.join(here, 'catalog.json')
if (!fs.existsSync(path.join(sourceRoot, 'spec.ts'))) {
  console.error(`Official source not found: ${sourceRoot}`)
  process.exit(2)
}
const [{ validateCanonicalGenuiSpec, repairGenuiSpec }, { diagnoseUnknownGenuiFields }, { GENUI_NATIVE_TYPES }] = await Promise.all([
  import(pathToFileURL(path.join(sourceRoot, 'guard.ts')).href),
  import(pathToFileURL(path.join(sourceRoot, 'genui-runtime/diagnostics.ts')).href),
  import(pathToFileURL(path.join(sourceRoot, 'genui-runtime/schema.ts')).href),
])
const entries = JSON.parse(fs.readFileSync(catalogPath, 'utf8'))
const source = fs.readFileSync(path.join(sourceRoot, 'spec.ts'), 'utf8')
const start = source.indexOf('export type GenuiNode =')
if (start < 0) throw new Error('Official spec.ts no longer declares GenuiNode')
const unionEnd = source.indexOf('export ', start + 'export type GenuiNode ='.length)
if (unionEnd < 0) throw new Error('Cannot locate end of the official GenuiNode union')
const union = source.slice(start, unionEnd)
const interfaceNames = [...new Set(union.match(/\bGenui[A-Z][A-Za-z0-9]*\b/g))]
  .filter(name => name !== 'GenuiNode' && name !== 'GenuiLayoutHints')
const official = new Set(interfaceNames.map(name => {
  const match = source.match(new RegExp(`export interface ${name}\\s*\\{[\\s\\S]*?\\btype:\\s*'([^']+)'`))
  if (!match) throw new Error(`Cannot resolve official discriminator for ${name}`)
  return match[1]
}))
const actual = new Set(entries.map(entry => entry.type))
const missing = [...official].filter(type => !actual.has(type)).sort()
const extra = [...actual].filter(type => !official.has(type)).sort()
const schemaMissing = [...official].filter(type => !GENUI_NATIVE_TYPES.has(type)).sort()
const schemaExtra = [...GENUI_NATIVE_TYPES].filter(type => !official.has(type)).sort()
const problems = []
if (entries.length !== 65 || actual.size !== 65 || official.size !== 65 || missing.length || extra.length || schemaMissing.length || schemaExtra.length) {
  problems.push({ kind: 'type-coverage', catalog: entries.length, distinctCatalog: actual.size, officialUnion: official.size, missing, extra, schemaMissing, schemaExtra })
}
for (const entry of entries) {
  const result = validateCanonicalGenuiSpec(entry.spec)
  const warnings = diagnoseUnknownGenuiFields(entry.spec)
  if (!result.ok || warnings.length || repairGenuiSpec(entry.spec) === null) {
    problems.push({ type: entry.type, errors: result.errors, warnings })
  }
}
// These are actual malformed-example patterns this catalog must prevent.
// An unknown field counts as failure even if upstream repair would ignore it.
const negativeControls = [
  { items: [{ type: 'steps', items: [{ title: 'wrong field' }] }] },
  { items: [{ type: 'diff', items: [{ path: 'a.go', oldText: 'a', newText: 'b' }] }] },
  { items: [{ type: 'scene3d', objects: [{ shape: 'cube' }] }] },
  { items: [{ type: 'map', locations: [{ id: 'a', label: 'a', coordinates: [121, 31] }], height: 160 }] },
  { items: [{ type: 'submit', label: 'send', groups: ['missing'], action: 'send' }] },
  { items: [{ type: 'visual', html: '<button>ok</button>', javascript: 'ignored' }] },
]
for (const [index, spec] of negativeControls.entries()) {
  if (validateCanonicalGenuiSpec(spec).ok && diagnoseUnknownGenuiFields(spec).length === 0) {
    problems.push({ kind: 'negative-control-accepted', index })
  }
}
for (const problem of problems) console.error(JSON.stringify(problem))
console.log(JSON.stringify({ catalog: entries.length, officialUnion: official.size, runtimeNativeTypes: GENUI_NATIVE_TYPES.size, missing, extra, negativeControls: negativeControls.length, failed: problems.length }))
if (problems.length) process.exitCode = 1
