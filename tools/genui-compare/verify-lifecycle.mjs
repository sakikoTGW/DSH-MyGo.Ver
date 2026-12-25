import { chromium } from '../../.tmp/genui-test/node_modules/playwright-core/index.mjs'
import fs from 'node:fs/promises'
import path from 'node:path'
import assert from 'node:assert/strict'

// Run only the browser backend's lifecycle regression, without the 65-row app.
// Build: GOOS=js GOARCH=wasm go test -c -o .tmp/genui-lifecycle.test.wasm ./internal/web
const wasm = path.resolve(process.env.LIFECYCLE_WASM || '.tmp/genui-lifecycle.test.wasm')
const output = path.resolve('.tmp/genui-lifecycle-proof')
await fs.mkdir(output, { recursive: true })
const browser = await chromium.launch({ executablePath: 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe', headless: true, args: ['--enable-webgl', '--ignore-gpu-blocklist', '--enable-unsafe-swiftshader'] })
const page = await browser.newPage({ viewport: { width: 320, height: 240 } })
const errors = [], warnings = [], log = []
page.on('pageerror', error => errors.push(error.stack || error.message))
page.on('console', message => {
  log.push(message.text())
  if (message.type() === 'error') errors.push(message.text())
  if (message.type() === 'warning') warnings.push(message.text())
})
let result
try {
  await page.route('**/lifecycle.test.wasm', route => route.fulfill({ path: wasm, contentType: 'application/wasm' }))
  await page.route('**/lifecycle-proof.html', route => route.fulfill({ contentType: 'text/html', body: `<!doctype html><meta charset="utf-8"><title>MyGo browser lifecycle regression</title><style>html,body{margin:0;width:100%;height:100%}</style><script src="wasm_exec.js"></script><script>
window.lifecycleContexts = [];
const getContext = HTMLCanvasElement.prototype.getContext;
HTMLCanvasElement.prototype.getContext = function(kind, ...args) {
  const context = getContext.call(this, kind, ...args);
  if (kind === 'webgl2' && context && !lifecycleContexts.includes(context)) lifecycleContexts.push(context);
  return context;
};
(async () => {
  const go = new Go();
  go.argv = ['web.test', '-test.run=^TestSurfaceCloseReleasesBrowserResources$', '-test.v'];
  go.exit = code => { window.lifecycleExit = code; };
  const bytes = await (await fetch('lifecycle.test.wasm')).arrayBuffer();
  const {instance} = await WebAssembly.instantiate(bytes, go.importObject);
  await go.run(instance);
  // Deliver queued context-loss events after Go's callbacks were released.
  await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
  window.lifecycleResult = { exit: window.lifecycleExit, contexts: lifecycleContexts.length,
    active: lifecycleContexts.filter(context => !context.isContextLost()).length,
    windows: document.querySelectorAll('.mygo-window').length };
})().catch(error => { console.error(error.stack); window.lifecycleResult = { error: error.stack }; });
</script>` }))
  await page.goto('http://127.0.0.1:3093/lifecycle-proof.html')
  await page.waitForFunction(() => window.lifecycleResult, null, { timeout: 120000 })
  result = await page.evaluate(() => window.lifecycleResult)
  assert.equal(result.exit, 0, JSON.stringify(result))
  assert.equal(result.contexts, 64, 'must exercise actual WebGL contexts')
  assert.equal(result.active, 0, 'all closed canvases must lose their contexts')
  assert.equal(result.windows, 0, 'all closed window elements must be removed')
  assert.equal(errors.length, 0, errors.join('\n'))
  assert.equal(warnings.filter(text => /Too many active WebGL contexts/.test(text)).length, 0, warnings.join('\n'))
  console.log('PASS 64 real browser window lifecycles, 0 active contexts, 0 callback errors')
} finally {
  await fs.writeFile(path.join(output, 'results.json'), JSON.stringify({ result, errors, warnings, log }, null, 2))
  await browser.close()
}
