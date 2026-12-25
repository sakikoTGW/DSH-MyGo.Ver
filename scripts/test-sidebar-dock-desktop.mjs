#!/usr/bin/env node
// Native sidebar acceptance. Run under ops/build-lock.ps1's gui lock.
// Every gesture uses the native automation socket; snapshots and screenshots
// cover fullscreen, split, reorder, float, restart and session isolation.
import assert from 'node:assert/strict'
import { spawn, spawnSync } from 'node:child_process'
import { closeSync, existsSync, mkdirSync, mkdtempSync, openSync, readFileSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:http'
import path from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { fileURLToPath } from 'node:url'
import { seedProfile } from './fixtures/fake-profile.mjs'

const root = fileURLToPath(new URL('..', import.meta.url))
const args = process.argv.slice(2)
const option = name => { const i = args.indexOf(name); return i < 0 ? undefined : args[i + 1] }
const runtime = option('--runtime') ?? process.env.DSH_MYGO_RUNTIME_ROOT
assert.ok(runtime && existsSync(runtime), 'Pass --runtime <installed DSH runtime>')
const driver = path.resolve(option('--driver') ?? path.join(root, '.research/windows-probe/mygo-automation.exe'))
const app = path.resolve(option('--app') ?? path.join(root, 'dist/DSH-MyGo-automation.exe'))
for (const file of [driver, app]) assert.ok(existsSync(file), 'Missing executable: ' + file)
const evidence = path.resolve(option('--evidence') ?? path.join(root, '.research/sidebar-dock-evidence'))
mkdirSync(evidence, { recursive: true })
const scratch = mkdtempSync(path.join(root, '.research/sidebar-dock-'))
const state = path.join(scratch, 'state'), project = path.join(scratch, 'project')
const socket = path.join(scratch, 'app.sock')
for (const dir of [state, project]) mkdirSync(dir, { recursive: true })
writeFileSync(path.join(project, 'sidebar-check.txt'), 'Sidebar document acceptance\n'.repeat(120), 'utf8')
const systemKeys = new Set(['PATH', 'PATHEXT', 'SYSTEMROOT', 'WINDIR', 'COMSPEC', 'SYSTEMDRIVE', 'NUMBER_OF_PROCESSORS'])
const env = {
  ...Object.fromEntries(Object.entries(process.env).filter(([key]) => systemKeys.has(key.toUpperCase()))),
  TEMP: path.join(scratch, 'tmp'), TMP: path.join(scratch, 'tmp'),
  HOME: path.join(scratch, 'home'), USERPROFILE: path.join(scratch, 'home'),
  APPDATA: path.join(scratch, 'appdata'), LOCALAPPDATA: path.join(scratch, 'cache'),
  MYGO_AUTOMATION: socket, MYGO_AUTOMATION_SESSION: 'sidebar-dock-acceptance',
  DEEPSEEK_API_KEY: 'sidebar-fixture-not-a-real-key',
}
for (const dir of [env.TEMP, env.HOME, env.APPDATA, env.LOCALAPPDATA]) mkdirSync(dir, { recursive: true })
seedProfile(env.HOME)
const requests = { one: 0, two: 0 }
const cookieRequests = []
const cookieValue = 'sidebar-native-cookie'
const liveReports = new Map(), liveProof = [], pageErrors = []
let liveChallenge = 0, liveInstance, liveDOMState = 0
const fixture = createServer((request, response) => {
  const target = new URL(request.url, 'http://sidebar-fixture.invalid')
  if (target.pathname === '/live-probe') {
    const instance = target.searchParams.get('instance')
    const challenge = Number(target.searchParams.get('challenge'))
    const state = Number(target.searchParams.get('state'))
    if (instance && Number.isSafeInteger(challenge) && Number.isSafeInteger(state)) liveReports.set(instance, { instance, challenge, state })
    response.writeHead(200, { 'content-type': 'application/json', 'cache-control': 'no-store' })
    response.end(JSON.stringify({ challenge: instance === liveInstance ? liveChallenge : challenge }))
    return
  }
  if (target.pathname === '/probe-error') {
    pageErrors.push(target.searchParams.get('message'))
    response.writeHead(204); response.end(); return
  }
  const name = target.pathname === '/one' ? 'one' : target.pathname === '/two' ? 'two' : null
  if (!name) { response.writeHead(404); response.end(); return }
  requests[name]++
  cookieRequests.push({ name, cookie: request.headers.cookie ?? '' })
  const headers = { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' }
  if (name === 'one') headers['set-cookie'] = [
    'sidebarNative=' + cookieValue + '; Path=/; HttpOnly; SameSite=Lax',
    'sidebarPersistent=' + cookieValue + '; Path=/; HttpOnly; SameSite=Lax; Max-Age=3600',
  ]
  response.writeHead(200, headers)
  response.end('<!doctype html><html><head><title>Sidebar fixture ' + name + '</title></head>' +
    '<body style="background:#202124;color:#eee;font:16px Segoe UI;padding:28px"><h1>Sidebar ' + name + '</h1>' +
    '<p>This page stays alive while its sidebar tab moves.</p><a style="color:#8ecbff" href="/two">Open two</a>' +
    '<p>Page state: <output id="live-state">0</output></p><script>(' + browserFixtureScript.toString() + ')()</script></body></html>')
})
function browserFixtureScript() {
  const instance = crypto.randomUUID()
  let challenge = 0
  const state = document.getElementById('live-state')
  const fail = message => fetch('/probe-error?message=' + encodeURIComponent(String(message)))
  addEventListener('error', event => fail(event.message))
  addEventListener('unhandledrejection', event => fail(event.reason))
  async function poll() {
    try {
      const response = await fetch('/live-probe?instance=' + instance + '&challenge=' + challenge + '&state=' + state.textContent, { cache: 'no-store' })
      const next = await response.json()
      if (next.challenge > challenge) {
        challenge = next.challenge
        state.textContent = String(Number(state.textContent) + 1)
      }
      setTimeout(poll, 100)
    } catch (error) { fail(error) }
  }
  poll()
}
await new Promise((resolve, reject) => { fixture.once('error', reject); fixture.listen(0, '127.0.0.1', resolve) })
const origin = 'http://127.0.0.1:' + fixture.address().port
let child
const checks = []
const geometry = {}
let sessionFixture
const sessionTransitions = []
function command(executable, commandArgs, extraEnv = {}) {
  const stdoutPath = path.join(scratch, 'command.stdout'), stderrPath = path.join(scratch, 'command.stderr')
  const stdout = openSync(stdoutPath, 'w'), stderr = openSync(stderrPath, 'w')
  let result
  try { result = spawnSync(executable, commandArgs, { cwd: root, env: { ...env, ...extraEnv }, windowsHide: true, timeout: 55_000, stdio: ['ignore', stdout, stderr] }) }
  finally { closeSync(stdout); closeSync(stderr) }
  if (result.error) throw result.error
  assert.equal(result.status, 0, executable + ' ' + commandArgs.join(' ') + '\n' + readFileSync(stderrPath, 'utf8') + readFileSync(stdoutPath, 'utf8'))
  return readFileSync(stdoutPath, 'utf8')
}
const drive = (...commandArgs) => command(driver, commandArgs)
let lastSnapshot = { nodes: [] }
const nodes = () => { lastSnapshot = JSON.parse(drive('snapshot', '--json')); return lastSnapshot.nodes }
const enabled = n => !n.states?.includes('disabled') && !n.states?.includes('offscreen')
const actionable = n => enabled(n) && n.actions?.some(a => ['press', 'focus', 'expand'].includes(a))
const panes = (tree = nodes()) => tree.filter(n => n.label?.startsWith('dock-pane-')).sort((a, b) => a.bounds.x - b.bounds.x)
const floats = (tree = nodes()) => tree.filter(n => n.label?.startsWith('dock-float-') && !n.label.startsWith('dock-float-grip-'))
const browserField = (tree = nodes()) => tree.find(n => n.label === '输入 HTTP(S) 地址' && n.role === 'textField')
async function until(check, label) {
  const deadline = Date.now() + 45_000
  for (;;) {
    if (child && child.exitCode !== null) throw new Error(label + ': desktop exited ' + child.exitCode)
    assert.deepEqual(pageErrors, [], 'fixture page scripts remain error-free')
    const found = check(nodes())
    if (found) return found
    if (Date.now() >= deadline) throw new Error('Timed out: ' + label)
    await delay(100)
  }
}
async function assertLivePage(label, fresh = false) {
  if (layoutOnly) return
  if (fresh || liveInstance === undefined) {
    const initial = await until(() => [...liveReports.values()].find(r => r.instance !== liveInstance && r.challenge === 0 && r.state === 0), label + ': fresh document baseline')
    liveInstance = initial.instance
    liveDOMState = 0
  }
  const challenge = ++liveChallenge
  const report = await until(() => {
    const latest = liveReports.get(liveInstance)
    return latest?.challenge === challenge && latest
  }, label + ': live DOM challenge')
  assert.equal(report.state, ++liveDOMState, label + ': mutable DOM state survives in the same document')
  liveProof.push({ label, ...report })
}
async function control(label, predicate = () => true) {
  return until(tree => tree.find(n => n.label === label && actionable(n) && predicate(n)), label)
}
async function click(label, predicate) {
  const n = await control(label, predicate)
  drive('click', 'id=' + n.id, '--settle', '--timeout', '5s')
  return n
}
async function activateWindow({ waitForAutomationFocus = true } = {}) {
  const activation = JSON.parse(command('powershell.exe', ['-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass',
    '-File', path.join(root, 'scripts/activate-sidebar-acceptance-window.ps1'), '-TargetProcessId', String(child.pid)]))
  try {
    writeFileSync(path.join(evidence, 'window-activation.json'), JSON.stringify(activation, null, 2) + '\n', 'utf8')
    assert.equal(activation.activated, true, 'Win32 activated the native target window')
    assert.equal(activation.foregroundHwnd, activation.targetHwnd, 'Win32 foreground HWND matches the target')
    if (waitForAutomationFocus) {
      const target = JSON.parse(drive('snapshot', '--json')).window
      await until(() => JSON.parse(drive('windows', '--json')).windows.some(window => window.id === target && window.focused), 'native target window is in the foreground')
    }
    return activation
  } catch (error) {
    restoreForeground(activation)
    throw error
  }
}
function restoreForeground(activation) {
  if (activation.previousForegroundHwnd && activation.previousForegroundHwnd !== activation.targetHwnd) {
    command('powershell.exe', ['-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', path.join(root, 'scripts/activate-sidebar-acceptance-window.ps1'), '-TargetWindowHandle', String(activation.previousForegroundHwnd)])
  }
}
async function capture(name) {
  const snapshot = JSON.parse(drive('snapshot', '--json'))
  lastSnapshot = snapshot
  const tree = snapshot.nodes
  drive('screenshot', path.join(evidence, name + '.png'))
  if (args.includes('--composited-screenshots') && ['02-browser-loaded', '05-cross-pane-and-resize', '06-floating-page', '09-restored-page-docked'].includes(name)) {
    // The capture helper verifies the real foreground HWND before and after CopyFromScreen.
    const activation = await activateWindow({ waitForAutomationFocus: false })
    try {
      command('powershell.exe', ['-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', path.join(root, 'scripts/capture-sidebar-window.ps1'), '-TargetProcessId', String(child.pid), '-Output', path.join(evidence, name + '.desktop.png')])
    } finally {
      restoreForeground(activation)
    }
  }
  writeFileSync(path.join(evidence, name + '.snapshot.json'), JSON.stringify(snapshot, null, 2) + '\n', 'utf8')
  geometry[name] = { panes: panes(tree).map(n => n.bounds), floats: floats(tree).map(n => n.bounds), fullscreen: tree.find(n => n.label === '右侧边栏全屏')?.bounds }
}
const pointerEvidence = []
const pointerScript = path.join(root, 'scripts/park-sidebar-acceptance-pointer.ps1')
async function drag(n, x, y, point) {
  const start = point ?? { x: n.bounds.x + Math.min(32, n.bounds.width / 2), y: n.bounds.y + n.bounds.height / 2 }
  const activation = await activateWindow()
  let parked, pressed = false
  try {
    parked = JSON.parse(command('powershell.exe', ['-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', pointerScript, '-TargetProcessId', String(child.pid)]))
    pressed = true
    drive('pointer', 'down', String(start.x), String(start.y), '--settle', '--timeout', '3s')
    drive('pointer', 'move', String(start.x + 10), String(start.y), '--settle', '--timeout', '3s')
    drive('pointer', 'move', String(x), String(y), '--settle', '--timeout', '3s')
    drive('pointer', 'up', String(x), String(y), '--settle', '--timeout', '3s')
    pressed = false
    const verified = JSON.parse(command('powershell.exe', ['-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', pointerScript, '-TargetProcessId', String(child.pid), '-Verify', '-ExpectedX', String(parked.x), '-ExpectedY', String(parked.y)]))
    pointerEvidence.push({ label: n.label, parked, verified })
  } finally {
    try {
      if (pressed) drive('pointer', 'up', String(x), String(y), '--settle', '--timeout', '3s')
    } finally {
      try {
        if (parked) {
          const restored = JSON.parse(command('powershell.exe', ['-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', pointerScript, '-Restore', '-ExpectedX', String(parked.x), '-ExpectedY', String(parked.y), '-RestoreX', String(parked.beforeX), '-RestoreY', String(parked.beforeY)]))
          pointerEvidence.push({ label: n.label, restored })
          writeFileSync(path.join(evidence, 'pointer-isolation.json'), JSON.stringify(pointerEvidence, null, 2) + '\n')
        }
      } finally { restoreForeground(activation) }
    }
  }
}
async function launch() {
  const fd = openSync(path.join(scratch, 'desktop.log'), 'a')
  child = spawn(app, ['-runtime', path.resolve(runtime), '-state', state, '-node', process.execPath, '-use-provider-env', '-project', project], { cwd: root, env, windowsHide: false, stdio: ['ignore', fd, fd] })
  closeSync(fd)
  const deadline = Date.now() + 60_000
  for (;;) {
    if (child.exitCode !== null) throw new Error('desktop exited during launch: ' + child.exitCode)
    try { drive('open', '--socket', socket); break } catch (error) {
      if (Date.now() >= deadline) throw error
      await delay(150)
    }
  }
  resize(1280)
  await until(tree => tree.some(n => n.role === 'textField' && n.label === '消息' && n.bounds.width > 0) && tree.some(n => n.label === '新会话' && enabled(n)), 'conversation ready at the explicit viewport size')
}
async function stop() {
  if (!child || child.exitCode !== null) return
  try { drive('close') } catch { /* A failed app may already have closed its socket. */ }
  const stopped = new Promise(resolve => child.once('exit', resolve))
  child.kill()
  await stopped
  child = undefined
}
function resize(width) {
  command('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command',
    '$ErrorActionPreference = "Stop"; Add-Type -TypeDefinition $env:DSH_SIDEBAR_WINDOW_TYPE; ' +
    '$sidebarProcess = Get-Process -Id $env:DSH_SIDEBAR_PID; if (-not [SidebarAcceptanceWindow]::MoveWindow($sidebarProcess.MainWindowHandle,20,20,[int]$env:DSH_SIDEBAR_WIDTH,820,$true)) { throw "MoveWindow failed" }'],
    { DSH_SIDEBAR_PID: String(child.pid), DSH_SIDEBAR_WIDTH: String(width),
      DSH_SIDEBAR_WINDOW_TYPE: 'using System; using System.Runtime.InteropServices; public static class SidebarAcceptanceWindow { [DllImport("user32.dll")] public static extern bool MoveWindow(IntPtr h, int x, int y, int w, int hgt, bool repaint); }' })
  drive('wait', '--settle', '--timeout', '5s')
}
async function focusComposer() {
  const n = await control('消息', n => n.role === 'textField')
  drive('focus', 'id=' + n.id, '--settle', '--timeout', '3s')
}
const workspace = () => JSON.parse(readFileSync(path.join(state, 'workspace.json'), 'utf8'))
const layoutOnly = process.argv.includes('--layout-only')
const browserTitle = layoutOnly ? '浏览器' : 'Sidebar fixture one'
const initialRequests = layoutOnly ? 0 : 1
const blockedChecks = layoutOnly ? ['Real browser navigation, content retention and explicit page restore require separate verification'] : []
async function selectSession(session) {
  const previous = workspace().projects[0].sessionId
  assert.notEqual(previous, session.id, 'a Session switch must start from a different identity')
  await focusComposer()
  drive('key', 'Ctrl+K', '--settle')
  const query = await control('查找命令', n => n.role === 'textField')
  drive('fill', 'id=' + query.id, '会话 · ', '--settle')
  const target = await until(tree => tree.find(n => n.role === 'button' && actionable(n) &&
    n.key?.replace(/^\{(.*)\}$/, '$1') === 'mygo.session.select:' + session.id), 'command for exact Session ' + session.id)
  drive('click', 'id=' + target.id, '--settle')
  await until(tree => !tree.some(n => n.label === '命令面板') && workspace().projects[0].sessionId === session.id, 'selected Session persisted: ' + session.id)
  sessionTransitions.push({ previous, selected: workspace().projects[0].sessionId, commandKey: target.key })
}
try {
  const helper = path.join(root, 'scripts/fixtures/sidebar-dock-sessions.mjs')
  for (const mode of ['create', 'verify']) command(process.execPath, [helper, '--runtime', path.resolve(runtime), '--scratch', scratch, '--mode', mode])
  sessionFixture = JSON.parse(readFileSync(path.join(scratch, 'seeded-sessions.json'), 'utf8'))
  assert.ok(sessionFixture.coldReadVerified, 'the three fixture Sessions survive a fresh SDK process')
  writeFileSync(path.join(evidence, 'session-fixture.json'), JSON.stringify(sessionFixture, null, 2) + '\n', 'utf8')
  writeFileSync(path.join(state, 'workspace.json'), JSON.stringify({ selectedPath: project, projects: [{ path: project, name: path.basename(project), sessionId: sessionFixture.sessions[0].id, draft: '' }] }, null, 2) + '\n', 'utf8')
  await launch()
  await until(() => workspace().projects[0].sessionId === sessionFixture.sessions[0].id, 'first Session saved')
  const firstSession = workspace().projects[0].sessionId
  await focusComposer()
  drive('key', 'Ctrl+Alt+B', '--settle', '--timeout', '5s')
  await until(tree => panes(tree).length === 1 && tree.some(n => n.key === 'files' && n.label === '工作区文件'), 'first open shows the start page')
  assert.ok(nodes().some(n => n.key === 'terminal' && n.label === '新建终端'), 'guide offers a new terminal')
  assert.ok(nodes().some(n => n.key === 'browser' && n.label === '浏览器'), 'guide offers the browser')
  assert.ok(!nodes().some(n => n.key === 'text' && n.label === '文档预览'), 'document preview opens from a file resource')
  await capture('00-guide-first-open')
  await click('工作区文件', n => n.key === 'files')
  await until(tree => tree.some(n => n.label === '文件' && n.role === 'button'), 'guide entry opens the files page')
  checks.push('first sidebar open shows the official start page and choosing Files replaces it')
  await capture('01-docked-files')
  const dockedWidth = panes()[0].bounds.width
  await click('新标签页', n => n.key === 'add')
  await click('浏览器', n => n.key === 'browser')
  const field = await control('输入 HTTP(S) 地址', n => n.role === 'textField')
  drive('fill', 'id=' + field.id, origin + '/one', '--settle')
  if (!layoutOnly) {
    await click('前往')
    await until(tree => requests.one === 1 && tree.some(n => n.label === browserTitle && n.role === 'button'), 'real page and title')
    await assertLivePage('initial navigation')
  }
  await capture(layoutOnly ? '02-browser-start' : '02-browser-loaded')
  await click('全屏')
  const fullscreen = await until(tree => tree.find(n => n.label === '右侧边栏全屏'), 'manual fullscreen')
  assert.ok(fullscreen.bounds.width > dockedWidth + 200, 'fullscreen expands the native panel')
  await click('退出全屏')
  await until(tree => !tree.some(n => n.label === '右侧边栏全屏') && panes(tree).length === 1, 'return to dock')
  assert.ok(Math.abs(panes()[0].bounds.width - dockedWidth) < 2, 'fullscreen restores preferred track width')
  assert.equal(requests.one, initialRequests, 'fullscreen preserves the loaded WebView')
  await assertLivePage('fullscreen round trip')
  checks.push(layoutOnly ? 'manual fullscreen returns to the original width and tab' : 'manual fullscreen returns to the original width and page')
  await click('全屏')
  const fileChip = await control('文件', n => n.role === 'button')
  const browserChip = await control(browserTitle, n => n.role === 'button')
  await drag(browserChip, fileChip.bounds.x + 2, fileChip.bounds.y + fileChip.bounds.height / 2)
  await until(tree => {
    const b = tree.find(n => n.label === browserTitle && n.role === 'button')
    const f = tree.find(n => n.label === '文件' && n.role === 'button')
    return b && f && b.bounds.x < f.bounds.x
  }, 'browser reordered ahead of files')
  await assertLivePage('tab reorder')
  await capture('03-reordered-tabs')
  checks.push('pointer drag reorders real tab chips')
  await click('分割面板')
  await until(tree => panes(tree).length === 2, 'two split panes')
  const thirdPaneControls = nodes().filter(n => n.label === '最多支持两个面板')
  assert.equal(thirdPaneControls.length, 2, 'both split panes retain a third-pane control')
  assert.ok(thirdPaneControls.every(n => n.states?.includes('disabled')), 'third-pane controls are disabled')
  await capture('04-two-panes')
  const second = panes()[1]
  const targetBody = await until(tree => tree.find(n => n.label === 'dock-body-' + second.label.slice('dock-pane-'.length)), 'second pane content bounds')
  await drag(await control(browserTitle, n => n.role === 'button'), targetBody.bounds.x + targetBody.bounds.width / 2, targetBody.bounds.y + targetBody.bounds.height / 2)
  await until(tree => floats(tree).length === 0 && browserField(tree)?.bounds.x > panes(tree)[1].bounds.x, 'browser moves to pane two without floating')
  assert.equal(requests.one, initialRequests, 'cross-pane move preserves loaded page')
  await assertLivePage('cross-pane move')
  const divider = nodes().find(n => n.label?.startsWith('dock-divider-'))
  assert.ok(divider, 'split divider exists')
  const firstWidth = panes()[0].bounds.width
  const dividerStart = { x: divider.bounds.x + 4, y: divider.bounds.y + 150 }
  await drag(divider, dividerStart.x + 48, dividerStart.y, dividerStart)
  await until(tree => panes(tree)[0].bounds.width > firstWidth + 30, 'split divider changes pane widths')
  await capture('05-cross-pane-and-resize')
  checks.push('split, cross-pane move and divider resize')
  await drag(await control(browserTitle, n => n.role === 'button'), 140, 260)
  const floating = await until(tree => floats(tree)[0], 'tab tears off into a floating panel')
  const grip = nodes().find(n => n.label?.startsWith('dock-float-grip-'))
  assert.ok(grip, 'float move grip')
  await drag(grip, grip.bounds.x + 90, grip.bounds.y + 45, { x: grip.bounds.x + 25, y: grip.bounds.y + 14 })
  const moved = await until(tree => floats(tree)[0]?.bounds.x > floating.bounds.x + 30 && floats(tree)[0], 'floating panel moves')
  const handle = nodes().find(n => n.label === '调整面板大小')
  assert.ok(handle, 'float resize handle')
  const corner = { x: handle.bounds.x + 8, y: handle.bounds.y + 8 }
  await drag(handle, corner.x + 50, corner.y + 30, corner)
  await until(tree => floats(tree)[0]?.bounds.width > moved.bounds.width + 30, 'floating panel resizes')
  assert.equal(requests.one, initialRequests, 'floating keeps the same live page')
  if (args.includes('--float-to-bottom')) {
    const before = floats()[0].bounds
    const resizeCorner = nodes().find(n => n.label === '调整面板大小')
    const bottom = Math.max(...panes().map(n => n.bounds.y + n.bounds.height))
    const cornerX = resizeCorner.bounds.x + resizeCorner.bounds.width / 2
    await drag(resizeCorner, cornerX, bottom - 4, { x: cornerX, y: resizeCorner.bounds.y + resizeCorner.bounds.height / 2 })
    const enlarged = await until(tree => floats(tree)[0]?.bounds.height > before.height + 100 && floats(tree)[0], 'large float reaches the viewport bottom')
    assert.ok(Math.abs(enlarged.bounds.x - before.x) <= 3 && Math.abs(enlarged.bounds.y - before.y) <= 3, 'large float resize preserves its origin')
  }
  await assertLivePage('floating move and resize')
  await capture('06-floating-page')
  const beforeLeftToggle = { ...floats()[0].bounds }
  for (let turn = 0; turn < 2; turn++) {
    const toggle = nodes().find(n => n.key === 'sidebar-toggle')
    drive('click', 'id=' + toggle.id, '--settle')
    const after = floats()[0].bounds
    for (const key of ['x', 'y', 'width', 'height']) assert.ok(Math.abs(after[key] - beforeLeftToggle[key]) < 2, 'left sidebar toggle preserves float ' + key)
  }
  checks.push('float stays in viewport coordinates when toggling the left sidebar')
  await click('收起右侧边栏')
  await until(tree => panes(tree).length === 0 && floats(tree).length === 1, 'collapse preserves the floating page')
  await assertLivePage('docked sidebar collapsed with visible float')
  await capture('07-collapsed-with-float')
  checks.push(layoutOnly ? 'tear off, move, resize and collapse the native floating Browser tab' : 'tear off, move, resize and collapse with a live floating page')
  const beforeRestart = { ...floats()[0].bounds }
  await stop()
  await launch()
  await until(tree => floats(tree).length === 1 && (layoutOnly || tree.some(n => n.label === '恢复页面')), 'restart restores floating layout')
  const afterRestart = floats()[0].bounds
  for (const key of ['x', 'y', 'width', 'height']) assert.ok(Math.abs(afterRestart[key] - beforeRestart[key]) < 2, 'restart preserves float ' + key)
  assert.equal(requests.one, initialRequests, 'browser checkpoint does not navigate without a user action')
  await capture('08-restart-restored')
  await click('停靠面板')
  await until(tree => floats(tree).length === 0 && panes(tree).length > 0, 'return floating tab to dock')
  if (!layoutOnly) {
    await click('恢复页面')
    await until(tree => requests.one === 2 && tree.some(n => n.label === browserTitle && n.role === 'button'), 'explicit browser restore loads the real page and title')
    assert.equal(cookieRequests.filter(r => r.name === 'one')[1].cookie, '', 'session and persistent browser cookies clear after application restart')
    await assertLivePage('explicit restore after application restart', true)
  }
  await capture('09-restored-page-docked')
  checks.push(layoutOnly ? 'restart retains float geometry' : 'restart retains float geometry and requires explicit browser restore')
  resize(720)
  const narrow = await until(tree => tree.find(n => n.label === '右侧边栏全屏' && n.bounds.width < 768), 'narrow automatic fullscreen')
  assert.equal(narrow.bounds.x, 0, 'narrow fullscreen reaches the available left edge')
  for (const n of nodes().filter(n => ['退出全屏', '收起右侧边栏'].includes(n.label))) {
    assert.ok(n.bounds.x >= 0 && n.bounds.x + n.bounds.width <= narrow.bounds.width + 1, 'narrow panel controls remain within window')
  }
  await capture('10-narrow-fullscreen')
  await click('退出全屏')
  await until(tree => panes(tree).length === 0 && !tree.some(n => n.label === '右侧边栏全屏'), 'leave automatic fullscreen closes panel')
  resize(1280)
  await focusComposer()
  drive('key', 'Ctrl+Alt+B', '--settle')
  await until(tree => panes(tree).length > 0 && !tree.some(n => n.label === '右侧边栏全屏'), 'wide window returns to dock mode')
  await capture('11-wide-again')
  checks.push('automatic fullscreen below 768 and wide-window recovery')
  const address = await control('输入 HTTP(S) 地址', n => n.role === 'textField')
  drive('focus', 'id=' + address.id, '--settle')
  drive('key', 'Ctrl+W', '--settle')
  await until(tree => !tree.some(n => n.label === browserTitle && n.role === 'button') && tree.some(n => n.label === '消息'), 'Ctrl+W closes browser without closing the window')
  checks.push('Ctrl+W closes the focused browser while preserving the native window')
  async function openCookieCheck(expectedRequests) {
    await click('新标签页', n => n.key === 'add')
    await click('浏览器', n => n.key === 'browser')
    const address = await control('输入 HTTP(S) 地址', n => n.role === 'textField')
    drive('fill', 'id=' + address.id, origin + '/two', '--settle')
    await click('前往')
    await until(tree => requests.two === expectedRequests && tree.some(n => n.role === 'button' && n.label === 'Sidebar fixture two'), 'workspace cookie check page loads')
    const cookies = new Map(cookieRequests.filter(r => r.name === 'two').at(-1).cookie.split(';').map(pair => pair.trim().split('=')))
    for (const key of ['sidebarNative', 'sidebarPersistent']) assert.equal(cookies.get(key), cookieValue, key + ' survives closing the last visible tab and changing Sessions')
    await assertLivePage('cookie page ' + expectedRequests, true)
  }
  if (!layoutOnly) {
    await openCookieCheck(1)
    const address = await control('输入 HTTP(S) 地址', n => n.role === 'textField')
    drive('focus', 'id=' + address.id, '--settle')
    drive('key', 'Ctrl+W', '--settle')
    await until(tree => !tree.some(n => n.label === 'Sidebar fixture two'), 'close last browser before changing Session')
    checks.push('session and persistent workspace cookies survive closing the last visible browser tab and clear after application restart')
  }
  const [, secondSession, interactionSession] = sessionFixture.sessions
  await selectSession(secondSession)
  assert.ok(!nodes().some(n => n.role === 'button' && ['文件', browserTitle, 'Sidebar fixture two', '恢复页面'].includes(n.label)), 'second Session inherits no first-Session tabs or checkpoint')
  if (!panes().length) drive('key', 'Ctrl+Alt+B', '--settle')
  await until(tree => panes(tree).length === 1 && tree.some(n => n.key === 'files' && n.label === '工作区文件'), 'second Session has its own fresh guide')
  await capture('12-isolated-second-session')
  checks.push('a genuinely different SDK Session starts with an independent sidebar layout and no inherited browser checkpoint')
  if (!layoutOnly) {
    await openCookieCheck(2)
    await capture('12a-second-session-cookies')
    checks.push('session and persistent workspace cookies survive switching to a genuinely different SDK Session')
  }
  await selectSession(sessionFixture.sessions[0])
  assert.equal(workspace().projects[0].sessionId, firstSession)
  await until(tree => tree.some(n => n.role === 'button' && n.label === '文件') && !tree.some(n => n.label === 'Sidebar fixture two' || n.label === '恢复页面'), 'returning to first Session restores only its own tabs')
  await capture('12b-first-session-restored')
  checks.push('switching back restores the first Session layout without leaking the second Session browser')
  // A third exact SDK identity gives the interaction regressions a fresh guide.
  await selectSession(interactionSession)
  assert.ok(!nodes().some(n => n.role === 'button' && ['文件', browserTitle, 'Sidebar fixture two', '恢复页面'].includes(n.label)), 'interaction Session inherits no earlier tabs')
  if (!panes().length) drive('key', 'Ctrl+Alt+B', '--settle')
  await until(tree => panes(tree).length === 1 && tree.some(n => n.key === 'files' && n.label === '工作区文件'), 'one fresh docked pane for the interaction Session')
  await click('工作区文件', n => n.key === 'files')
  await click('新标签页')
  await click('浏览器', n => n.role === 'button')
  await activateWindow()
  const filesFocus = await click('文件', n => n.role === 'button')
  const clickSnapshot = JSON.parse(drive('snapshot', '--json'))
  writeFileSync(path.join(evidence, '13-after-files-click.raw.json'), JSON.stringify(clickSnapshot, null, 2) + '\n', 'utf8')
  assert.equal(clickSnapshot.focus, filesFocus.id, 'clicking Files gives that tab keyboard focus')
  drive('key', 'Right', '--settle')
  const browserFocus = await control('浏览器', n => n.role === 'button')
  assert.equal(JSON.parse(drive('snapshot', '--json')).focus, browserFocus.id, 'Right moves keyboard focus to Browser')
  assert.ok(!browserField(), 'Right only moves focus; the Files body stays selected')
  drive('key', 'Enter', '--settle')
  await until(() => browserField(), 'Enter explicitly activates focused Browser tab')
  checks.push('tab arrow keys move focus without changing the selected body until Enter')

  let regressionBrowser = nodes().find(n => n.role === 'button' && n.label === '浏览器')
  const chromeTarget = await control('收起右侧边栏')
  let targetPoint = { x: chromeTarget.bounds.x + chromeTarget.bounds.width / 2, y: chromeTarget.bounds.y + chromeTarget.bounds.height / 2 }
  await drag(regressionBrowser, targetPoint.x, targetPoint.y)
  assert.equal(floats().length, 0, 'dropping inside panel chrome does not tear a tab off')
  assert.equal(panes().length, 1, 'panel chrome drop retains the docked pane')
  checks.push('drag release on internal panel chrome never creates a floating pane')

  for (const fraction of [.35, .65]) {
    regressionBrowser = nodes().find(n => n.role === 'button' && n.label === '浏览器')
    const regressionBody = nodes().find(n => n.label?.startsWith('dock-body-')).bounds
    await drag(regressionBrowser, regressionBody.x + regressionBody.width * fraction, regressionBody.y + 180)
    await until(() => panes().length === 2, 'horizontal body drop at ' + fraction)
    const filesTarget = nodes().find(n => n.role === 'button' && n.label === '文件')
    targetPoint = { x: filesTarget.bounds.x + filesTarget.bounds.width / 2, y: filesTarget.bounds.y + filesTarget.bounds.height / 2 }
    regressionBrowser = nodes().find(n => n.role === 'button' && n.label === '浏览器')
    await drag(regressionBrowser, targetPoint.x, targetPoint.y)
    await until(() => panes().length === 1, 'merge body-drop regression panes')
  }
  await capture('13-horizontal-drop-and-focus')
  checks.push('body drops at both 35% and 65% split into the corresponding horizontal half')

  resize(900)
  await until(() => panes().length === 1, '900px dock fits with collapsed left sidebar')
  drive('click', 'id=' + nodes().find(n => n.key === 'sidebar-toggle').id, '--settle')
  await until(() => panes().length === 0, 'insufficient room genuinely collapses right sidebar')
  drive('click', 'id=' + nodes().find(n => n.key === 'sidebar-toggle').id, '--settle')
  assert.equal(panes().length, 0, 'closing left sidebar does not reopen right sidebar')
  resize(1280)
  assert.equal(panes().length, 0, 'growing viewport does not reopen collapsed right sidebar')
  await capture('14-insufficient-room-stays-closed')
  checks.push('insufficient room collapses the sidebar and it stays closed after viewport recovery')

  drive('key', 'Ctrl+Alt+B', '--settle')
  await until(() => panes().length === 1, 'explicitly reopen after insufficient room')
  await click('新标签页')
  for (const title of ['浏览器', '文件']) {
    // The native inspector exposes a chip as one accessibility node. Its
    // trailing 20px is the real close control inside that chip.
    const chip = await control(title, n => n.role === 'button' && n.key?.startsWith('tab'))
    const closeX = chip.bounds.x + chip.bounds.width - 16, closeY = chip.bounds.y + chip.bounds.height / 2
    drive('pointer', 'down', String(closeX), String(closeY), '--settle')
    drive('pointer', 'up', String(closeX), String(closeY), '--settle')
    await until(tree => !tree.some(n => n.role === 'button' && n.key === chip.key), 'close chip ' + title)
  }
  await until(() => panes().length === 1 && nodes().some(n => n.label === '开始' && n.role === 'button'), 'only final guide remains')
  await click('开始', n => n.role === 'button')
  drive('key', 'Ctrl+W', '--settle')
  await until(() => panes().length === 0 && nodes().some(n => n.label === '新会话'), 'last guide close collapses panel while window stays alive')
  await capture('15-final-guide-keeps-window')
  checks.push('Ctrl+W on the final docked guide collapses the sidebar and preserves the native window')

  const log = readFileSync(path.join(scratch, 'desktop.log'), 'utf8')
  assert.ok(!/panic:|fatal error:|DATA RACE/.test(log), 'no native crash or race in desktop log')
  writeFileSync(path.join(evidence, 'result.json'), JSON.stringify({ ok: true, mode: layoutOnly ? 'layout-only' : 'full', blockedChecks, checks, requests, cookieRequests, liveProof, pageErrors, geometry, sessionFixture, sessionTransitions, scratch }, null, 2) + '\n', 'utf8')
  console.log('PASS native sidebar (' + (layoutOnly ? 'layout-only; browser checks deferred' : 'full') + '): ' + checks.length + ' behavior checks; evidence: ' + evidence)
} catch (error) {
  let captureError
  try { await capture('failure') } catch (failure) { captureError = failure.stack ?? failure.message }
  if (captureError) writeFileSync(path.join(evidence, 'failure.snapshot.json'), JSON.stringify({ scratch, ...lastSnapshot }, null, 2) + "\n", 'utf8')
  writeFileSync(path.join(evidence, 'failure.json'), JSON.stringify({ ok: false, checks, requests, cookieRequests, liveProof, pageErrors, geometry, sessionFixture, sessionTransitions, scratch, captureError, screenshot: captureError ? null : 'failure.png', error: error.stack ?? error.message }, null, 2) + '\n', 'utf8')
  console.error(error.stack ?? error.message)
  process.exitCode = 1
} finally {
  await stop()
  await new Promise(resolve => fixture.close(resolve))
}
