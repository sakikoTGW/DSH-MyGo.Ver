import { chromium } from '../../.tmp/genui-test/node_modules/playwright-core/index.mjs'
import fs from 'node:fs/promises'
import path from 'node:path'
import { createHash } from 'node:crypto'

// Exercise the exact embedded worker bootstrap and official bundles, including
// pointer hit testing and stateful commands. This complements the full-WASM
// canvas/RAF/native-PING probe; it does not replace that end-to-end measurement.
const assets = path.resolve('internal/features/genui/assets/echarts')
const names = ['browser-worker.js', 'native-host.js', 'echarts-5.6.0.min.js', 'preset-converter.js', 'echarts-wordcloud-2.1.0.min.js']
const files = await Promise.all(names.map(name => fs.readFile(path.join(assets, name), 'utf8')))
const [bootstrap, host, engine, presets, wordcloud] = files
const source = bootstrap.replace('/*__GENUI_CORE__*/', [host, engine, presets].join('\n')).replace('/*__GENUI_WORDCLOUD__*/', wordcloud)
const output = path.resolve(process.env.GENUI_ECHARTS_WORKER_OUTPUT || '.tmp/genui-echarts-worker')
await fs.mkdir(output, { recursive: true })
const browser = await chromium.launch({ executablePath: 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe', headless: true })
try {
  const page = await browser.newPage()
  const result = await page.evaluate(async source => {
    const url = URL.createObjectURL(new Blob([source], { type: 'text/javascript' }))
    const worker = new Worker(url)
    URL.revokeObjectURL(url)
    const waits = new Map()
    let id = 0
    worker.onmessage = event => {
      const reply = event.data, wait = waits.get(reply.id)
      if (!wait) return
      waits.delete(reply.id)
      reply.error ? wait.reject(Error(reply.error)) : wait.resolve(JSON.parse(reply.result))
    }
    worker.onerror = event => {
      for (const wait of waits.values()) wait.reject(Error(event.message))
      waits.clear()
    }
    const send = raw => new Promise((resolve, reject) => {
      const current = ++id
      waits.set(current, { resolve, reject })
      worker.postMessage({ id: current, raw: JSON.stringify(raw) })
    })
    let ticks = 0, active = true
    const raf = () => { ticks++; if (active) requestAnimationFrame(raf) }
    requestAnimationFrame(raf)
    const theme = { accent: '#649aff', labelPrimary: '#eeeeee', labelSecondary: '#aaaaaa', labelTertiary: '#999999', border: '#555555', bgLayer1: '#111111', fontData: 12, fontMeta: 12.5, fontDisplay: 28 }
    const request = (id, key, node, width = 760, height = 420) => ({ id, key, node: { type: 'echart', ...node }, theme, width, height })
    const candle = request(1, 'candle', { option: { animation: false, grid: { left: 60, right: 50, top: 60, bottom: 90 }, legend: { data: ['Market'] }, xAxis: { type: 'category', data: ['1', '2', '3', '4', '5', '6', '7', '8'] }, yAxis: { scale: true }, dataZoom: [{ id: 'zoom', type: 'slider', start: 0, end: 100, bottom: 12 }, { type: 'inside' }], series: [{ name: 'Market', type: 'candlestick', data: [[91, 94, 89, 97], [94, 90, 88, 96], [90, 103, 87, 106], [103, 109, 101, 114], [109, 102, 99, 112], [102, 97, 95, 104], [97, 105, 94, 109], [105, 111, 102, 114]] }] } })
    const start = performance.now()
    const before = await send(candle), firstMs = performance.now() - start
    const zoomed = await send({ ...candle, commands: [{ action: { type: 'dataZoom', dataZoomId: 'zoom', start: 25, end: 70 } }] })
    const resized = await send({ ...candle, width: 430, height: 360 })
    const legend = await send({ ...candle, width: 430, height: 360, commands: [{ action: { type: 'legendToggleSelect', name: 'Market' } }] })
    const sankey = request(2, 'sankey', { option: { series: [{ type: 'sankey', left: 30, right: 95, top: 30, bottom: 30, data: [{ name: 'Solar' }, { name: 'Wind' }, { name: 'Grid' }, { name: 'Homes' }, { name: 'Industry' }], links: [{ source: 'Solar', target: 'Grid', value: 40 }, { source: 'Wind', target: 'Grid', value: 30 }, { source: 'Grid', target: 'Homes', value: 30 }, { source: 'Grid', target: 'Industry', value: 40 }] }] } })
    await send(sankey)
    const hit = await send({ ...sankey, commands: ['mousemove', 'mousedown', 'mouseup', 'click'].map(type => ({ type, x: 40, y: 100, button: type === 'mousemove' ? -1 : 0 })) })
    const presets = []
    for (const [i, preset] of ['bar', 'line', 'area', 'pie', 'scatter', 'radar', 'gauge', 'funnel', 'treemap', 'sankey', 'graph', 'heatmap', 'bigline', 'wordCloud'].entries()) {
      const frame = await send(request(100 + i, preset, { preset, data: [{ label: 'Alpha', value: 20 }, { label: 'Beta', value: 40 }, { label: 'Gamma', value: 30 }], links: [{ from: 'Alpha', to: 'Beta', value: 2 }, { from: 'Beta', to: 'Gamma', value: 3 }] }, 640, 360))
      if ((frame.svg.match(/<path|<text/g) || []).length < 3) throw Error('empty preset: ' + preset)
      presets.push(preset)
    }
    const words = Array.from({ length: 45 }, (_, i) => ({ name: `Word${String(i).padStart(2, '0')}`, value: 1 }))
    const cloud = await send(request(3, 'cloud', { option: { series: [{ type: 'wordCloud', sizeRange: [12, 12], rotationRange: [0, 0], gridSize: 2, data: words }] } }, 900, 600))
    const closed = await send({ id: 1, close: true })
    active = false
    worker.terminate()
    return { firstMs, mainThreadRafTicks: ticks, beforeSVGBytes: before.svg.length, zoom: zoomed.state.dataZoom, zoomEvent: zoomed.events.find(event => event.type === 'datazoom'), resize: { width: resized.width, height: resized.height, zoom: resized.state.dataZoom[0] }, legend: legend.state.legend, pointerClick: hit.events.find(event => event.type === 'click'), presets, wordcloud: { svgBytes: cloud.svg.length, labels: words.filter(word => cloud.svg.includes('>' + word.name + '<')).length, warnings: cloud.warnings }, closed }
  }, source)
  if (!result.beforeSVGBytes || result.mainThreadRafTicks < 1 || result.zoom[0].start !== 25 || result.zoom[0].end !== 70 || !result.zoomEvent || result.resize.width !== 430 || result.resize.zoom.start !== 25 || result.legend[0].selected.Market !== false || result.pointerClick?.name !== 'Solar' || result.wordcloud.labels !== 45) throw Error('Official Worker behavior regression: ' + JSON.stringify(result))
  const report = { passed: true, scope: 'Direct official Worker bootstrap and SVG/event behavior; full-WASM canvas responsiveness is a separate probe', browser: browser.version(), inputs: names.map((name, i) => ({ name, sha256: createHash('sha256').update(files[i]).digest('hex') })), ...result }
  await fs.writeFile(path.join(output, 'verification.json'), JSON.stringify(report, null, 2))
  console.log(JSON.stringify(report, null, 2))
} finally {
  await browser.close()
}
