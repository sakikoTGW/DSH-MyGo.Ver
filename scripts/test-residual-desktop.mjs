#!/usr/bin/env node
// Native residual acceptance. This script is intentionally opt-in: it starts the
// desktop only when lead invokes it while holding the GUI/build lock.
import assert from 'node:assert/strict'
import { spawn, spawnSync } from 'node:child_process'
import { closeSync, existsSync, mkdirSync, mkdtempSync, openSync, readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { inflateSync } from 'node:zlib'
import { seedProfile } from './fixtures/fake-profile.mjs'

const root = fileURLToPath(new URL('..', import.meta.url))
const args = process.argv.slice(2)
const value = name => { const i = args.indexOf(name); return i >= 0 ? args[i + 1] : undefined }
const supported = new Set(['--mode', '--runtime', '--driver', '--app', '--evidence', '--seed'])
for (let i = 0; i < args.length; i += 2) assert.ok(supported.has(args[i]) && args[i + 1] !== undefined, 'Unknown or incomplete option: ' + args[i])
const mode = value('--mode') ?? 'residual'
const runtimeArg = value('--runtime') ?? process.env.DSH_MYGO_RUNTIME_ROOT
if (!runtimeArg) throw new Error('Pass --runtime <installed DSH runtime>')
const runtime = path.resolve(runtimeArg)
const driver = path.resolve(value('--driver') ?? path.join(root, '.research', 'windows-probe', 'mygo-automation.exe'))
const app = path.resolve(value('--app') ?? path.join(root, '.research', 'builds', 'ui-audit-automation.exe'))
const evidence = path.resolve(value('--evidence') ?? path.join(root, '.research', 'residual-evidence'))
if (!existsSync(runtime)) throw new Error('Missing DSH runtime: ' + runtime)
for (const file of [driver, app]) assert.ok(existsSync(file), 'Missing executable: ' + file)
mkdirSync(evidence, { recursive: true })
const scratch = mkdtempSync(path.join(root, '.research', 'residual-desktop-'))
const state = path.join(scratch, 'state')
const project = path.join(scratch, 'project')
const socket = path.join(scratch, 'app.sock')
mkdirSync(state, { recursive: true })
mkdirSync(project, { recursive: true })
writeFileSync(path.join(state, 'client-preferences.json'), JSON.stringify({ theme: 'light', locale: 'zh-CN' }) + '\n')
writeFileSync(path.join(project, 'README.md'), '# residual acceptance\n')
const systemKeys = new Set(['PATH', 'PATHEXT', 'SYSTEMROOT', 'WINDIR', 'COMSPEC', 'SYSTEMDRIVE', 'NUMBER_OF_PROCESSORS'])
const env = {
  ...Object.fromEntries(Object.entries(process.env).filter(([key]) => systemKeys.has(key.toUpperCase()))),
  TEMP: path.join(scratch, 'tmp'), TMP: path.join(scratch, 'tmp'),
  HOME: path.join(scratch, 'home'), USERPROFILE: path.join(scratch, 'home'),
  APPDATA: path.join(scratch, 'appdata'), LOCALAPPDATA: path.join(scratch, 'cache'),
  MYGO_AUTOMATION: socket, MYGO_AUTOMATION_SESSION: 'residual-desktop',
  ...(mode !== 'welcome' ? { DEEPSEEK_API_KEY: 'mygo-residual-fixture-not-a-real-key' } : {}),
  ...(mode === 'welcome' ? { DSH_MYGO_AUTOMATION_FIRST_RUN: '1' } : {}),
}
for (const dir of [env.TEMP, env.HOME, env.APPDATA, env.LOCALAPPDATA]) mkdirSync(dir, { recursive: true })
seedProfile(env.HOME)
let fixture = null
if (mode !== 'welcome') {
  const seed = path.resolve(value('--seed') ?? path.join(root, '.cache', 'resume-desktop', 'native-ui-seed.exe'))
  assert.ok(existsSync(seed), 'Build the native-ui-seed fixture before running residual acceptance')
  const seedLog = path.join(evidence, 'seed.log'), fd = openSync(seedLog, 'w')
  let result
  try { result = spawnSync(seed, ['--runtime', runtime, '--state', state, '--project', project, '--node', process.execPath], { cwd: root, env, timeout: 120_000, windowsHide: true, stdio: ['ignore', fd, fd] }) } finally { closeSync(fd) }
  if (result.error) throw result.error
  assert.equal(result.status, 0, 'Real SDK session fixture failed: ' + readFileSync(seedLog, 'utf8'))
  fixture = JSON.parse(readFileSync(seedLog, 'utf8').trim())
}
writeFileSync(path.join(evidence, 'run.json'), JSON.stringify({ app, runtime, driver, mode, scratch, state, project, fixture }, null, 2))
const desktopLog = path.join(scratch, 'desktop.log')
const out = path.join(scratch, 'driver.out')
const err = path.join(scratch, 'driver.err')
const launchArgs = ['-runtime', runtime, '-state', state, '-node', process.execPath, '-use-provider-env']
if (mode !== 'welcome') launchArgs.splice(4, 0, '-project', project)
const logFd = openSync(desktopLog, 'a')
const child = spawn(app, launchArgs, { cwd: root, env, stdio: ['ignore', logFd, logFd], windowsHide: false })
closeSync(logFd)
const run = (...command) => {
  const o = openSync(out, 'w'), e = openSync(err, 'w')
  try {
    const result = spawnSync(driver, [...command, '--session', path.basename(scratch)], { cwd: root, env, windowsHide: true, timeout: 60_000, stdio: ['ignore', o, e] })
    if (result.error) throw result.error
    const stdout = readFileSync(out, 'utf8'), stderr = readFileSync(err, 'utf8')
    if (result.status !== 0) throw new Error(command.join(' ') + ' failed (' + result.status + ')\n' + stderr + stdout)
    return stdout
  } finally { closeSync(o); closeSync(e) }
}
const snapshot = () => JSON.parse(run('snapshot', '--json')).nodes
const wait = async (predicate, description, timeout = 30_000) => {
  const until = Date.now() + timeout
  let lastNodes = []
  while (Date.now() < until) {
    if (child.exitCode !== null) throw new Error(description + ': desktop exited ' + child.exitCode)
    lastNodes = snapshot()
    const result = predicate(lastNodes)
    if (result) return result
    await new Promise(resolve => setTimeout(resolve, 120))
  }
  writeFileSync(path.join(evidence, 'wait-failure.json'), JSON.stringify({ description, nodes: lastNodes }, null, 2))
  throw new Error('Timed out waiting for ' + description)
}
const nodeLabel = (nodes, text, role) => nodes.find(node => node.label === text && (!role || node.role === role))
const click = async (text, role) => {
  const node = await wait(nodes => nodes.find(node => node.label === text && (!role || node.role === role) &&
    node.id !== undefined && node.actions?.includes('press') && !node.states?.includes('disabled')), text + ' control')
  run('click', 'id=' + node.id, '--settle', '--timeout', '3s')
  return node
}
const screenshot = async name => {
  const file = path.join(evidence, name + '.png')
  for (let attempt = 0; ; attempt++) {
    try { run('screenshot', file); break }
    catch (error) {
      writeFileSync(path.join(evidence, name + '.windows.json'), run('windows', '--json'))
      if (!String(error.message).includes('content has no size') || attempt >= 19) throw error
      await new Promise(resolve => setTimeout(resolve, 100))
    }
  }
  const windows = JSON.parse(run('windows', '--json')).windows
  const viewport = windows.find(window => window.kind === 'content' && window.visible).contentBounds
  writeFileSync(file.replace(/\.png$/, '.snapshot.json'), JSON.stringify({ nodes: snapshot(), viewport }, null, 2) + '\n')
  return file
}
const bounds = (nodes, text) => {
  const node = nodeLabel(nodes, text)
  assert.ok(node, 'missing node ' + text)
  return node.bounds
}
function decodePNG(file) {
  const data = readFileSync(file)
  assert.equal(data.toString('hex', 0, 8), '89504e470d0a1a0a', 'not PNG: ' + file)
  let width, height, depth, type, compressed = Buffer.alloc(0), offset = 8
  while (offset < data.length) {
    const length = data.readUInt32BE(offset); const kind = data.toString('ascii', offset + 4, offset + 8)
    const chunk = data.subarray(offset + 8, offset + 8 + length); offset += length + 12
    if (kind === 'IHDR') { width = chunk.readUInt32BE(0); height = chunk.readUInt32BE(4); depth = chunk[8]; type = chunk[9] }
    if (kind === 'IDAT') compressed = Buffer.concat([compressed, chunk])
    if (kind === 'IEND') break
  }
  assert.equal(depth, 8, 'only 8-bit screenshots are supported')
  assert.ok(type === 2 || type === 6, 'expected RGB or RGBA screenshot')
  const channels = type === 6 ? 4 : 3
  const raw = inflateSync(compressed); const stride = width * channels; const pixels = Buffer.alloc(height * stride); let source = 0
  const paeth = (a, b, c) => { const p = a + b - c; const pa = Math.abs(p - a), pb = Math.abs(p - b), pc = Math.abs(p - c); return pa <= pb && pa <= pc ? a : pb <= pc ? b : c }
  for (let y = 0; y < height; y++) {
    const filter = raw[source++]; const line = raw.subarray(source, source + stride); source += stride; const row = pixels.subarray(y * stride, (y + 1) * stride); const prior = y ? pixels.subarray((y - 1) * stride, y * stride) : undefined
    for (let x = 0; x < stride; x++) { const left = x >= channels ? row[x - channels] : 0; const up = prior ? prior[x] : 0; const upperLeft = prior && x >= channels ? prior[x - channels] : 0; const rawByte = line[x]; row[x] = filter === 0 ? rawByte : filter === 1 ? rawByte + left & 255 : filter === 2 ? rawByte + up & 255 : filter === 3 ? rawByte + Math.floor((left + up) / 2) & 255 : filter === 4 ? rawByte + paeth(left, up, upperLeft) & 255 : (() => { throw new Error('unsupported PNG filter ' + filter) })() }
  }
  return { width, height, pixel(x, y) { assert.ok(x >= 0 && y >= 0 && x < width && y < height); const i = y * stride + x * channels; return [pixels[i], pixels[i + 1], pixels[i + 2], channels === 4 ? pixels[i + 3] : 255] } }
}
const near = (actual, expected, tolerance = 12) => actual.length >= expected.length && expected.every((value, i) => Math.abs(actual[i] - value) <= tolerance)
const hoverCard = nodes => nodes.find(node => node.role === 'popup' && node.bounds?.x > 250 &&
  nodes.some(child => child.parent === node.id && child.role === 'text' && child.label === fixture.title))
const assertCardSurface = file => {
  const image = decodePNG(file); const { nodes, viewport } = JSON.parse(readFileSync(file.replace(/\.png$/, '.snapshot.json'), 'utf8'))
  const card = hoverCard(nodes)
  assert.ok(card, 'hover card was not visible in snapshot')
  const x = Math.min(image.width - 1, Math.max(0, Math.round((card.bounds.x + 8) * image.width / viewport.width)))
  const y = Math.min(image.height - 1, Math.max(0, Math.round((card.bounds.y + 8) * image.height / viewport.height)))
  const color = image.pixel(x, y)
  assert.ok(near(color, [44, 44, 46]), 'hover card surface at ' + x + ',' + y + ' was ' + color + ', want #2c2c2e')
}
async function checkSettings() {
  await click('账号菜单', 'button')
  await click('设置', 'button')
  await click('通用设置', 'button')
  const nodes = await wait(list => nodeLabel(list, '显示代码工作视图') ? list : null, 'settings general rows')
  const labels = ['权限', '语言', '外观', '字号大小', '工作步骤展示', '工作步骤收起时机', '收起后显示的回复', '显示代码工作视图']
  const rows = labels.map(label => bounds(nodes, label))
  // Compare title positions: the centered language label and theme-card title
  // have different offsets from their row dividers in the official reference.
  const expectedDip = [83.3, 66.7, 146.7, 76.7, 76.7, 76, 74.7]
  for (let i = 1; i < rows.length; i++) assert.ok(Math.abs((rows[i].y - rows[i - 1].y) - expectedDip[i - 1]) <= 8, 'settings row gap ' + labels[i - 1] + '→' + labels[i] + ' = ' + (rows[i].y - rows[i - 1].y).toFixed(1))
  await click('浅色', 'toggleButton')
  await screenshot('settings-general-light')
  await click('关闭', 'button')
}
async function checkHover() {
  const nodes = await wait(list => list.find(node => node.role === 'treeItem' && node.label?.includes(fixture.title) && node.bounds?.x < 320 && node.bounds?.height >= 28), 'real SDK sidebar session row')
  run('pointer', 'move', String(Math.round(nodes.bounds.x + nodes.bounds.width / 2)), String(Math.round(nodes.bounds.y + nodes.bounds.height / 2)), '--settle', '--timeout', '3s')
  await new Promise(resolve => setTimeout(resolve, 1_000))
  await wait(list => hoverCard(list), 'named session hover popup')
  const shot = await screenshot('sidebar-hover-light')
  assertCardSurface(shot)
  run('pointer', 'move', '8', '8', '--settle', '--timeout', '3s')
}
async function checkPlugins() {
  await click('插件')
  await wait(list => nodeLabel(list, '添加插件', 'button'), 'plugin toolbar')
  await screenshot('plugins-toolbar-idle')
  await click('添加插件')
  await wait(list => nodeLabel(list, '包名或地址'), 'primary add install dialog')
  await screenshot('plugins-toolbar-primary-install')
  await click('关闭', 'button')
  await click('选择添加插件方式')
  assert.ok(run('snapshot', '--json').includes('安装第三方插件'), 'toolbar add menu lacks third-party install')
  await click('安装第三方插件', 'menuItem')
  await wait(list => nodeLabel(list, '包名或地址'), 'menu add install dialog')
  await screenshot('plugins-toolbar-menu-install')
  await click('关闭', 'button')
}
async function checkWelcome() {
  await wait(list => (nodeLabel(list, '登录', 'button') || nodeLabel(list, 'Sign in', 'button')), 'welcome page')
  const shot = await screenshot('welcome-light')
  const image = decodePNG(shot)
  const { viewport } = JSON.parse(readFileSync(shot.replace(/\.png$/, '.snapshot.json'), 'utf8'))
  const nodes = snapshot(); const primary = nodeLabel(nodes, '登录', 'button') || nodeLabel(nodes, 'Sign in', 'button')
  assert.ok(primary && primary.bounds.width >= 220 && primary.bounds.height >= 40, 'welcome primary button is not 240x44 class geometry')
  const x = Math.round((primary.bounds.x + 12) * image.width / viewport.width)
  const y = Math.round((primary.bounds.y + 22) * image.height / viewport.height)
  const first = image.pixel(x, y)
  assert.ok(near(first, [53, 54, 56]), 'welcome light primary fill is ' + first + ', want #353638')
  const caption = image.pixel(Math.round(700 * image.width / viewport.width), Math.round(20 * image.height / viewport.height))
  const page = image.pixel(Math.round(700 * image.width / viewport.width), Math.round(100 * image.height / viewport.height))
  assert.ok(near(caption, page, 2), 'welcome caption/page seam ' + caption + ' vs ' + page)
  assert.ok(near(caption, [255, 255, 255], 3), 'welcome light tint is ' + caption + ', want white')
}
async function main() {
  const until = Date.now() + 30_000
  while (true) {
    try { run('open', '--socket', socket); break }
    catch (error) { if (Date.now() >= until) throw error; await new Promise(resolve => setTimeout(resolve, 150)) }
  }
  const windowDeadline = Date.now() + 30_000
  let windows = ''
  for (;;) {
    windows = run('windows')
    if (windows.includes('[content]') && windows.includes('DSH-MyGo')) break
    if (child.exitCode !== null || child.signalCode !== null) throw new Error('desktop exited during startup: ' + (child.exitCode ?? child.signalCode) + '\n' + windows)
    if (Date.now() >= windowDeadline) throw new Error('Timed out waiting for desktop content window\n' + windows)
    await new Promise(resolve => setTimeout(resolve, 150))
  }
  const content = JSON.parse(run('windows', '--json')).windows.find(window => window.kind === 'content' && window.visible)
  assert.ok(content, 'desktop content window was not available')
  run('window', String(content.id))
  if (content.contentBounds.width <= 0 || content.contentBounds.height <= 0) {
    const activation = spawnSync('powershell.exe', ['-NoProfile', '-ExecutionPolicy', 'Bypass', '-File',
      path.join(root, 'scripts', 'activate-sidebar-acceptance-window.ps1'), '-TargetProcessId', String(child.pid)],
      { cwd: root, env, encoding: 'utf8', windowsHide: true, timeout: 30_000 })
    writeFileSync(path.join(evidence, 'window-activation.json'), JSON.stringify({ before: content, status: activation.status, stdout: activation.stdout, stderr: activation.stderr }, null, 2))
    if (activation.error) throw activation.error
    assert.equal(activation.status, 0, 'Could not restore the owned minimized acceptance window: ' + activation.stderr)
  }
  if (mode === 'welcome') await checkWelcome()
  else {
    await wait(nodes => nodes.some(node => node.role === 'treeItem' && node.label?.includes(fixture.title)), 'durable workspace session loaded')
    writeFileSync(path.join(evidence, 'workspace-ready.snapshot.json'), JSON.stringify({ nodes: snapshot() }, null, 2))
    await screenshot('workspace-ready')
    await checkSettings(); await checkHover(); await checkPlugins()
  }
  // Ctrl+W closes the active Plugins tab; quit through the application's menu.
  if (mode === 'welcome') run('key', 'Ctrl+W', '--settle', '--timeout', '3s')
  else {
    await click('应用')
    try { await click('退出') }
    catch (error) { if (!String(error.message).includes('no_window:') && !String(error.message).includes('cannot reach the app')) throw error }
  }
  await new Promise((resolve, reject) => {
    if (child.exitCode !== null) return resolve()
    const guard = setTimeout(() => reject(new Error('Desktop did not exit after its quit command')), 20_000)
    child.once('exit', () => { clearTimeout(guard); resolve() })
  })
  assert.equal(child.exitCode, 0, 'desktop exited cleanly')
  console.log(JSON.stringify({ mode, evidence, assertions: mode === 'welcome' ? ['welcome geometry', 'light primary #353638', 'caption/page tint seam'] : ['settings row rhythm', 'light hover #2c2c2e', 'plugin primary install', 'plugin menu install'] }, null, 2))
}
main().catch(async error => { console.error(error.stack ?? error); try { await screenshot('failure') } catch (captureError) { console.error('Failure capture:', captureError.message) } try { run('key', 'Ctrl+W', '--settle', '--timeout', '3s') } catch {} if (child.exitCode === null) child.kill(); process.exitCode = 1 })
