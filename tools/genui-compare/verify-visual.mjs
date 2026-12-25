import { chromium } from '../../.tmp/genui-test/node_modules/playwright-core/index.mjs'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import path from 'node:path'
import crypto from 'node:crypto'

const output = path.resolve('.tmp/genui-visual-proof')
await fs.mkdir(output, { recursive: true })
const browser = await chromium.launch({ executablePath: 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe', headless: true, args: ['--enable-webgl', '--ignore-gpu-blocklist', '--enable-unsafe-swiftshader'] })
const page = await browser.newPage({ viewport: { width: 1440, height: 1100 }, deviceScaleFactor: 1 })
const errors = [], warnings = [], evidence = []
page.on('pageerror', error => errors.push(error.message))
page.on('console', event => { if (event.type() === 'warning') warnings.push(event.text()); else if (event.type() === 'error') errors.push(event.text()) })
const spec = { items: [
  { type: 'visual', title: 'Independent growing prototype', html: `<button id="grow">Grow</button><output id="count">0</output><div id="body" style="height:24px;background:#3973d8"></div><output id="boundary"></output><script>let n=0;grow.onclick=()=>{count.textContent=String(++n);body.style.height='340px'};try{void parent.document.body;boundary.textContent='open'}catch{boundary.textContent='blocked'}</script>` },
  { type: 'visual', title: 'Independent counter and error', html: `<button id="increment">Increment</button><output id="count">0</output><button id="fail">Report error</button><script>increment.onclick=()=>count.textContent=String(+count.textContent+1);fail.onclick=()=>{throw new Error('visual-proof-error')}</script>` },
] }
let failure
try {
  await page.goto('http://127.0.0.1:3093/components.html', { waitUntil: 'load' })
  await page.waitForFunction(() => window.genuiNative, null, { timeout: 120000 })
  await page.evaluate(spec => {
    const host = document.createElement('div')
    host.id = 'visual-proof'; host.style.cssText = 'position:fixed;left:0;top:0;width:650px;height:1050px;z-index:100;background:white;overflow:hidden'
    document.body.append(host)
    const result = window.genuiNative.mount(host.id, JSON.stringify(spec))
    if (result !== 'mounted') throw Error(result)
  }, spec)
  const frames = page.locator('#visual-proof > iframe')
  await page.waitForFunction(() => { const frames = [...document.querySelectorAll('#visual-proof > iframe')]; return frames.length === 2 && frames.every(frame => frame.dataset.ready === 'true') }, null, { timeout: 30000 })
  const first = page.frameLocator('#visual-proof > iframe').nth(0).frameLocator('iframe')
  const second = page.frameLocator('#visual-proof > iframe').nth(1).frameLocator('iframe')
  assert.equal(await first.locator('#boundary').textContent(), 'blocked', 'prototype cannot read its policy parent')
  const initial = await frames.nth(0).boundingBox()
  await first.locator('#grow').click()
  await page.waitForFunction(height => document.querySelector('#visual-proof > iframe').getBoundingClientRect().height > height + 250, initial.height)
  const grown = await frames.nth(0).boundingBox()
  await second.locator('#increment').click(); await second.locator('#increment').click()
  assert.equal(await first.locator('#count').textContent(), '1')
  assert.equal(await second.locator('#count').textContent(), '2')
  evidence.push({ case: 'two independent real sandboxes and content resize', initialHeight: initial.height, grownHeight: grown.height, counters: [1, 2], parentRead: 'blocked' })
  await page.evaluate(() => window.postMessage({ bridge: 'dsh-genui:visual', type: 'state', value: { ready: true, height: 4096, error: 'spoofed' } }, '*'))
  await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
  assert.equal((await frames.nth(0).boundingBox()).height, grown.height, 'host ignores a forged message from the wrong source')
  const canvas = page.locator('#visual-proof canvas')
  const before = crypto.createHash('sha256').update(await canvas.screenshot()).digest('hex')
  await second.locator('#fail').click()
  await page.waitForFunction(() => [...document.querySelectorAll('#visual-proof > iframe')].some(frame => frame.dataset.error === 'Uncaught Error: visual-proof-error'))
  await page.waitForFunction(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve(true)))))
  const after = crypto.createHash('sha256').update(await canvas.screenshot()).digest('hex')
  assert.notEqual(before, after, 'reported prototype error must also be rendered by the native canvas')
  evidence.push({ case: 'bounded error relay updates the actual native canvas', error: 'visual-proof-error', before, after })
  await page.locator('#visual-proof').screenshot({ path: path.join(output, 'independent-resize-error.png') })
  await page.evaluate(spec => {
    const result = window.genuiNative.mount('visual-proof', JSON.stringify({ items: spec.items.slice(0, 1) }))
    if (result !== 'mounted') throw Error(result)
  }, spec)
  await page.waitForFunction(() => document.querySelectorAll('#visual-proof > iframe').length === 1)
  assert.equal(await first.locator('#count').textContent(), '1', 'unchanged prototype retains its script state')
  await page.evaluate(() => window.genuiNative.unmount('visual-proof'))
  await page.waitForFunction(() => document.querySelectorAll('#visual-proof > iframe,#visual-proof canvas').length === 0)
  evidence.push({ case: 'removed node and unmount clean up their own frames', remainingFrames: 0, remainingCanvases: 0 })
  assert.equal(errors.filter(error => !error.includes('visual-proof-error')).length, 0, JSON.stringify(errors))
  assert.equal(warnings.length, 0, JSON.stringify(warnings))
} catch (error) {
  failure = error.stack || String(error)
  await page.screenshot({ path: path.join(output, 'failure.png') }).catch(() => {})
} finally {
  await fs.writeFile(path.join(output, 'results.json'), JSON.stringify({ evidence, failure, errors, warnings }, null, 2))
  await browser.close()
}
console.log(JSON.stringify({ passed: !failure, evidence, failure, output }, null, 2))
if (failure) process.exit(1)
