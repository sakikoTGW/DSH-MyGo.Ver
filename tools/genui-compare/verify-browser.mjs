import { chromium } from '../../.tmp/genui-test/node_modules/playwright-core/index.mjs'
import fs from 'node:fs/promises'
import path from 'node:path'
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { installNativeEngineProbe, waitForNativeEngineCompletion } from './native-engine-proof.mjs'
const sha256 = bytes => createHash('sha256').update(bytes).digest('hex')
const readAsset = async name => {
  const localPath = path.resolve('.tmp/genui-catalog', name)
  const local = await fs.readFile(localPath)
  const response = await fetch(`http://127.0.0.1:3093/${name}`)
  assert.ok(response.ok, `${name}: served artifact HTTP ${response.status}`)
  const served = Buffer.from(await response.arrayBuffer())
  assert.equal(sha256(served), sha256(local), `${name}: served artifact differs from the candidate on disk`)
  return { sha256: sha256(local), bytes: local.length }
}
const sourceFiles = [
  ...(await fs.readdir('internal/features/genui')).filter(name => name.endsWith('.go') && !name.endsWith('_test.go')).map(name => `internal/features/genui/${name}`),
  'internal/features/genui/catalog.json', 'cmd/genui-browser/main_js.go',
].sort()
const sourceHash = createHash('sha256')
const wasmModified = (await fs.stat('.tmp/genui-catalog/native.wasm')).mtimeMs
for (const file of sourceFiles) {
  assert.ok((await fs.stat(file)).mtimeMs <= wasmModified, `${file}: source is newer than native.wasm; rebuild the candidate before acceptance`)
  sourceHash.update(file).update('\0').update(await fs.readFile(file)).update('\0')
}
const artifacts = {
  nativeWasm: await readAsset('native.wasm'),
  catalog: await readAsset('catalog.json'),
  officialBundle: await readAsset('reference.js'),
  rendererSource: { sha256: sourceHash.digest('hex'), files: sourceFiles.length },
  verifier: { sha256: sha256(await fs.readFile(new URL(import.meta.url))) },
}
const startedAt = new Date().toISOString()
const negative = process.env.GENUI_NEGATIVE || ''
assert.ok(['', 'partial', 'screenshot', 'blank'].includes(negative), 'unknown negative control')
const output = path.resolve(negative ? `.tmp/genui-browser-negative-${negative}` : (process.env.GENUI_PROOF_DIR || '.tmp/genui-browser-proof'))
await fs.mkdir(output, { recursive: true })
const browser = await chromium.launch({ executablePath: 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe', headless: true, args: ['--enable-webgl', '--ignore-gpu-blocklist', '--enable-unsafe-swiftshader'] })
const page = await browser.newPage({ viewport: { width: 1440, height: 1000 }, deviceScaleFactor: 1 })
const errors = [], warnings = [], failures = [], rows = [], mediaCancellations = [], decodedMedia = new Map()
let echartLegend = null
page.on('pageerror', error => errors.push(error.stack || error.message))
page.on('console', message => { if (message.type() === 'error') errors.push(message.text()); else if (message.type() === 'warning') warnings.push(message.text()) })
page.on('requestfailed', request => {
  const reason = request.failure()?.errorText
  if (request.resourceType() === 'media' && reason === 'net::ERR_ABORTED') mediaCancellations.push({ url: request.url(), range: request.headers().range, reason })
  else errors.push(`${request.method()} ${request.url()}: ${reason}`)
})
try {
  await installNativeEngineProbe(page)
  await page.goto('http://127.0.0.1:3093/components.html', { waitUntil: 'load' })
  await page.waitForFunction(() => window.genuiNative && window.genuiReference, null, { timeout: 120000 })
  const catalog = await page.evaluate(() => fetch('catalog.json').then(response => { if (!response.ok) throw Error(`catalog HTTP ${response.status}`); return response.json() }))
  const entries = new Map(catalog.map(entry => [entry.type, entry]))
  assert.equal(entries.size, 65, 'all65 catalog data oracles must exist')
  if (negative === 'partial') await page.locator('.component-row').evaluateAll(elements => elements.slice(18).forEach(element => element.remove()))
  const types = await page.locator('.component-row').evaluateAll(elements => elements.map(element => element.dataset.type))
  assert.equal(types.length, 65, 'all65 static rows must exist')
  assert.equal(new Set(types).size, 65)
  await page.screenshot({ path: path.join(output, 'overview.png') })
  for (const type of types) {
    try {
      await page.locator('#search').fill(type)
      await page.evaluate(type => window.genuiCompare.mountType(type), type)
      const native = page.locator(`#native-${type}`), official = page.locator(`#official-${type}`)
      await page.waitForFunction(type => document.getElementById(`native-${type}`).dataset.ready === 'true' && document.getElementById(`official-${type}`).dataset.ready === 'true', type, { timeout: 30000 })
      await official.locator(':scope > *').first().waitFor({ state: 'visible' })
      if (type === 'mermaid') await official.locator('[data-genui-mermaid] svg').waitFor({ state: 'visible', timeout: 60000 })
      if (type === 'scene3d' || type === 'echart') await official.locator('canvas,svg').first().waitFor({ state: 'visible', timeout: 60000 })
      const mediaEvidence = await official.evaluate(async host => {
        await Promise.all([...host.querySelectorAll('img')].map(image => image.decode()))
        const mediaElements = [...host.querySelectorAll('audio,video')]
        await Promise.all(mediaElements.map(media => new Promise((resolve, reject) => {
          if (media.readyState >= 4) return resolve()
          media.addEventListener('canplaythrough', resolve, { once: true })
          media.addEventListener('error', () => reject(new Error(media.error?.message || 'media decode failed')), { once: true })
          media.preload = 'auto'
        })))
        return mediaElements.map(media => ({ url: media.currentSrc, ready: media.readyState, duration: media.duration, bufferedEnd: media.buffered.length ? media.buffered.end(media.buffered.length - 1) : 0, error: media.error?.message || null }))
      })
      for (const evidence of mediaEvidence) decodedMedia.set(evidence.url, evidence)
      if (negative === 'screenshot' || negative === 'blank') await native.evaluate((host, mode) => {
        const original = host.querySelector('canvas')
        const replacement = document.createElement(mode === 'screenshot' ? 'img' : 'canvas')
        replacement.width = original.width; replacement.height = original.height
        replacement.style.cssText = original.style.cssText
        if (mode === 'screenshot') replacement.src = original.toDataURL()
        original.replaceWith(replacement)
      }, negative)
      assert.equal(await native.locator('canvas').count(), 1, `${type}: must be a live MyGo canvas`)
      assert.equal(await native.locator('img').count(), 0, `${type}: a screenshot cannot replace the native renderer`)
      assert.equal(await page.locator(`#row-${type} .error,[data-error=true]`).count(), 0, `${type}: no visible engine failure`)
      const pixels = await page.evaluate(async data => {
        const image = new Image(); image.src = data; await image.decode()
        const canvas = document.createElement('canvas'); canvas.width = image.width; canvas.height = image.height
        const context = canvas.getContext('2d'); context.drawImage(image, 0, 0)
        const rgba = context.getImageData(0, 0, canvas.width, canvas.height).data
        let changed = 0
        const background = (3 * canvas.width + 3) * 4
        for (let y = 3; y < canvas.height - 3; y++) for (let x = 3; x < canvas.width - 3; x++) {
          const i = (y * canvas.width + x) * 4
          if (Math.abs(rgba[i] - rgba[background]) + Math.abs(rgba[i + 1] - rgba[background + 1]) + Math.abs(rgba[i + 2] - rgba[background + 2]) > 30) changed++
        }
        return changed
      }, `data:image/png;base64,${(await native.locator('canvas').screenshot()).toString('base64')}`)
      assert.ok(pixels > 40, `${type}: canvas is blank (${pixels} foreground pixels)`)
      const node = entries.get(type).spec.items.find(node => node.type === type)
      const engineCompletion = await waitForNativeEngineCompletion(page, type, node)
      if (type === 'stat' || type === 'hero' || type === 'map') {
        if (type !== 'map') await official.getByText(String(node.value), { exact: true }).first().waitFor({ state: 'visible', timeout: 10000 })
        await page.waitForFunction(type => {
          const canvas = document.querySelector(`#native-${type} canvas`)
          const image = canvas.toDataURL()
          const state = window.__genuiMetricSettling ||= {}
          const previous = state[type] ||= { image: '', frames: 0 }
          previous.frames = previous.image === image ? previous.frames + 1 : 0
          previous.image = image
          return previous.frames >= 3
        }, type, { polling: 120, timeout: 10000 })
      }
      await page.locator(`#row-${type}`).screenshot({ path: path.join(output, `${type}.png`) })
      rows.push({ type, native: true, official: true, foregroundPixels: pixels, ...(engineCompletion ? { engineCompletion } : {}) })
      console.log(`PASS ${rows.length}/65 ${type}`)
    } catch (error) { failures.push({ type, error: error.stack }); await page.screenshot({ path: path.join(output, `failure-${type}.png`) }); console.error(`FAIL ${type}: ${error.message}`); if (negative) throw error }
  }
  await page.locator('#search').fill('button')
  await page.evaluate(() => window.genuiCompare.mountType('button'))
  await page.waitForFunction(() => document.getElementById('native-button').dataset.ready === 'true')
  await page.locator('#official-button button').first().click()
  await page.waitForFunction(() => Number(document.getElementById('action-official-button').dataset.events) > 0)
  await page.locator('#native-button canvas').click({ position: { x: 80, y: 34 } })
  await page.waitForFunction(() => Number(document.getElementById('action-native-button').dataset.events) > 0)
  await page.locator('#row-button').screenshot({ path: path.join(output, 'button-clicked.png') })
  await page.locator('#search').fill('visual')
  await page.evaluate(() => window.genuiCompare.mountType('visual'))
  await page.waitForFunction(() => document.getElementById('native-visual').dataset.ready === 'true')
  const nativeFrame = page.frameLocator('#native-visual > iframe').frameLocator('iframe')
  await nativeFrame.locator('#increment').click(); await nativeFrame.locator('#increment').click()
  assert.equal(await nativeFrame.locator('#count').textContent(), '2')
  await page.locator('#row-visual').screenshot({ path: path.join(output, 'visual-clicked.png') })
  // ECharts draws its own legend. Toggle a series, park the pointer so hover
  // cannot fake a change, and require the parked canvas to differ.
  await page.locator('#search').fill('echart')
  await page.evaluate(() => window.genuiCompare.mountType('echart'))
  await page.waitForFunction(() => document.getElementById('native-echart').dataset.ready === 'true')
  const echartNode = entries.get('echart').spec.items.find(node => node.type === 'echart')
  await waitForNativeEngineCompletion(page, 'echart', echartNode)
  const echartCanvas = page.locator('#native-echart canvas')
  const echartBox = await echartCanvas.boundingBox()
  const parked = async () => { await page.mouse.move(echartBox.x + 4, echartBox.y + echartBox.height - 4); await page.waitForTimeout(260) }
  const frame = async () => (await echartCanvas.screenshot()).toString('base64')
  await parked()
  const legendReference = await frame()
  let legendToggle = null
  for (const [fx, dy] of [[.42, 48], [.46, 48], [.5, 48], [.54, 48], [.58, 48], [.46, 46], [.54, 46], [.5, 50]]) {
    await page.mouse.click(echartBox.x + echartBox.width * fx, echartBox.y + dy)
    await parked()
    if (await frame() !== legendReference) { legendToggle = { fx, dy }; break }
  }
  assert.ok(legendToggle, 'ECharts legend never toggled a series in the native canvas')
  echartLegend = legendToggle
  await page.locator('#row-echart').screenshot({ path: path.join(output, 'echart-legend-toggled.png') })
} catch (error) { failures.push({ stage: 'overall', error: error.stack }); await page.screenshot({ path: path.join(output, 'fatal.png') }) }
// Chromium may cancel its metadata range after it has buffered the entire
// short media file. Accept only that measured, positively decoded case;
// failed URLs, incomplete buffers, and every other request error still fail.
for (const cancellation of mediaCancellations) {
  cancellation.decoded = decodedMedia.get(cancellation.url) || null
  const evidence = cancellation.decoded
  if (!evidence || evidence.error || evidence.ready < 4 || !Number.isFinite(evidence.duration) || evidence.bufferedEnd < evidence.duration - 0.05) errors.push(`Unverified media cancellation: ${JSON.stringify(cancellation)}`)
}
await fs.writeFile(path.join(output, 'results.json'), JSON.stringify({ startedAt, completedAt: new Date().toISOString(), artifacts, rows, echartLegend, failures, errors, warnings, decodedMedia: [...decodedMedia.values()], mediaCancellations }, null, 2))
await browser.close()
console.log(JSON.stringify({ passed: rows.length, failures: failures.length, consoleErrors: errors.length, warnings: warnings.length, output }))
if (failures.length || errors.length || rows.length !== 65) process.exit(1)
