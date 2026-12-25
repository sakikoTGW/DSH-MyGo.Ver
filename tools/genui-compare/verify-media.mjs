import { chromium } from '../../.tmp/genui-test/node_modules/playwright-core/index.mjs'
import fs from 'node:fs/promises'
import path from 'node:path'
import assert from 'node:assert/strict'

// Loads the real native adapter alone; no official renderer or all65 page.
const output = path.resolve('.tmp/genui-media-browser-proof')
const wasm = path.resolve(process.env.MEDIA_WASM || '.tmp/genui-media-native.wasm')
let playerPlan = []
try { playerPlan = JSON.parse(await fs.readFile(process.env.GENUI_MEDIA_PLAYER_PLAN || '.tmp/genui-media-player-plan.json', 'utf8')) } catch { playerPlan = [] }
await fs.mkdir(output, { recursive: true })
const browser = await chromium.launch({ executablePath: 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe', headless: true, args: ['--enable-webgl', '--ignore-gpu-blocklist', '--enable-unsafe-swiftshader'] })
const page = await browser.newPage({ viewport: { width: 680, height: 760 }, deviceScaleFactor: 1 })
const errors = [], warnings = [], rows = []
page.on('pageerror', error => errors.push(error.stack || error.message))
page.on('console', message => { if (message.type() === 'error') errors.push(message.text()); else if (message.type() === 'warning') warnings.push(message.text()) })
page.on('requestfailed', request => errors.push(`${request.url()}: ${request.failure()?.errorText}`))
try {
  await page.route('**/media-native.wasm', route => route.fulfill({ path: wasm, contentType: 'application/wasm' }))
  await page.route('**/media-proof.html', route => route.fulfill({ contentType: 'text/html', body: `<!doctype html><meta charset="utf-8"><title>MyGo native media proof</title><style>html,body{margin:0;background:white}#probe{position:relative;width:640px;height:720px}</style><div id="probe"></div><script src="wasm_exec.js"></script><script>
window.mediaProof = { elements: [], events: [], playCalls: [] };
const audio = new AudioContext();
document.addEventListener('pointerdown', () => audio.resume(), true);
const createElement = document.createElement.bind(document);
document.createElement = function(tag, ...args) {
  const element = createElement(tag, ...args);
  if (String(tag).toLowerCase() === 'video') {
    const source = audio.createMediaElementSource(element), analyser = audio.createAnalyser();
    source.connect(analyser); analyser.connect(audio.destination);
    element.proofAnalyser = analyser;
    mediaProof.elements.push(element);
    for (const name of ['playing','pause','seeked','ended','error']) element.addEventListener(name, () => mediaProof.events.push({ name, time: element.currentTime, error: element.error?.message }));
  }
  return element;
};
const originalPlay = HTMLMediaElement.prototype.play;
HTMLMediaElement.prototype.play = function(...args) {
  mediaProof.playCalls.push({ src: this.currentSrc || this.src, muted: this.muted, userActive: navigator.userActivation.isActive });
  return originalPlay.apply(this, args);
};
mediaProof.rms = function() {
  const analyser = mediaProof.elements.at(-1)?.proofAnalyser;
  if (!analyser) return 0;
  const samples = new Float32Array(analyser.fftSize); analyser.getFloatTimeDomainData(samples);
  return Math.sqrt(samples.reduce((sum, sample) => sum + sample * sample, 0) / samples.length);
};
mediaProof.frame = function() {
  const canvas = document.querySelector('#probe canvas'), gl = canvas.getContext('webgl2');
  const width = 300, height = 160, pixels = new Uint8Array(width * height * 4);
  gl.readPixels(100, canvas.height - 220, width, height, gl.RGBA, gl.UNSIGNED_BYTE, pixels);
  let hash = 2166136261, colored = 0;
  for (let i = 0; i < pixels.length; i += 4) { hash = Math.imul(hash ^ pixels[i], 16777619) >>> 0; hash = Math.imul(hash ^ pixels[i+1], 16777619) >>> 0; if (Math.max(pixels[i], pixels[i+1], pixels[i+2]) - Math.min(pixels[i], pixels[i+1], pixels[i+2]) > 40) colored++; }
  return { hash, colored };
};
(async () => { const go = new Go(); const { instance } = await WebAssembly.instantiate(await (await fetch('media-native.wasm')).arrayBuffer(), go.importObject); go.run(instance).catch(error => console.error(error.stack)); })();
</script>` }))
  await page.goto('http://127.0.0.1:3093/media-proof.html')
  await page.waitForFunction(() => window.genuiNative, null, { timeout: 120000 })
  for (const type of ['video', 'audio']) {
    const src = type === 'video' ? 'assets/sample.mp4' : 'assets/sample.wav'
    const planned = playerPlan.find(entry => entry.type === type)
    const pt = p => ({ x: p.X ?? p.x, y: p.Y ?? p.y })
    await page.evaluate(({ type, src, spec }) => {
      const host = document.getElementById('probe'); delete host.dataset.ready
      const result = genuiNative.mount('probe', JSON.stringify(spec || { items: [{ type, src, loop: true, aspectRatio: '16:9' }] }))
      if (result !== 'mounted') throw Error(result)
    }, { type, src, spec: planned?.spec })
    await page.waitForFunction(() => document.getElementById('probe').dataset.ready === 'true')
    await page.locator('#probe').screenshot({ path: path.join(output, `${type}-before.png`) })
    const mediaCount = await page.evaluate(() => mediaProof.elements.length)
    const playPoint = planned ? pt(planned.play) : { x: 58, y: type === 'video' ? 382 : 42 }
    await page.locator('#probe canvas').click({ position: playPoint })
    await page.waitForFunction(() => mediaProof.elements.some(element => !element.paused && element.readyState >= 2 && element.currentTime > 0.2))
    await page.waitForFunction(() => mediaProof.rms() > 0.0001)
    const initial = await page.evaluate(() => { const element = mediaProof.elements.at(-1); return { position: element.currentTime, duration: element.duration, muted: element.muted, ready: element.readyState, width: element.videoWidth, height: element.videoHeight, rms: mediaProof.rms(), frame: mediaProof.frame() } })
    assert.equal(initial.muted, false, `${type}: playback must include actual sound`)
    assert.ok(initial.rms > 0.0001, `${type}: decoded audio must contain nonzero samples`)
    if (type === 'video') {
      assert.equal(initial.width, 480); assert.equal(initial.height, 260)
      assert.ok(initial.frame.colored > 10000, `actual MP4 pixels missing: ${JSON.stringify(initial.frame)}`)
      await page.waitForFunction(start => mediaProof.elements.at(-1).currentTime > start.position + 0.5 && mediaProof.frame().hash !== start.hash, { position: initial.position, hash: initial.frame.hash })
      const nextFrame = await page.evaluate(() => mediaProof.frame())
      assert.notEqual(nextFrame.hash, initial.frame.hash, 'MP4 canvas picture must change with the decoder clock')
    }
    await page.locator('#probe').screenshot({ path: path.join(output, `${type}-playing.png`) })
    await page.locator('#probe canvas').click({ position: playPoint })
    await page.waitForFunction(() => mediaProof.elements.at(-1).paused)
    const paused = await page.evaluate(() => mediaProof.elements.at(-1).currentTime)
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    assert.equal(await page.evaluate(() => mediaProof.elements.at(-1).currentTime), paused, `${type}: native pause must stop the clock`)
    assert.equal(await page.locator('#probe video,#probe audio').count(), 0, 'HTML media must not replace the native controls')
    if (planned) {
      await page.locator('#probe canvas').click({ position: pt(planned.volume) })
      await page.waitForFunction(() => document.querySelectorAll('#probe canvas').length === 1)
      await page.waitForTimeout(200)
      await page.locator('#probe canvas').click({ position: pt(planned.mute) })
      await page.waitForFunction(() => mediaProof.elements.at(-1).muted === true)
      await page.keyboard.press('Escape')
      await page.locator('#probe canvas').click({ position: pt(planned.volume) })
      await page.waitForTimeout(200)
      await page.locator('#probe canvas').click({ position: pt(planned.mute) })
      await page.waitForFunction(() => mediaProof.elements.at(-1).muted === false)
      await page.keyboard.press('Escape')
    }
    await page.evaluate(() => genuiNative.unmount('probe'))
    const released = await page.evaluate(() => { const element = mediaProof.elements.at(-1); return { paused: element.paused, src: element.getAttribute('src'), canvases: document.querySelectorAll('#probe canvas').length } })
    assert.equal(released.paused, true); assert.equal(released.src, null); assert.equal(released.canvases, 0)
    rows.push({ type, src, ...initial, paused, released })
    console.log(`PASS ${type}: actual decoded ${initial.width}x${initial.height}, RMS ${initial.rms}, native play/pause and cleanup`)
  }
  assert.equal(errors.length, 0, errors.join('\n'))
} finally {
  const trace = await page.evaluate(() => window.mediaProof && ({ events: mediaProof.events, playCalls: mediaProof.playCalls }))
  await fs.writeFile(path.join(output, 'results.json'), JSON.stringify({ rows, errors, warnings, trace }, null, 2))
  await browser.close()
}
