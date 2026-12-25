// Behaviour test for the promo export gate: an edited source must fail the
// check until the artefact is regenerated and recorded again.
import assert from 'node:assert/strict'
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { buildManifest, checkManifest } from './lib/promo-exports.mjs'

const workspace = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const tempBase = path.join(workspace, '.temp')
await mkdir(tempBase, { recursive: true })
const fixture = await mkdtemp(path.join(tempBase, 'promo-exports-'))
const resolved = path.resolve(fixture)
assert.ok(resolved.startsWith(path.resolve(tempBase) + path.sep), 'Fixture must stay inside .temp.')

const entries = [{ output: 'out.png', sources: ['copy.html'], regenerate: 'test-fixture' }]
const write = (name, body) => writeFile(path.join(fixture, name), body, 'utf8')
const check = async (recorded) => checkManifest(fixture, recorded, entries)

try {
  await write('copy.html', '会话、轨迹属于 DSH。')
  await write('out.png', 'rendered-1')
  const recorded = await buildManifest(fixture, entries)

  assert.deepEqual(await check(recorded), [], 'An untouched export must pass.')

  await write('copy.html', '会话、轨迹、终端属于 DSH。')
  const stale = await check(recorded)
  assert.equal(stale.length, 1, 'Editing the source must fail the gate.')
  assert.match(stale[0], /copy\.html changed since the last export/)

  await write('out.png', 'rendered-2')
  const recordedAgain = await buildManifest(fixture, entries)
  assert.deepEqual(await check(recordedAgain), [], 'Re-recording after an export must pass.')
  assert.notEqual(recordedAgain.exports['out.png'].sources['copy.html'], recorded.exports['out.png'].sources['copy.html'],
    'Re-recording must pick up the edited source hash.')

  await rm(path.join(fixture, 'out.png'))
  const missing = await check(recordedAgain)
  assert.equal(missing.length, 1, 'A deleted artefact must fail the gate.')
  assert.match(missing[0], /artefact is missing/)

  console.log('GREEN promo export gate tests: stale source, refreshed export and missing artefact all behave.')
} finally {
  await rm(resolved, { recursive: true, force: true })
}
