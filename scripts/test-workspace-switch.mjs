import assert from 'node:assert/strict'
import { spawn, spawnSync } from 'node:child_process'
import { closeSync, existsSync, mkdirSync, mkdtempSync, openSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { fileURLToPath } from 'node:url'
import { seedProfile } from './fixtures/fake-profile.mjs'

// Real native window + real SDK runtime; no model calls or user profile changes.
const root = fileURLToPath(new URL('..', import.meta.url))
const runtime = path.resolve(process.argv[2])
const app = path.resolve(process.argv[3])
const nodeMode = process.argv[4] ?? 'explicit'
assert.ok(['explicit', 'discover'].includes(nodeMode), 'Node mode must be explicit or discover')
const evidenceBase = path.join(root, '.research', 'workspace-switch-evidence')
mkdirSync(evidenceBase, { recursive: true })
const evidence = mkdtempSync(path.join(evidenceBase, nodeMode + '-'))
const state = path.join(evidence, 'state')
const projects = ['甲 工作区', '乙 工作区'].map(name => path.join(evidence, name))
const drafts = ['甲的草稿：展开文件夹时保留', '乙的草稿：切换后可恢复']
const driver = path.join(root, '.research', 'windows-probe', 'mygo-automation.exe')
const socket = path.join(evidence, 'app.sock')
const outputFile = path.join(evidence, 'driver.stdout')
const errorFile = path.join(evidence, 'driver.stderr')
const systemKeys = new Set(['PATH', 'PATHEXT', 'SYSTEMROOT', 'WINDIR', 'COMSPEC', 'SYSTEMDRIVE', 'NUMBER_OF_PROCESSORS', 'PROGRAMFILES', 'PROGRAMFILES(X86)'])
const env = {
  ...Object.fromEntries(Object.entries(process.env).filter(([key]) => systemKeys.has(key.toUpperCase()))),
  TEMP: path.join(evidence, 'tmp'), TMP: path.join(evidence, 'tmp'),
  HOME: path.join(evidence, 'home'), USERPROFILE: path.join(evidence, 'home'),
  APPDATA: path.join(evidence, 'appdata'), LOCALAPPDATA: path.join(evidence, 'cache'),
  MYGO_AUTOMATION: socket, MYGO_AUTOMATION_SESSION: 'workspace-' + path.basename(evidence),
}
for (const dir of [state, ...projects, env.TEMP, env.HOME, env.APPDATA, env.LOCALAPPDATA]) mkdirSync(dir, { recursive: true })
seedProfile(env.HOME)
writeFileSync(path.join(state, 'workspace.json'), JSON.stringify({ projects: projects.map((folder, i) => ({ path: folder, name: path.basename(folder), sessionId: '', draft: drafts[i] })) }, null, 2) + '\n')
const report = { app, runtime, nodeMode, evidence, startedAt: new Date().toISOString(), checks: [], screenshots: [] }
let desktop, attached = false, failure
function record(name, details = {}) {
  report.checks.push({ name, ...details })
  console.log('PASS ' + name)
}
function runDriver(args, timeout = 12000) {
  const out = openSync(outputFile, 'w'), err = openSync(errorFile, 'w')
  let result
  try { result = spawnSync(driver, args, { env, cwd: root, windowsHide: true, stdio: ['ignore', out, err], timeout }) }
  finally { closeSync(out); closeSync(err) }
  if (result.error) throw result.error
  return { status: result.status, stdout: readFileSync(outputFile, 'utf8'), stderr: readFileSync(errorFile, 'utf8') }
}
function drive(...args) {
  const result = runDriver(args)
  assert.equal(result.status, 0, args.join(' ') + '\n' + result.stderr + result.stdout)
  return result.stdout
}
const nodes = () => JSON.parse(drive('snapshot', '--json')).nodes
const windows = () => JSON.parse(drive('windows', '--json'))
const current = () => {
  const workspace = JSON.parse(readFileSync(path.join(state, 'workspace.json'), 'utf8'))
  return workspace.selectedPath ?? workspace.projects[0].path
}
const runtimes = () => existsSync(path.join(state, 'runtimes')) ? readdirSync(path.join(state, 'runtimes')).sort() : []
function assertAlive() {
  if (desktop.startError) throw desktop.startError
  assert.equal(desktop.exitCode, null, 'Native app remains running')
  assert.equal(desktop.signalCode, null, 'Native app has no termination signal')
}
async function until(check, description, timeout = 45000) {
  const deadline = Date.now() + timeout
  do {
    assertAlive()
    const value = check()
    if (value) return value
    await delay(150)
  } while (Date.now() < deadline)
  throw new Error('Timed out: ' + description)
}
function control(name) {
  const candidates = nodes().filter(node => node.label === name && !node.states?.includes('disabled') && node.actions?.some(action => action === 'press' || action === 'expand'))
  const item = candidates.find(node => node.role.startsWith('menuItem')) ?? candidates[0]
  assert.ok(item, 'Enabled native control: ' + name)
  return item
}
function click(name) { drive('click', 'id=' + control(name).id, '--settle', '--timeout', '1s') }
function shot(name) {
  const file = path.join(evidence, name + '.png')
  drive('screenshot', file)
  writeFileSync(path.join(evidence, name + '.snapshot.json'), JSON.stringify({ windows: windows(), nodes: nodes() }, null, 2) + '\n')
  report.screenshots.push(file)
}
async function quit() {
  drive('key', 'Esc', '--settle', '--timeout', '2s')
  click('应用')
  const exit = await until(() => nodes().find(node => node.role === 'menuItem' && node.label === '退出' && node.actions?.includes('press')), 'quit menu item')
  drive('click', 'id=' + exit.id)
  const deadline = Date.now() + 15000
  while (desktop.exitCode === null && desktop.signalCode === null && Date.now() < deadline) await delay(100)
  assert.equal(desktop.exitCode, 0, 'native app must shut down gracefully')
  attached = false
}
function assertSteady(expected, draft) {
  assertAlive()
  const tree = nodes()
  const labels = tree.map(node => node.label ?? '')
  assert.ok(labels.includes('工作区') && labels.includes('新会话'), 'Sidebar remains visible')
  assert.ok(!labels.some(label => /正在启动 DSH|DSH 启动失败|C:\\Program/.test(label)), 'No startup screen or launch error')
  assert.equal(current(), expected, 'Folder expansion preserves selected workspace')
  assert.ok(tree.some(node => node.role === 'textField' && node.value === draft), 'Current composer draft is preserved')
}
try {
  const log = openSync(path.join(evidence, 'desktop.log'), 'a')
  const args = ['-runtime', runtime, '-state', state, '-project', projects[0]]
  if (nodeMode === 'explicit') args.push('-node', process.execPath)
  try { desktop = spawn(app, args, { env, cwd: root, windowsHide: false, stdio: ['ignore', log, log] }) }
  finally { closeSync(log) }
  desktop.on('error', error => { desktop.startError = error })
  report.pid = desktop.pid
  await until(() => runDriver(['open', '--socket', socket], 3000).status === 0, 'native automation socket', 25000)
  attached = true
  const wake = `Add-Type -TypeDefinition 'using System;using System.Runtime.InteropServices;public static class W{[DllImport("user32.dll")]public static extern bool ShowWindowAsync(IntPtr h,int n);[DllImport("user32.dll")]public static extern bool SetForegroundWindow(IntPtr h);}'; $p=Get-Process -Id ${desktop.pid}; [W]::ShowWindowAsync($p.MainWindowHandle,9); [W]::SetForegroundWindow($p.MainWindowHandle); $p.MainWindowHandle`
  const wakeLog = openSync(path.join(evidence, 'window-handle.log'), 'a')
  try { spawnSync('powershell.exe', ['-NoProfile', '-Command', wake], { env, windowsHide: true, stdio: ['ignore', wakeLog, wakeLog] }) }
  finally { closeSync(wakeLog) }
  await until(() => nodes().some(node => node.label === '新会话' && node.actions?.includes('press') && !node.states?.includes('disabled')), 'connected native shell', 65000)
  assertSteady(projects[0], drafts[0])
  record('Real SDK connects with ' + nodeMode + ' Node path', { node: nodeMode === 'explicit' ? process.execPath : 'automatic discovery' })
  shot('01-before-folder-click')
  const initialWindows = windows(), initialRuntimes = runtimes()
  for (let i = 0; i < 6; i++) {
    click(path.basename(projects[1]))
    assertSteady(projects[0], drafts[0])
    assert.deepEqual(windows(), initialWindows, 'Window identity is stable')
    assert.deepEqual(runtimes(), initialRuntimes, 'Folder toggles do not start workspace runtimes')
    if (i < 2) shot(i === 0 ? '02-other-folder-expanded' : '03-other-folder-collapsed')
  }
  record('Six clicks on another workspace only toggle its group')
  for (let i = 0; i < 4; i++) { click(path.basename(projects[0])); assertSteady(projects[0], drafts[0]) }
  record('Four clicks on current workspace preserve its draft and shell')
  for (const index of [1, 0]) {
    click('选择工作区')
    click(path.basename(projects[index]))
    await until(() => current() === projects[index] && nodes().some(node => node.role === 'textField' && node.value === drafts[index]), 'explicit workspace switch')
    assertSteady(projects[index], drafts[index])
    record('Explicit picker switches to ' + path.basename(projects[index]) + ' and restores its draft')
    shot(index === 1 ? '04-explicit-workspace-switch' : '05-return-to-original-workspace')
  }
  assert.deepEqual(windows(), initialWindows, 'Explicit switches retain the native window')
  report.result = 'passed'
} catch (error) {
  failure = error
  report.result = 'failed'
  report.error = error.stack ?? String(error)
  if (attached) { try { shot('failure') } catch (captureError) { report.captureError = String(captureError) } }
} finally {
  if (attached && desktop.exitCode === null) {
    try { await quit() }
    catch (closeError) {
      report.forcedCleanup = String(closeError)
      if (desktop.exitCode === null) desktop.kill()
    }
  } else if (desktop && desktop.exitCode === null) desktop.kill()
  report.finishedAt = new Date().toISOString()
  writeFileSync(path.join(evidence, 'result.json'), JSON.stringify(report, null, 2) + '\n')
  console.log('Evidence: ' + evidence)
}
if (failure) { console.error(failure); process.exitCode = 1 }
else console.log('PASS workspace folder native acceptance (' + report.checks.length + ' checks)')
