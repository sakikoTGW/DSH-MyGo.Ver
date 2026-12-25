// node design/release/render-showcase.mjs [path-to-Edge-or-Chrome]
import { execFileSync } from 'node:child_process'
import { mkdtempSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
const browser = process.argv[2] || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const session = mkdtempSync(join(tmpdir(), 'mygo-showcase-'))
for (const mode of ['day', 'night']) {
  const input = new URL('showcase.html?' + mode, import.meta.url)
  const output = fileURLToPath(new URL('showcase-' + mode + '.png', import.meta.url))
  execFileSync(browser, ['--headless=new','--no-first-run','--disable-extensions','--disable-background-networking',
    '--user-data-dir=' + join(session, mode),'--hide-scrollbars','--disable-gpu','--force-device-scale-factor=1',
    '--default-background-color=00000000','--window-size=1680,1090','--screenshot='+output,input.href],
    {windowsHide:true,stdio:'ignore'})
}