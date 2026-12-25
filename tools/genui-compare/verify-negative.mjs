import { spawnSync } from 'node:child_process'
import fs from 'node:fs/promises'
import assert from 'node:assert/strict'
const controls = [
  ['partial', /all65 static rows must exist/],
  ['screenshot', /must be a live MyGo canvas/],
  ['blank', /canvas is blank/],
]
for (const [mode, expected] of controls) {
  const result = spawnSync(process.execPath, ['tools/genui-compare/verify-browser.mjs'], { stdio: 'inherit', env: { ...process.env, GENUI_NEGATIVE: mode } })
  assert.equal(result.status, 1, `${mode}: real browser guard must reject the regression`)
  const proof = JSON.parse(await fs.readFile(`.tmp/genui-browser-negative-${mode}/results.json`, 'utf8'))
  assert.ok(proof.failures.some(failure => expected.test(failure.error)), `${mode}: failed for an unrelated reason`)
  console.log(`PASS negative control: ${mode}`)
}
console.log('All three real prior regressions are rejected: partial18, screenshot substitute, blank canvas.')
