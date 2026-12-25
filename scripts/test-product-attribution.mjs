import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const workspace = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const checker = path.join(workspace, 'scripts', 'check-product-attribution.mjs')
const tempBase = path.join(workspace, '.temp')
await mkdir(tempBase, { recursive: true })
const fixture = await mkdtemp(path.join(tempBase, 'product-attribution-'))
const resolvedFixture = path.resolve(fixture)
assert.ok(resolvedFixture.startsWith(path.resolve(tempBase) + path.sep), 'Fixture cleanup must remain inside .temp.')
const write = async (relative, content) => {
  const target = path.join(fixture, relative)
  await mkdir(path.dirname(target), { recursive: true })
  await writeFile(target, content, 'utf8')
}
// Expected redis printed by a negative fixture are normal output: keep them on
// stdout so a passing test never writes to stderr, where ops\check-green.ps1
// (ErrorActionPreference=Stop) would abort the run.
const run = () => {
  const result = spawnSync(process.execPath, [checker, '--root', fixture], { encoding: 'utf8' })
  const label = result.status === 0 ? 'pass' : `exit ${result.status}`
  const output = `${result.stdout ?? ''}${result.stderr ?? ''}`
  for (const line of output.split('\n').filter(Boolean)) console.log(`  [${label}] ${line}`)
  return result
}

try {
  await write('promo/plan.md', 'fixture')
  await write('promo/site/index.html', '<p>fixture</p>')
  await write('promo/overview/_build/build.mjs', '// fixture')
  const source = 'promo/overview/_build/source.html'
  const missing = run()
  assert.equal(missing.status, 1, 'The overview template is required even if the builder exists.')
  assert.match(missing.stderr, /promo\/overview\/_build\/source\.html:1 \[required-source\]/)

  const wrong = '<p>会话、轨迹、终端、文件、子智能体，收进一个窗口。</p>'
  await write(source, wrong)
  const singleWindow = run()
  assert.equal(singleWindow.status, 1, 'The actual one-window attribution error must fail the CLI audit.')

  await write('promo/duo/_build/source.html', wrong) // Only the legacy snapshot is excluded.
  await write(source, '<p>会话、轨迹、终端、文件、子智能体属于 DSH。Go + MyGo 重做 Windows 桌面界面并接入 DSH 运行时。</p>')
  const accurateAttribution = run()
  assert.equal(accurateAttribution.status, 0, 'Accurate attribution of the same capabilities must pass.')

  await write('promo/new-campaign.md', '以前团队协作要开三个终端，现在一个窗口就够了。')
  const inventedPainInNewFile = run()
  assert.equal(inventedPainInNewFile.status, 1, 'New promotional files must be included in the audit.')

  await write('promo/new-campaign.md', 'DSH 的子智能体支持并行任务；MyGo 展示成员状态，并实现 Windows 托盘集成。')
  const correctTeamClaim = run()
  assert.equal(correctTeamClaim.status, 0, 'An existing DSH workflow plus a real MyGo integration must pass.')

  await write('promo/new-campaign.html', '<p>DSH 运行既有任务</p>\n<div>会话、轨迹、终端、文件、子智能体，<strong>收进一个窗口</strong></div>')
  const splitMarkup = run()
  assert.equal(splitMarkup.status, 1, 'Text split over lines and nested HTML tags must still be audited.')
  console.log('GREEN product attribution integration tests: 6 CLI runs passed (4 expected blocks, 2 allowed, including overview template and multiline HTML).')
} finally {
  await rm(resolvedFixture, { recursive: true, force: true })
}
