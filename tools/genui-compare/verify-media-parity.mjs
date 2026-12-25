import { chromium } from '../../.tmp/genui-test/node_modules/playwright-core/index.mjs'
import fs from 'node:fs/promises'
import path from 'node:path'
import assert from 'node:assert/strict'

const selected = process.env.GENUI_MEDIA_SCREENS?.split(',')
const plan = JSON.parse(await fs.readFile('.tmp/genui-media-parity-plan.json', 'utf8')).filter(s => !selected || selected.includes(s.name))
assert.ok(plan.length, 'no media browser scenarios selected')
const output = path.resolve(process.env.GENUI_MEDIA_PROOF_DIR || '.tmp/genui-media-parity-browser-proof')
await fs.mkdir(output, { recursive: true })
const browser = await chromium.launch({ executablePath: 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe', headless: true, args: ['--enable-webgl', '--ignore-gpu-blocklist', '--enable-unsafe-swiftshader'] })
const page = await browser.newPage({ viewport: { width: 860, height: 1080 }, deviceScaleFactor: 1 })
const errors = [], warnings = [], results = []
page.on('pageerror', e => errors.push(e.stack || e.message))
page.on('console', m => { if (m.type() === 'error') errors.push(m.text()); else if (m.type() === 'warning') warnings.push(m.text()) })
page.on('requestfailed', r => errors.push(`${r.url()}: ${r.failure()?.errorText}`))
try {
  await page.route('**/media-native.wasm', route => route.fulfill({ path: path.resolve(process.env.GENUI_MEDIA_WASM || '.tmp/genui-media-native.wasm'), contentType: 'application/wasm' }))
  await page.route('**/media-parity.html', route => route.fulfill({ contentType: 'text/html', body: `<!doctype html><meta charset=utf-8><style>html,body{margin:0;background:#e8ebf0}#probe{position:relative;background:white}</style><div id=probe></div><script src=wasm_exec.js></script><script>
const getContext=HTMLCanvasElement.prototype.getContext;
HTMLCanvasElement.prototype.getContext=function(type,opts){return getContext.call(this,type,type==='webgl2'?{...opts,preserveDrawingBuffer:true}:opts)};
window.frameProof=function(){const c=document.querySelector('#probe canvas');if(!c)return null;const gl=c.getContext('webgl2'),p=new Uint8Array(c.width*c.height*4);gl.readPixels(0,0,c.width,c.height,gl.RGBA,gl.UNSIGNED_BYTE,p);let hash=2166136261,red=0,blue=0,green=0,dark=0;for(let i=0;i<p.length;i+=4){hash=Math.imul(hash^p[i],16777619)>>>0;hash=Math.imul(hash^p[i+1],16777619)>>>0;hash=Math.imul(hash^p[i+2],16777619)>>>0;if(p[i]>180&&p[i+1]<50&&p[i+2]<50)red++;if(p[i+2]>180&&p[i]<50&&p[i+1]<50)blue++;if(p[i+1]>p[i]+8&&p[i+1]>p[i+2]+8)green++;if(p[i]+p[i+1]+p[i+2]<400&&p[i+3])dark++}return{hash,red,blue,green,dark,width:c.width,height:c.height}};
window.syntaxProof=function(checks){const c=document.querySelector('#probe canvas');if(!c)return [];const gl=c.getContext('webgl2');return checks.map(check=>{const x=Math.max(0,Math.floor(check.X)),y=Math.max(0,Math.floor(check.Y)),w=Math.min(c.width-x,Math.ceil(check.W)),h=Math.min(c.height-y,Math.ceil(check.H));const p=new Uint8Array(w*h*4);gl.readPixels(x,c.height-y-h,w,h,gl.RGBA,gl.UNSIGNED_BYTE,p);let pixels=0;for(let i=0;i<p.length;i+=4)if(p[i+3]&&Math.abs(p[i]-check.color[0])<=2&&Math.abs(p[i+1]-check.color[1])<=2&&Math.abs(p[i+2]-check.color[2])<=2)pixels++;return{...check,pixels}})};
(async()=>{const go=new Go();const{instance}=await WebAssembly.instantiate(await(await fetch('media-native.wasm')).arrayBuffer(),go.importObject);go.run(instance).catch(e=>console.error(e.stack))})();
</script>` }))
  await page.goto('http://127.0.0.1:3093/media-parity.html')
  await page.waitForFunction(() => window.genuiNative, null, { timeout: 120000 })
  for (const scenario of plan) {
    await page.evaluate(s => {
      const host = document.getElementById('probe'); host.style.width = `${s.Width}px`; host.style.height = `${s.Height}px`; delete host.dataset.ready
      const result = genuiNative.mount('probe', JSON.stringify(s.spec)); if (result !== 'mounted') throw Error(result)
    }, scenario)
    await page.waitForFunction(() => document.getElementById('probe').dataset.ready === 'true' && frameProof()?.dark > 10)
    if (scenario.syntax?.length) {
      try {
        await page.waitForFunction(checks => syntaxProof(checks).every(check => check.pixels >= check.minPixels), scenario.syntax)
      } catch (error) {
        const diagnostic = await page.evaluate(checks => ({ checks: syntaxProof(checks), frame: frameProof(), inspect: JSON.parse(genuiNative.inspect()).probe, highlight: window.__genuiHighlightAdapter ? { stage: __genuiHighlightAdapter.stage, error: __genuiHighlightAdapter.error, metrics: __genuiHighlightAdapter.metrics } : undefined }), scenario.syntax)
        await fs.writeFile(path.join(output, `${scenario.name}-syntax-failure.json`), JSON.stringify(diagnostic, null, 2))
        await page.locator('#probe').screenshot({ path: path.join(output, `${scenario.name}-syntax-failure.png`) })
        console.error(JSON.stringify(diagnostic))
        throw error
      }
    }
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    let before = await page.evaluate(() => frameProof())
    const initial = before
    const syntax = scenario.syntax?.length ? await page.evaluate(checks => syntaxProof(checks), scenario.syntax) : undefined
    if (syntax) for (const check of syntax) assert.ok(check.pixels >= check.minPixels, `${scenario.name}: missing native syntax ${JSON.stringify(check)}`)
    if (scenario.name.startsWith('compare') || scenario.name === 'gallery') assert.ok(before.red > 1000 && before.blue > 1000, `${scenario.name}: actual red/blue source pixels missing ${JSON.stringify(before)}`)
    if (scenario.name === 'schedule') assert.ok(before.green > 1000, `schedule: protocol HSL color missing from actual native pixels ${JSON.stringify(before)}`)
    await page.locator('#probe').screenshot({ path: path.join(output, `${scenario.name}-00-initial.png`) })
    const steps = []
    results.push({ name: scenario.name, initial, syntax, steps })
    for (let i = 0; i < scenario.steps.length; i++) {
      const step = scenario.steps[i]
      console.log(`${scenario.name}: ${i + 1}/${scenario.steps.length} ${step.kind} ${step.name}`)
      if (step.kind === 'click') await page.locator('#probe canvas').click({ position: { x: step.X, y: step.Y } })
      else await page.keyboard.press(step.key)
      if (step.action) await page.waitForFunction(id => JSON.parse(genuiNative.inspect()).probe.lastAction?.ID === id, step.action)
      if (step.changed) await page.waitForFunction(hash => frameProof()?.hash !== hash, before.hash)
      await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
      const frame = await page.evaluate(() => frameProof())
      const inspect = await page.evaluate(() => JSON.parse(genuiNative.inspect()).probe)
      if (step.action) {
        assert.equal(inspect.lastAction.ID, step.action)
        const expected = scenario.name === 'schedule' ? { type: 'schedule', group: 'Monday', label: 'Design', start: '09:00', end: '11:00' } : { type: 'gantt', group: 'Team', label: 'Late', start: '2026-12-29', end: '2026-12-30' }
        assert.deepEqual(inspect.lastAction.Value, expected)
      }
      await page.locator('#probe').screenshot({ path: path.join(output, `${scenario.name}-${String(i+1).padStart(2,'0')}.png`) })
      steps.push({ ...step, frame, action: step.action ? inspect.lastAction : undefined })
      before = frame
    }
    await page.evaluate(() => genuiNative.unmount('probe'))
    assert.equal(await page.locator('#probe canvas').count(), 0)
    console.log(`PASS ${scenario.name}: ${steps.length} real native pointer/key operations`)
  }
  assert.equal(errors.length, 0, errors.join('\n'))
} finally {
  await fs.writeFile(path.join(output, 'results.json'), JSON.stringify({ results, errors, warnings }, null, 2))
  await browser.close()
}
