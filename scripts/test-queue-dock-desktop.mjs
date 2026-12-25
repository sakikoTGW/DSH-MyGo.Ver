#!/usr/bin/env node
// Native QueueDock acceptance. A real Host turn holds while a busy message is
// queued, edited, and removed. The optimistic sent row must track the Host
// inbox and vanish with it, without leaving a phantom turn after completion.
import assert from 'node:assert/strict'
import { spawn, spawnSync } from 'node:child_process'
import { closeSync, existsSync, mkdirSync, mkdtempSync, openSync, readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { fileURLToPath } from 'node:url'
import { seedProfile } from './fixtures/fake-profile.mjs'

const root = fileURLToPath(new URL('..', import.meta.url))
if (!process.argv[2]) throw new Error('Usage: node scripts/test-queue-dock-desktop.mjs <DSH runtime> [driver] [app]')
const runtime = path.resolve(process.argv[2])
const driver = path.resolve(process.argv[3] ?? path.join(root, '.research/windows-probe/mygo-automation.exe'))
const app = path.resolve(process.argv[4] ?? path.join(root, 'dist/DSH-MyGo-automation.exe'))
for (const file of [path.join(runtime, 'package.json'), driver, app]) assert.ok(existsSync(file), 'Missing ' + file)
const evidence = mkdtempSync(path.join(root, '.research/queue-dock-window-'))
const state = path.join(evidence, 'state')
const project = path.join(evidence, 'queue-dock-workspace')
const home = path.join(evidence, 'home')
const appdata = path.join(evidence, 'appdata')
const cache = path.join(evidence, 'cache')
const tmp = path.join(evidence, 'tmp')
const socket = path.join(evidence, 'app.sock')
const portFile = path.join(evidence, 'model-port.txt')
const desktopLog = path.join(evidence, 'desktop.log')
const driverOut = path.join(evidence, 'driver.stdout')
const driverErr = path.join(evidence, 'driver.stderr')
const systemKeys = new Set(['PATH', 'PATHEXT', 'SYSTEMROOT', 'WINDIR', 'COMSPEC', 'SYSTEMDRIVE', 'NUMBER_OF_PROCESSORS'])
const env = {
  ...Object.fromEntries(Object.entries(process.env).filter(([key]) => systemKeys.has(key.toUpperCase()))),
  TEMP: tmp, TMP: tmp, HOME: home, USERPROFILE: home, APPDATA: appdata, LOCALAPPDATA: cache,
  MYGO_AUTOMATION: socket, MYGO_AUTOMATION_SESSION: path.basename(evidence),
  DEEPSEEK_API_KEY: 'queue-dock-fixture-not-a-real-key',
}
for (const dir of [state, project, home, appdata, cache, tmp]) mkdirSync(dir, { recursive: true })
seedProfile(home)
writeFileSync(path.join(state, 'client-preferences.json'), JSON.stringify({ locale: 'zh-CN', theme: 'dark' }) + '\n')
writeFileSync(path.join(project, 'README.md'), '# queue dock acceptance\n')
const holdPrompt = '队列 Dock 验收保持运行。'
const queuedText = '队列消息甲'
const editedText = '队列消息乙'
let model, desktop, attached = false

function start(file, args, logFile, hidden = true) {
  const log = openSync(logFile, 'a')
  try {
    const child = spawn(file, args, { env, cwd: root, stdio: ['ignore', log, log], windowsHide: hidden })
    child.on('error', error => { child.startError = error })
    return child
  } finally { closeSync(log) }
}
function runDriver(args, timeout = 10_000) {
  const out = openSync(driverOut, 'w'), err = openSync(driverErr, 'w')
  try {
    const result = spawnSync(driver, args, { env, cwd: root, windowsHide: true, timeout, stdio: ['ignore', out, err] })
    if (result.error) throw result.error
    return { status: result.status, stdout: readFileSync(driverOut, 'utf8'), stderr: readFileSync(driverErr, 'utf8') }
  } finally { closeSync(out); closeSync(err) }
}
function drive(...args) {
  const result = runDriver(args)
  assert.equal(result.status, 0, `Driver ${args[0]}: ${result.stdout}${result.stderr}`)
  return result.stdout
}
const nodes = () => JSON.parse(drive('snapshot', '--json')).nodes
const labelOf = node => node.label ?? ''
async function until(check, description, timeout = 30_000) {
  const deadline = Date.now() + timeout
  for (;;) {
    if (desktop?.startError) throw desktop.startError
    if (desktop) assert.ok(desktop.exitCode === null && desktop.signalCode === null, description + ': native app exited')
    const result = check()
    if (result) return result
    assert.ok(Date.now() < deadline, 'Timed out: ' + description)
    await delay(150)
  }
}
function wake() {
  const type = 'using System;using System.Runtime.InteropServices;public static class W{[DllImport("user32.dll")]public static extern bool ShowWindowAsync(IntPtr h,int n);[DllImport("user32.dll")]public static extern bool SetForegroundWindow(IntPtr h);}'
  spawnSync('powershell.exe', ['-NoProfile', '-Command', `Add-Type -TypeDefinition '${type}'; $p=Get-Process -Id ${desktop.pid}; [W]::ShowWindowAsync($p.MainWindowHandle,9); [W]::SetForegroundWindow($p.MainWindowHandle)`], { env, cwd: root, windowsHide: true, timeout: 10_000 })
}
function capture(name) {
  drive('screenshot', path.join(evidence, name + '.png'))
  writeFileSync(path.join(evidence, name + '.snapshot.json'), JSON.stringify({ nodes: nodes() }, null, 2) + '\n')
}
async function pressMatch(predicate, description, timeout = 20_000) {
  const node = await until(() => nodes().find(n => predicate(n) && n.actions?.includes('press') && !n.states?.includes('disabled')), description, timeout)
  drive('press', `id=${node.id}`, '--settle', '--timeout', '3s')
}
async function quit() {
  drive('key', 'Esc', '--settle', '--timeout', '2s')
  wake()
  for (let attempt = 0; attempt < 3; attempt++) {
    const menu = nodes().find(n => n.role === 'menuButton' && labelOf(n) === '应用' && n.actions?.includes('press'))
    if (!menu) { await delay(300); continue }
    drive('press', `id=${menu.id}`, '--settle', '--timeout', '2s')
    const exit = await until(() => nodes().find(n => n.role === 'menuItem' && labelOf(n) === '退出' && n.actions?.includes('press')), 'quit menu item', 2_500).catch(() => null)
    if (!exit) { drive('key', 'Esc', '--settle', '--timeout', '1s'); continue }
    try { drive('click', `id=${exit.id}`) } catch { /* the socket can close before replying */ }
    const deadline = Date.now() + 15_000
    while (desktop.exitCode === null && desktop.signalCode === null && Date.now() < deadline) await delay(100)
    attached = false
    return
  }
  throw new Error('graceful quit failed')
}

try {
  console.log('evidence: ' + evidence)
  model = start(process.execPath, [path.join(root, 'scripts/fixtures/test-model.mjs'), portFile], path.join(evidence, 'model.log'))
  const port = await until(() => existsSync(portFile) && Number(readFileSync(portFile, 'utf8')), 'local test model', 20_000)
  assert.ok(Number.isInteger(port) && port > 0 && port <= 65535, 'model fixture did not publish a port')
  env.DEEPSEEK_BASE_URL = `http://127.0.0.1:${port}`
  desktop = start(app, [
    '-runtime', runtime, '-state', state, '-project', project,
    '-node', process.execPath, '-use-provider-env',
  ], desktopLog, false)
  await until(() => runDriver(['open', '--socket', socket], 2_000).status === 0, 'native automation socket', 30_000)
  attached = true
  await until(() => {
    const windows = JSON.parse(drive('windows', '--json')).windows ?? []
    const content = windows.find(window => window.kind === 'content' && window.visible)
    if (!content) return false
    drive('window', String(content.id))
    return true
  }, 'native DSH-MyGo content window', 30_000)
  wake()
  await until(() => nodes().some(n => labelOf(n).includes('探索未至之境')), 'welcome page', 50_000)
  await until(() => nodes().some(n => n.role === 'textField' && labelOf(n) === '消息'), 'composer', 20_000)
  await until(() => nodes().some(n => n.role === 'button' && /^选择模型，当前 DeepSeek-V4\.1-Flash/.test(labelOf(n))), 'the model catalog provider becoming ready', 60_000)
  drive('key', 'Ctrl+L', '--settle', '--timeout', '3s')
  drive('type', holdPrompt, '--settle', '--timeout', '3s')
  drive('key', 'Ctrl+Enter', '--settle', '--timeout', '3s')
  await until(() => nodes().some(n => labelOf(n) === 'DSH 正在工作'), 'running status', 25_000)
  await until(() => nodes().some(n => labelOf(n).includes('项目尚未完成，测试正在运行。')), 'held assistant response', 25_000)

  drive('key', 'Ctrl+L', '--settle', '--timeout', '3s')
  drive('type', queuedText, '--settle', '--timeout', '3s')
  await pressMatch(n => n.role === 'button' && /^排队发送/.test(labelOf(n)), 'queue send button')
  await until(() => {
    const tree = nodes()
    return tree.some(n => n.role === 'text' && labelOf(n) === queuedText) &&
      tree.some(n => n.role === 'listItem' && n.key?.startsWith('echo:') && labelOf(n).includes(queuedText))
  }, 'queued message row and conversation echo', 20_000)
  capture('queued')

  await pressMatch(n => n.role === 'button' && labelOf(n) === '编辑排队消息', 'queue edit button')
  const editor = await until(() => nodes().find(n => n.role === 'textField' && labelOf(n) === '编辑排队消息' && n.actions?.includes('setValue')), 'queue editor', 10_000)
  assert.equal(editor.value, queuedText, 'queue editor did not carry the queued text')
  drive('fill', `id=${editor.id}`, editedText, '--settle', '--timeout', '3s')
  await pressMatch(n => n.role === 'button' && labelOf(n) === '保存排队消息', 'queue save button')
  await until(() => {
    const tree = nodes()
    const echoes = tree.filter(n => n.role === 'listItem' && n.key?.startsWith('echo:'))
    return tree.some(n => n.role === 'text' && labelOf(n) === editedText) &&
      !tree.some(n => n.role === 'textField' && labelOf(n) === '编辑排队消息') &&
      echoes.some(n => labelOf(n).includes(editedText)) && !echoes.some(n => labelOf(n).includes(queuedText))
  }, 'edited queue row and conversation echo', 20_000)
  capture('edited')

  await pressMatch(n => n.role === 'button' && labelOf(n) === '删除排队消息', 'queue remove button')
  await until(() => {
    const tree = nodes()
    return !tree.some(n => n.role === 'text' && labelOf(n) === editedText) &&
      !tree.some(n => labelOf(n) === '删除排队消息') &&
      !tree.some(n => n.role === 'listItem' && n.key?.startsWith('echo:'))
  }, 'queue dock and conversation echo removed', 20_000)
  capture('removed')

  await until(() => nodes().some(n => labelOf(n).includes('这段回复来自本机测试模型')), 'held turn completion', 140_000)
  await until(() => nodes().some(n => labelOf(n) === 'DSH 已连接'), 'idle status after queue turn', 20_000)
  assert.ok(!nodes().some(n => labelOf(n).includes(queuedText) || labelOf(n).includes(editedText)), 'deleted queue text remains visible')
  capture('final')
  await quit()
  console.log(`PASS native QueueDock: queued, edited, removed, completed (${evidence})`)
} catch (error) {
  console.error(error.stack ?? error)
  try { capture('failure') } catch {}
  process.exitCode = 1
} finally {
  if (attached && desktop?.exitCode === null && desktop?.signalCode === null) {
    try { await quit() } catch { desktop.kill() }
  } else if (desktop?.exitCode === null && desktop?.signalCode === null) desktop.kill()
  if (model?.exitCode === null && model?.signalCode === null) model.kill()
}
