// Behaviour test for the promo export gate: an edited source must fail the
// check until the artefact is regenerated and recorded again.
import assert from 'node:assert/strict'
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXPORTS, buildManifest, checkManifest } from './lib/promo-exports.mjs'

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

  const overview = EXPORTS.find(entry => entry.output === 'promo/overview/index.html')
  assert.ok(overview, 'The generated overview must be in the export gate.')
  for (const name of [overview.output, ...overview.sources]) {
    await mkdir(path.dirname(path.join(fixture, name)), { recursive: true })
    await write(name, 'original')
  }
  const page = await buildManifest(fixture, [overview])
  assert.deepEqual(await checkManifest(fixture, page, [overview]), [])
  for (const source of ['promo/overview/_build/source.html', 'updates/assets/2026-12-25-release/shelf.png']) {
    await write(source, 'changed')
    const failures = await checkManifest(fixture, page, [overview])
    assert.equal(failures.length, 1)
    assert.ok(failures[0].includes(source), 'Changed overview copy and screenshots must invalidate the export.')
    await write(source, 'original')
  }

  console.log('GREEN promo export gate tests: stale source, refreshed export, missing artefact and overview images all behave.')
} finally {
  await rm(resolved, { recursive: true, force: true })
}
