import { chromium } from '../../.tmp/genui-test/node_modules/playwright-core/index.mjs'
import fs from 'node:fs/promises'
import path from 'node:path'
import { createHash } from 'node:crypto'
import { performance } from 'node:perf_hooks'

// Independent native-WASM responsiveness probe. It never loads the React
// renderer, never modifies verify-browser.mjs, and never treats goroutines or
// the adapter's first-frame data-ready flag as proof of responsive engines.
//
// GENUI_RESP_LABEL=old-served node tools/genui-compare/verify-responsiveness.mjs
// GENUI_RESP_LABEL=new-candidate GENUI_RESP_REQUIRE_SHIKI=1 GENUI_RESP_WASM=.tmp/.../native.wasm node ...
// Optional: GENUI_RESP_URL, GENUI_RESP_OUTPUT, GENUI_RESP_CASES, GENUI_RESP_GUARD_MS.
// GENUI_RESP_INJECT_BLOCK_MS=500 adds an explicitly labeled calibration spike.
// Every case starts a fresh browser context and Go runtime. Only the plain native
// PING button and font/render setup are warmed; ECharts/Shiki/Markdown are cold.
const base = new URL(process.env.GENUI_RESP_URL || 'http://127.0.0.1:3093/')
const label = process.env.GENUI_RESP_LABEL || 'unversioned'
if (!/^[a-zA-Z0-9_-]+$/.test(label)) throw Error('GENUI_RESP_LABEL must contain only letters, digits, _ or -')
const output = path.resolve(process.env.GENUI_RESP_OUTPUT || `.tmp/genui-responsiveness-${label}`)
const guardMs = Number(process.env.GENUI_RESP_GUARD_MS || 90000)
if (!Number.isFinite(guardMs) || guardMs < 5000 || guardMs > 300000) throw Error('GENUI_RESP_GUARD_MS must be 5000..300000')
const requireShiki = process.env.GENUI_RESP_REQUIRE_SHIKI === '1'
const injectBlockMs = Number(process.env.GENUI_RESP_INJECT_BLOCK_MS || 0)
if (!Number.isFinite(injectBlockMs) || injectBlockMs < 0 || injectBlockMs > 3000) throw Error('GENUI_RESP_INJECT_BLOCK_MS must be 0..3000')
const selected = new Set((process.env.GENUI_RESP_CASES || 'echart,code,markdown-code').split(','))
const lines = Array.from({ length: 8 }, (_, i) => `export const probe${i}: string = "SHIKI_READY_${i}";`)
const code = lines.join('\n')
const scenarios = [
  { name: 'echart', outputKind: 'chart', expectedLines: 0, spec: { items: [{ type: 'echart', height: 360, option: { animation: false, grid: { left: 40, right: 20, top: 25, bottom: 35 }, xAxis: { type: 'category', data: ['Cold engine A', 'Cold engine B'] }, yAxis: { type: 'value', max: 100 }, series: [{ type: 'bar', data: [{ value: 90, itemStyle: { color: '#fa00b8' } }, { value: 65, itemStyle: { color: '#00d67b' } }] }] } }] } },
  { name: 'code', outputKind: 'syntax', expectedLines: lines.length, spec: { items: [{ type: 'code', lang: 'typescript', code }] } },
  { name: 'markdown-code', outputKind: 'syntax', expectedLines: lines.length, markdown: `Markdown cold code probe\n\n\`\`\`typescript\n${code}\n\`\`\`` },
].map(scenario => ({ ...scenario, requireShiki, injectBlockMs })).filter(scenario => selected.has(scenario.name))
if (!scenarios.length || scenarios.length !== selected.size) throw Error('GENUI_RESP_CASES must select echart,code,markdown-code')
const hash = bytes => createHash('sha256').update(bytes).digest('hex')
const delay = ms => new Promise(resolve => setTimeout(resolve, ms))
const fetchBytes = async name => {
  const response = await fetch(new URL(name, base), { cache: 'no-store' })
  if (!response.ok) throw Error(`${name}: HTTP ${response.status}`)
  return Buffer.from(await response.arrayBuffer())
}
await fs.mkdir(output, { recursive: true })
// Freeze the exact bytes once: concurrent candidate rebuilds cannot mix
// artifacts between cases or make a baseline silently become a new build.
const wasmSource = process.env.GENUI_RESP_WASM ? path.resolve(process.env.GENUI_RESP_WASM) : new URL('native.wasm', base).href
const wasm = process.env.GENUI_RESP_WASM ? await fs.readFile(wasmSource) : await fetchBytes('native.wasm')
const wasmExec = await fetchBytes('wasm_exec.js')
const artifact = { label, source: wasmSource, sha256: hash(wasm), bytes: wasm.length, wasmExecSha256: hash(wasmExec), frozenAt: new Date().toISOString(), requireShiki, injectedCalibrationBlockMs: injectBlockMs }
const report = {
  artifact,
  method: {
    renderer: 'actual MyGo Go/WASM canvas in headless Microsoft Edge, no reference renderer',
    cold: 'fresh browser context and Go runtime for each case; basic native PING control/font rendering warmed first',
    click: 'Node/CDP Input.dispatchMouseEvent to an already mounted native PING button; latency ends at the real genui-native-action binding received by Node',
    completion: 'actual WebGL readPixels: two authored ECharts bar colors, or syntax colors on all eight visible source lines; data-ready is recorded separately',
    raf: 'continuous browser requestAnimationFrame; original raw timestamps retained, including startup/engine completion and post-completion recovery',
    sampling: 'WebGL pixels sampled at most every 100ms; sample overhead measured; RAF callback itself does not read pixels',
    thresholds: 'durations are measurements, not machine-dependent pass/fail budgets; missing real output/actions or browser errors fail',
  },
  browser: null, results: [], failures: [],
}
await fs.writeFile(path.join(output, 'artifact.json'), JSON.stringify(artifact, null, 2))
const browser = await chromium.launch({ executablePath: 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe', headless: true, args: ['--enable-webgl', '--ignore-gpu-blocklist', '--enable-unsafe-swiftshader'] })
report.browser = browser.version()

function probePage() {
  const getContext = HTMLCanvasElement.prototype.getContext
  HTMLCanvasElement.prototype.getContext = function (kind, options) {
    return getContext.call(this, kind, kind === 'webgl2' ? { ...options, preserveDrawingBuffer: true } : options)
  }
  const proof = window.responsiveness = {
    phase: 'bootstrap', phaseStart: performance.now(), raf: [], phases: [], longTasks: [], pointer: [], actions: [], samples: [],
    firstFrameReadyAt: null, mountStart: null, mountReturnedAt: null, outputCompleteAt: null, error: null,
  }
  const emit = (kind, data = {}) => window.probeSignal({ kind, at: performance.now(), epoch: performance.timeOrigin + performance.now(), ...data }).catch(() => {})
  let running = true
  const frame = at => { if (!running) return; proof.raf.push(at); requestAnimationFrame(frame) }
  requestAnimationFrame(frame)
  try { new PerformanceObserver(list => { for (const entry of list.getEntries()) proof.longTasks.push({ start: entry.startTime, duration: entry.duration, name: entry.name }) }).observe({ type: 'longtask', buffered: true }) } catch {}
  for (const type of ['pointerdown', 'pointerup']) document.addEventListener(type, event => {
    if (event.target.closest?.('#control')) proof.pointer.push({ type, at: performance.now(), eventAt: event.timeStamp, trusted: event.isTrusted })
  }, true)
  window.addEventListener('genui-native-action', event => {
    const detail = JSON.parse(event.detail)
    if (detail.host !== 'control') return
    const action = { at: performance.now(), epoch: performance.timeOrigin + performance.now(), detail }
    proof.actions.push(action)
    emit('action', { action })
  })
  const host = document.getElementById('probe')
  new MutationObserver(() => {
    if (host.dataset.ready === 'true' && proof.firstFrameReadyAt === null) {
      proof.firstFrameReadyAt = performance.now()
      emit('first-frame')
    }
  }).observe(host, { attributes: true, attributeFilter: ['data-ready'] })
  function pixelSample() {
    const start = performance.now()
    const canvas = host.querySelector('canvas')
    if (!canvas?.width || !canvas.height) return null
    const gl = canvas.getContext('webgl2')
    if (!gl || gl.isContextLost()) return null
    // Workload host contains no heartbeat button, so its keyword red or the
    // chart's deliberately unique fills cannot come from the click control.
    const width = canvas.width, height = canvas.height
    const pixels = new Uint8Array(width * height * 4)
    gl.readPixels(0, 0, width, height, gl.RGBA, gl.UNSIGNED_BYTE, pixels)
    let magenta = 0, green = 0, red = 0, blue = 0, foreground = 0
    const coloredRows = []
    for (let y = 0; y < height; y++) {
      let rowRed = 0, rowBlue = 0
      for (let x = 3; x < width - 3; x++) {
        const i = (y * width + x) * 4, r = pixels[i], g = pixels[i + 1], b = pixels[i + 2], a = pixels[i + 3]
        if (!a) continue
        if (Math.max(r, g, b) - Math.min(r, g, b) > 35) foreground++
        if (r > 225 && g < 30 && b > 150 && b < 215) magenta++
        if (r < 30 && g > 185 && b > 90 && b < 150) green++
        if (r > 140 && r > g * 1.8 && r > b * 1.5 && g < 130) { red++; rowRed++ }
        if (r < 95 && g < 135 && b > 70 && b > r + 35 && b > g + 20) { blue++; rowBlue++ }
      }
      if (rowRed >= 2 && rowBlue >= 2) coloredRows.push(height - 1 - y)
    }
    coloredRows.sort((a, b) => a - b)
    const bands = []
    for (const y of coloredRows) {
      const last = bands.at(-1)
      if (!last || y - last.bottom > 4) bands.push({ top: y, bottom: y })
      else last.bottom = y
    }
    return { at: performance.now(), width, height, magenta, green, red, blue, foreground, coloredBands: bands, sampleMs: performance.now() - start, shiki: globalThis.__genuiHighlightMetrics ? { ...globalThis.__genuiHighlightMetrics } : null }
  }
  let configuration
  const timer = setInterval(() => {
    if (!configuration || proof.outputCompleteAt !== null) return
    const sample = pixelSample()
    if (!sample) return
    proof.samples.push(sample)
    const visible = configuration.outputKind === 'chart'
      ? sample.magenta > 1500 && sample.green > 1500
      : sample.red > 80 && sample.blue > 80 && sample.coloredBands.length >= configuration.expectedLines
    const engineFinished = configuration.outputKind === 'chart' || !configuration.requireShiki || (sample.shiki?.engine === 'official-shiki-javascript' && sample.shiki.lines >= configuration.expectedLines && sample.shiki.lastFinishedAt >= proof.mountStart)
    if (visible && engineFinished) {
      proof.outputCompleteAt = sample.at
      emit('output-complete', { sample })
    }
  }, 100)
  window.startWorkload = scenario => {
    if (scenario.markdown !== undefined && typeof window.genuiNative.mountMarkdown !== 'function') throw Error('This WASM has no actual native Markdown adapter; GenUI text is not a Markdown substitute')
    configuration = scenario
    proof.phase = 'workload'
    proof.mountStart = performance.now()
    proof.shikiBefore = globalThis.__genuiHighlightMetrics ? { ...globalThis.__genuiHighlightMetrics } : null
    proof.phases.push({ phase: 'workload', at: proof.mountStart })
    emit('mount-start')
    // Return to Node before invoking any cold Go/Goja work; Node can then queue
    // real input even while that work blocks the browser's main thread.
    setTimeout(() => {
      try {
        if (scenario.injectBlockMs) {
          // Explicit negative calibration, never mixed into production results.
          const until = performance.now() + scenario.injectBlockMs
          while (performance.now() < until) {}
        }
        const result = scenario.markdown !== undefined
          ? window.genuiNative.mountMarkdown('probe', scenario.markdown)
          : window.genuiNative.mount('probe', JSON.stringify(scenario.spec))
        proof.mountReturnedAt = performance.now()
        if (result !== 'mounted') throw Error(result)
        emit('mount-returned')
      } catch (error) { proof.error = error.stack; emit('error', { error: error.stack }) }
    }, 0)
  }
  window.finishProbe = () => {
    running = false
    clearInterval(timer)
    proof.end = performance.now()
    return proof
  }
  emit('probe-installed')
}

function summarize(proof, clicks, external) {
  const start = proof.mountStart, complete = proof.outputCompleteAt, end = proof.end
  const gaps = proof.raf.slice(1).map((at, index) => ({ from: proof.raf[index], to: at, ms: at - proof.raf[index] }))
  const during = gaps.filter(gap => gap.to >= start && gap.from <= (complete ?? end))
  const baseline = gaps.filter(gap => gap.from >= external.baselinePageAt && gap.to < start)
  const maximum = values => values.length ? Math.max(...values) : null
  const percentile = (values, p) => values.length ? [...values].sort((a, b) => a - b)[Math.min(values.length - 1, Math.floor(values.length * p))] : null
  const timeClicks = phase => clicks.filter(click => click.phase === phase)
  const clickStats = phase => {
    const attempts = timeClicks(phase), latencies = attempts.filter(click => click.latencyMs !== undefined).map(click => click.latencyMs)
    return { attempts: attempts.length, actions: latencies.length, unacknowledged: attempts.filter(click => click.latencyMs === undefined).map(click => ({ index: click.index, waitedAtLeastMs: external.endAt - click.sentAt })), maxMs: maximum(latencies), p95Ms: percentile(latencies, .95) }
  }
  return {
    engineOutputComplete: complete !== null,
    firstFrameAfterMountMs: proof.firstFrameReadyAt === null ? null : proof.firstFrameReadyAt - start,
    outputAfterMountMs: complete === null ? null : complete - start,
    mountCallMs: proof.mountReturnedAt === null ? null : proof.mountReturnedAt - start,
    raf: { baselineMaxMs: maximum(baseline.map(gap => gap.ms)), coldMaxMs: maximum(during.map(gap => gap.ms)), coldOver50: during.filter(gap => gap.ms > 50).length, coldOver100: during.filter(gap => gap.ms > 100).length, worst: [...during].sort((a, b) => b.ms - a.ms).slice(0, 5) },
    clicks: {
      baseline: clickStats('baseline'), workload: clickStats('workload'), recovery: clickStats('recovery'),
      workloadActionsBeforeOutput: timeClicks('workload').filter(click => click.action?.at < complete).length,
      workloadActionsAfterOutput: timeClicks('workload').filter(click => click.action?.at >= complete).length,
    },
    shiki: proof.samples.at(-1)?.shiki || null,
    longTasks: proof.longTasks.filter(task => task.start + task.duration >= start && task.start <= (complete ?? end)),
    maxPixelSamplingMs: maximum(proof.samples.map(sample => sample.sampleMs)),
    finalPixels: proof.samples.at(-1) || null,
    trustedPointerEvents: proof.pointer.filter(event => event.trusted).length,
  }
}

try {
  for (const scenario of scenarios) {
    const context = await browser.newContext({ viewport: { width: 820, height: 800 }, deviceScaleFactor: 1 })
    const page = await context.newPage()
    const errors = [], warnings = [], signals = [], clicks = [], external = { phase: 'bootstrap' }
    let pending = null, clickTimer, resolveComplete, rejectComplete
    const completion = new Promise((resolve, reject) => { resolveComplete = resolve; rejectComplete = reject })
    // A rejected completion is always observed, even during bootstrap failures.
    completion.catch(() => {})
    const caseResult = { name: scenario.name, errors, warnings, signals, clicks, summary: null }
    report.results.push(caseResult)
    console.log(`START ${scenario.name}: ${label} ${artifact.sha256.slice(0, 16)}`)
    try {
      const cdp = await context.newCDPSession(page)
      await cdp.send('Network.enable')
      await cdp.send('Network.setCacheDisabled', { cacheDisabled: true })
      await page.exposeBinding('probeSignal', (_source, signal) => {
        const at = performance.now()
        signals.push({ ...signal, receivedAt: at })
        if (signal.kind === 'action' && pending) {
          if (signal.action.detail.action.ID !== 'responsiveness-ping') throw Error('unexpected native button action')
          pending.latencyMs = at - pending.sentAt
          pending.action = signal.action
          pending = null
        }
        if (signal.kind === 'output-complete') resolveComplete(signal)
        if (signal.kind === 'error') rejectComplete(Error(signal.error))
      })
      page.on('pageerror', error => errors.push(error.stack || error.message))
      page.on('console', message => { if (message.type() === 'error') errors.push(message.text()); else if (message.type() === 'warning') warnings.push(message.text()) })
      page.on('requestfailed', request => errors.push(`${request.url()}: ${request.failure()?.errorText}`))
      await page.route('**/responsiveness-native.wasm', route => route.fulfill({ body: wasm, contentType: 'application/wasm' }))
      await page.route('**/wasm_exec.js', route => route.fulfill({ body: wasmExec, contentType: 'text/javascript' }))
      await page.route('**/responsiveness-proof.html', route => route.fulfill({ contentType: 'text/html', body: `<!doctype html><meta charset="utf-8"><title>Native WASM responsiveness</title><style>html,body{margin:0;background:white}#control{position:relative;width:780px;height:90px}#probe{position:relative;width:780px;height:680px}</style><div id="control" data-mygo-theme="light"></div><div id="probe" data-mygo-theme="light"></div><script>(${probePage.toString()})();</script><script src="wasm_exec.js"></script><script>(async()=>{const go=new Go();const {instance}=await WebAssembly.instantiate(await(await fetch('responsiveness-native.wasm')).arrayBuffer(),go.importObject);go.run(instance).catch(error=>console.error(error.stack))})().catch(error=>console.error(error.stack));</script>` }))
      await page.goto(new URL('responsiveness-proof.html', base).href, { waitUntil: 'load' })
      await page.waitForFunction(() => window.genuiNative, null, { timeout: 120000 })
      await page.evaluate(() => {
        const result = genuiNative.mount('control', JSON.stringify({ items: [{ type: 'button', label: 'PING', action: 'responsiveness-ping' }] }))
        if (result !== 'mounted') throw Error(result)
      })
      await page.waitForFunction(() => document.getElementById('control').dataset.ready === 'true')
      const box = await page.locator('#control canvas').boundingBox()
      if (!box) throw Error('real native heartbeat canvas missing')
      const x = box.x + 55, y = box.y + 33
      await cdp.send('Input.dispatchMouseEvent', { type: 'mouseMoved', x, y })
      external.phase = 'baseline'
      external.baselinePageAt = await page.evaluate(() => performance.now())
      const dispatch = () => {
        // One in-flight real click is sufficient to reveal a stall and avoids
        // coalescing a backlog of presses into a single native UI frame.
        if (pending) return
        const record = { index: clicks.length, phase: external.phase, sentAt: performance.now(), sentEpoch: Date.now() }
        clicks.push(record)
        pending = record
        const down = cdp.send('Input.dispatchMouseEvent', { type: 'mousePressed', x, y, button: 'left', buttons: 1, clickCount: 1, timestamp: record.sentEpoch / 1000 })
        const up = cdp.send('Input.dispatchMouseEvent', { type: 'mouseReleased', x, y, button: 'left', buttons: 0, clickCount: 1, timestamp: (record.sentEpoch + 1) / 1000 })
        Promise.all([down, up]).then(() => { record.dispatchAcceptedAt = performance.now() }, error => { record.dispatchError = error.message })
      }
      clickTimer = setInterval(dispatch, 120)
      dispatch()
      const baselineDeadline = performance.now() + guardMs
      while (clicks.filter(click => click.latencyMs !== undefined).length < 5 || pending) {
        if (performance.now() >= baselineDeadline) throw Error(`heartbeat button did not produce five real baseline actions: ${JSON.stringify(clicks)}`)
        await delay(10)
      }
      external.phase = 'workload'
      external.mountRequestedAt = performance.now()
      await page.evaluate(scenario => window.startWorkload(scenario), scenario)
      dispatch()
      let guard
      try {
        await Promise.race([completion, new Promise((_resolve, reject) => { guard = setTimeout(() => reject(Error(`engine output not completed within ${guardMs}ms; first-frame ready is insufficient`)), guardMs) })])
      } finally { clearTimeout(guard) }
      external.phase = 'recovery'
      await delay(450)
      clearInterval(clickTimer)
      external.endAt = performance.now()
      const proof = await page.evaluate(() => window.finishProbe())
      caseResult.summary = summarize(proof, clicks, external)
      caseResult.external = external
      caseResult.proof = proof
      await page.screenshot({ path: path.join(output, `${scenario.name}-complete.png`) })
      if (!proof.outputCompleteAt) throw Error('real engine output missing')
      if (caseResult.summary.clicks.workload.actions < 1) throw Error('no real native button action was acknowledged during the cold-workload measurement')
      if (caseResult.summary.clicks.workload.unacknowledged.length) throw Error('a native click during workload never produced an action')
      if (errors.length) throw Error(`browser errors: ${errors.join('\n')}`)
      if (proof.pointer.some(event => !event.trusted)) throw Error('native click probe received synthetic pointer events')
      if (injectBlockMs && (caseResult.summary.raf.coldMaxMs < injectBlockMs * .8 || caseResult.summary.clicks.workload.maxMs < injectBlockMs * .5)) throw Error('injected blocking calibration was not detected by RAF and actual native action latency')
      console.log(`MEASURE ${scenario.name}: output=${caseResult.summary.outputAfterMountMs.toFixed(1)}ms maxRAF=${caseResult.summary.raf.coldMaxMs?.toFixed(1)}ms nativeClick=${caseResult.summary.clicks.workload.maxMs?.toFixed(1)}ms`)
    } catch (error) {
      clearInterval(clickTimer)
      caseResult.failure = error.stack || error.message
      caseResult.pendingClick = pending ? { ...pending, waitedAtLeastMs: performance.now() - pending.sentAt } : null
      external.endAt = performance.now()
      if (!caseResult.proof) {
        const proof = await Promise.race([page.evaluate(() => window.finishProbe?.()).catch(() => null), delay(2000).then(() => null)])
        if (proof) { caseResult.proof = proof; caseResult.summary = summarize(proof, clicks, external); caseResult.external = external }
      }
      await page.screenshot({ path: path.join(output, `${scenario.name}-failure.png`), timeout: 2000 }).catch(() => {})
      report.failures.push({ name: scenario.name, error: error.stack || error.message })
      console.error(`FAIL ${scenario.name}: ${error.message}`)
    } finally {
      clearInterval(clickTimer)
      await fs.writeFile(path.join(output, `${scenario.name}.json`), JSON.stringify(caseResult, null, 2))
      await fs.writeFile(path.join(output, 'results.json'), JSON.stringify(report, null, 2))
      await context.close()
    }
  }
} finally {
  await fs.writeFile(path.join(output, 'results.json'), JSON.stringify(report, null, 2))
  await browser.close()
}
console.log(JSON.stringify({ artifact, results: report.results.map(result => ({ name: result.name, summary: result.summary, failure: result.failure })), failures: report.failures.length, output }, null, 2))
if (report.failures.length) process.exitCode = 1
