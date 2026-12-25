// Browser-only observers used by the real all-65 verifier. They observe the
// original engines and actual native framebuffer; they never supply output.
export async function installNativeEngineProbe(page) {
  await page.addInitScript(() => {
    const evidence = window.__genuiNativeEngineProof = { mermaid: [], echarts: [], highlight: [], tiles: [], latest: {} }
    const browserFetch = window.fetch
    window.fetch = function (...args) {
      const url = String(args[0]?.url || args[0])
      if (!url.startsWith('https://tile.openstreetmap.org/')) return Reflect.apply(browserFetch, this, args)
      const entry = { url, startedAt: performance.now() }
      evidence.tiles.push(entry)
      return Reflect.apply(browserFetch, this, args).then(response => {
        entry.status = response.status; entry.ok = response.ok
        response.clone().arrayBuffer().then(body => { entry.bytes = body.byteLength; entry.completed = true }, error => { entry.error = String(error); entry.completed = true })
        return response
      }, error => { entry.error = String(error); entry.completed = true; throw error })
    }
    const getContext = HTMLCanvasElement.prototype.getContext
    HTMLCanvasElement.prototype.getContext = function (kind, options) {
      return getContext.call(this, kind, kind === 'webgl2' ? { ...options, preserveDrawingBuffer: true } : options)
    }
    // Observe main-thread Shiki too, so this verifier can diagnose an older
    // candidate without mistaking another code block's global metrics for this
    // source. The current browser backend uses the observed Worker below.
    let observedHighlightLine
    Object.defineProperty(window, '__genuiHighlightLine', {
      configurable: true,
      get: () => observedHighlightLine,
      set(value) {
        observedHighlightLine = typeof value !== 'function' ? value : function (language, line, ...args) {
          const entry = { request: { language, line }, startedAt: performance.now() }
          evidence.highlight.push(entry)
          try {
            const result = Reflect.apply(value, this, [language, line, ...args])
            entry.result = { tokens: result.tokens, metrics: { ...globalThis.__genuiHighlightMetrics } }
            entry.completedAt = performance.now()
            return result
          } catch (error) { entry.error = String(error?.stack || error); throw error }
        }
      },
    })
    // The native Mermaid bridge is installed lazily by its real embedded
    // distribution. Observe its completed Promise without replacing its work.
    let observedMermaidRenderer
    Object.defineProperty(window, '__mygoMermaidRender', {
      configurable: true,
      get: () => observedMermaidRenderer,
      set(value) {
        observedMermaidRenderer = typeof value !== 'function' ? value : function (...args) {
          const entry = { code: args[0]?.code, request: args[0], startedAt: performance.now() }
          evidence.mermaid.push(entry)
          return Promise.resolve(Reflect.apply(value, this, args)).then(result => {
            entry.result = result; entry.completedAt = performance.now(); return result
          }, error => { entry.error = String(error?.stack || error); throw error })
        }
      },
    })
    const BrowserWorker = window.Worker
    if (BrowserWorker) window.Worker = class ObservedWorker extends BrowserWorker {
      constructor(url, options) {
        super(url, options)
        this.proofKind = options?.name === 'dsh-genui-echarts' ? 'echarts' : options?.name === 'genui-official-shiki' ? 'highlight' : null
        if (!this.proofKind) return
        this.proofRequests = new Map()
        this.addEventListener('message', event => {
          const entry = this.proofRequests.get(event.data?.id)
          if (!entry) return
          this.proofRequests.delete(event.data.id)
          entry.completedAt = performance.now()
          if (event.data.error) entry.error = event.data.error
          else {
            try { entry.result = this.proofKind === 'echarts' ? JSON.parse(event.data.result) : event.data }
            catch (error) { entry.error = String(error) }
          }
        })
      }
      postMessage(message, ...options) {
        if (this.proofRequests && message?.id != null) {
          let request
          if (this.proofKind === 'echarts' && typeof message.raw === 'string') {
            try { request = JSON.parse(message.raw) } catch {}
          } else if (this.proofKind === 'highlight' && typeof message.line === 'string') {
            const { language, line, tokenizer, state } = message
            request = { language, line, tokenizer, state }
          }
          if (request) {
            const entry = { request, startedAt: performance.now() }
            this.proofRequests.set(message.id, entry)
            evidence[this.proofKind].push(entry)
          }
        }
        return super.postMessage(message, ...options)
      }
    }
    const parseSVG = source => new DOMParser().parseFromString(source || '', 'image/svg+xml').documentElement
    const rgb = source => {
      const match = /^#([a-f\d]{6})$/i.exec(source || '')
      return match ? [0, 2, 4].map(i => parseInt(match[1].slice(i, i + 2), 16)) : null
    }
    function pixels(type) {
      const canvas = document.querySelector(`#native-${type} canvas`)
      if (!canvas?.width || !canvas.height) return null
      const gl = canvas.getContext('webgl2')
      if (!gl || gl.isContextLost()) return null
      const rgba = new Uint8Array(canvas.width * canvas.height * 4)
      gl.readPixels(0, 0, canvas.width, canvas.height, gl.RGBA, gl.UNSIGNED_BYTE, rgba)
      return { width: canvas.width, height: canvas.height, at(x, y) {
        const i = ((canvas.height - 1 - y) * canvas.width + x) * 4
        return rgba.subarray(i, i + 4)
      } }
    }
    function codeProof(frame, node) {
      const metrics = globalThis.__genuiHighlightMetrics
      const adapter = globalThis.__genuiHighlightAdapter
      const sourceLines = (node.code || '').split('\n')
      const requiredBands = Math.min(4, sourceLines.filter(line => line.trim()).length)
      const rows = [], counts = { red: 0, blue: 0, purple: 0 }
      // Exclude the native language/header/buttons. Only source rows count.
      for (let y = 48; y < frame.height - 10; y++) {
        let colored = 0
        for (let x = 24; x < frame.width - 24; x++) {
          const [r, g, b, a] = frame.at(x, y)
          if (a < 100) continue
          if (r > 130 && r > g * 1.8 && r > b * 1.5 && g < 130) { counts.red++; colored++ }
          if (r < 100 && g < 150 && b > 70 && b > r + 35 && b > g + 20) { counts.blue++; colored++ }
          if (r > 70 && b > 120 && b > g + 55 && b > r + 30) { counts.purple++; colored++ }
        }
        if (colored >= 2) rows.push(y)
      }
      const bands = []
      for (const y of rows) {
        if (!bands.length || y - bands.at(-1).bottom > 4) bands.push({ top: y, bottom: y })
        else bands.at(-1).bottom = y
      }
      const language = (node.lang || '').toLowerCase()
      const successfulMetrics = value => value?.engine === 'official-shiki-javascript' && value.lines > 0 && Number.isFinite(value.lastFinishedAt) && value.lastFinishedAt >= value.initializedAt
      const sourceLinesProof = [...new Set(sourceLines.filter(line => line.trim()))].map(line => {
        const entry = [...evidence.highlight].reverse().find(entry => entry.request.language === language && entry.request.line === line && !entry.error && Array.isArray(entry.result?.tokens) && entry.result.tokens.map(token => token.content).join('') === line && successfulMetrics(entry.result.metrics))
        return { line, completed: !!entry, tokenCount: entry?.result.tokens.length || 0, metrics: entry?.result.metrics || null }
      })
      const successfulEngine = successfulMetrics(metrics) && metrics.lines >= requiredBands && sourceLinesProof.length > 0 && sourceLinesProof.every(line => line.completed)
      const done = !!successfulEngine && !adapter?.error && counts.red > 10 && counts.blue > 10 && bands.length >= requiredBands
      return { done, requiredBands, bands, ...counts, sourceLines: sourceLinesProof, metrics: metrics ? { ...metrics } : null, adapter: adapter ? { ...adapter } : null }
    }
    const seriesKey = node => JSON.stringify(node?.option?.series?.map(series => [series.name, series.type, series.data]))
    function echartProof(frame, node) {
      const entry = [...evidence.echarts].reverse().find(entry => entry.result?.svg && seriesKey(entry.request.node) === seriesKey(node))
      if (!entry) return { done: false, reason: 'no completed real ECharts Worker result for this catalog data', calls: evidence.echarts.length }
      const svg = parseSVG(entry.result.svg)
      const colors = node.option?.color?.slice(0, node.option.series.length) || []
      const chartTop = 14 + (node.title ? 24 : 0)
      const height = node.height || 300
      // This catalog uses line series. Exclude legend, title, axis labels and
      // dataZoom; require actual two-dimensional data strokes across the plot.
      const region = { left: 90, right: frame.width - 40, top: chartTop + 50, bottom: chartTop + height - 80 }
      const series = colors.map(color => {
        const target = rgb(color), bins = new Set()
        let count = 0, minX = frame.width, maxX = 0, minY = frame.height, maxY = 0
        if (!target) return { color, count, reason: 'catalog color is not a six-digit RGB value' }
        for (let y = region.top; y < Math.min(region.bottom, frame.height); y++) for (let x = region.left; x < region.right; x++) {
          const p = frame.at(x, y)
          if (p[3] > 180 && target.every((channel, i) => Math.abs(p[i] - channel) <= 35)) {
            count++; minX = Math.min(minX, x); maxX = Math.max(maxX, x); minY = Math.min(minY, y); maxY = Math.max(maxY, y)
            bins.add(Math.min(6, Math.floor((x - region.left) * 7 / (region.right - region.left))))
          }
        }
        const paths = [...svg.querySelectorAll('path')].filter(path => path.getAttribute('stroke')?.toLowerCase() === color.toLowerCase() && (path.getAttribute('d') || '').length > 30).length
        return { color, count, occupiedXBins: bins.size, width: maxX - minX, height: maxY - minY, officialDataPaths: paths }
      })
      const done = colors.length >= 2 && series.every(series => series.officialDataPaths > 0 && series.count > 50 && series.occupiedXBins >= 5 && series.width > (region.right - region.left) * .55 && series.height > 12)
      return { done, region, series, workerCompletedAt: entry.completedAt, workerWarnings: entry.result.warnings || [], workerError: entry.error || null }
    }
    function mermaidProof(frame, node) {
      const entry = [...evidence.mermaid].reverse().find(entry => entry.code === node.code && entry.result?.svg)
      if (!entry) return { done: false, reason: 'no completed native official Mermaid result for this source', calls: evidence.mermaid.length, errors: evidence.mermaid.filter(entry => entry.error).map(entry => entry.error) }
      const svg = parseSVG(entry.result.svg)
      const nodes = [...svg.querySelectorAll('g.node')]
      const edges = [...svg.querySelectorAll('path.flowchart-link')]
      const expectedLabels = [...node.code.matchAll(/\b[A-Za-z][\w]*[\[{]([^\]}]+)[\]}]/g)].map(match => match[1])
      const labels = svg.textContent
      const labelMatches = expectedLabels.filter(label => labels.includes(label))
      const fill = rgb(entry.request.surface)
      if (!fill) return { done: false, reason: 'native Mermaid request has no measurable node-fill palette' }
      // Completed SVG alone does not prove native painting. Recover separate
      // node-fill components below the toolbar, excluding the outer scrollbox
      // border. A loading string, plain source, or empty frame has no nodes.
      const width = frame.width, height = frame.height, mask = new Uint8Array(width * height)
      for (let y = 60; y < height - 10; y++) for (let x = 24; x < width - 24; x++) {
        const pixel = frame.at(x, y)
        if (pixel[3] > 240 && fill.every((channel, i) => Math.abs(pixel[i] - channel) <= 3)) mask[y * width + x] = 1
      }
      const components = [], stack = []
      for (let initial = 0; initial < mask.length; initial++) {
        if (!mask[initial]) continue
        mask[initial] = 0; stack.push(initial)
        let area = 0, left = width, right = 0, top = height, bottom = 0
        while (stack.length) {
          const index = stack.pop(), x = index % width, y = Math.floor(index / width)
          area++; left = Math.min(left, x); right = Math.max(right, x); top = Math.min(top, y); bottom = Math.max(bottom, y)
          for (const next of [index - width, index + width, x > 0 ? index - 1 : -1, x + 1 < width ? index + 1 : -1]) {
            if (next >= 0 && next < mask.length && mask[next]) { mask[next] = 0; stack.push(next) }
          }
        }
        if (area >= 70 && right - left >= 15 && bottom - top >= 10) components.push({ area, left, right, top, bottom })
      }
      const done = nodes.length >= expectedLabels.length && edges.length >= expectedLabels.length - 1 && expectedLabels.length >= 3 && labelMatches.length === expectedLabels.length && components.length >= expectedLabels.length
      return { done, expectedLabels, labelMatches, officialNodes: nodes.length, officialEdges: edges.length, nativeNodeComponents: components, engineCompletedAt: entry.completedAt, warnings: entry.result.warnings || [] }
    }
    function mapProof(frame, node) {
      // Require every XYZ tile intersecting this catalog viewport, not merely
      // one textured tile. The observer records completed real native fetches.
      const [lon, lat] = node.center
      const zoom = node.zoom, z = Math.min(18, Math.max(0, Math.floor(zoom))), n = 2 ** z
      const size = 256 * 2 ** (zoom - z), width = frame.width - 28, height = node.height
      const cx = (lon + 180) / 360, phi = Math.min(85.05112878, Math.max(-85.05112878, lat)) * Math.PI / 180
      const cy = (1 - Math.log(Math.tan(phi) + 1 / Math.cos(phi)) / Math.PI) / 2
      const leftTile = cx * n - width / size / 2, topTile = cy * n - height / size / 2
      const expected = []
      for (let y = Math.max(0, Math.floor(topTile + 1e-9)); y < Math.min(n, Math.ceil(topTile + height / size - 1e-9)); y++) {
        for (let x = Math.floor(leftTile + 1e-9); x < Math.ceil(leftTile + width / size - 1e-9); x++) expected.push(`https://tile.openstreetmap.org/${z}/${((x % n) + n) % n}/${y}.png`)
      }
      const tiles = expected.map(url => ({ url, completed: evidence.tiles.some(entry => entry.url === url && entry.completed && entry.ok && entry.bytes > 0) }))
      // Tile imagery has many real RGB values across the viewport; the empty
      // native map's flat fill, markers, route and text cannot satisfy this.
      const colors = new Set()
      let textured = 0
      const left = 35, right = frame.width - 35, top = 95, bottom = Math.min(frame.height - 45, 340)
      for (let y = top; y < bottom; y += 2) for (let x = left; x < right; x += 2) {
        const p = frame.at(x, y)
        if (p[3] < 240) continue
        colors.add((p[0] >> 3) * 1024 + (p[1] >> 3) * 32 + (p[2] >> 3))
        const neighbor = frame.at(x + 1, y)
        if (Math.abs(p[0] - neighbor[0]) + Math.abs(p[1] - neighbor[1]) + Math.abs(p[2] - neighbor[2]) > 18) textured++
      }
      return { done: tiles.length > 0 && tiles.every(tile => tile.completed) && colors.size > 100 && textured > 250, tiles, completedTiles: tiles.filter(tile => tile.completed).length, expectedTiles: tiles.length, quantizedColors: colors.size, texturedPixels: textured, region: { left, right, top, bottom } }
    }
    evidence.check = (type, node) => {
      const frame = pixels(type)
      const proof = !frame ? { done: false, reason: 'native framebuffer not available' }
        : type === 'code' ? codeProof(frame, node)
        : type === 'echart' ? echartProof(frame, node)
        : type === 'mermaid' ? mermaidProof(frame, node)
        : type === 'map' ? mapProof(frame, node)
        : { done: true }
      evidence.latest[type] = { ...proof, measuredAt: performance.now() }
      return proof.done
    }
  })
}

export async function waitForNativeEngineCompletion(page, type, node) {
  if (!['code', 'echart', 'mermaid', 'map'].includes(type)) return null
  try {
    await page.waitForFunction(({ type, node }) => window.__genuiNativeEngineProof.check(type, node), { type, node }, { polling: 250, timeout: 60000 })
  } catch (error) {
    const proof = await page.evaluate(type => window.__genuiNativeEngineProof?.latest[type], type)
    throw new Error(`${type}: native engine output incomplete (first-frame ready is insufficient): ${JSON.stringify(proof)}`, { cause: error })
  }
  return page.evaluate(type => window.__genuiNativeEngineProof.latest[type], type)
}
