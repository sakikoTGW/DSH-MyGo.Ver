import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { spawn, spawnSync } from 'node:child_process'
import { closeSync, existsSync, mkdirSync, mkdtempSync, openSync, readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { setTimeout as delay } from 'node:timers/promises'
import { seedProfile } from './fixtures/fake-profile.mjs'

const root = fileURLToPath(new URL('..', import.meta.url))
const runtime = path.resolve(process.argv[2] ?? '')
const driver = path.resolve(process.argv[3] ?? path.join(root, '.research/windows-probe/mygo-automation.exe'))
const executable = path.resolve(process.argv[4] ?? path.join(root, 'dist/DSH-MyGo-automation.exe'))
if (!process.argv[2]) throw new Error('Usage: node scripts/test-read-wrap-desktop.mjs <DSH runtime> [driver] [app]')
for (const file of [path.join(runtime, 'package.json'), driver, executable]) assert.ok(existsSync(file), 'Missing ' + file)
const evidence = mkdtempSync(path.join(root, '.research/read-wrap-window-'))
const state = path.join(evidence, 'state')
const project = path.join(evidence, '读取验收工作区')
const profileRoot = path.join(evidence, 'profile')
const socket = path.join(evidence, 'app.sock')
const env = { ...process.env,
  TEMP: path.join(evidence, 'tmp'), TMP: path.join(evidence, 'tmp'),
  USERPROFILE: profileRoot, APPDATA: path.join(profileRoot, 'AppData/Roaming'),
  LOCALAPPDATA: path.join(profileRoot, 'AppData/Local'),
  MYGO_AUTOMATION: socket, MYGO_AUTOMATION_SESSION: path.basename(evidence),
}
for (const name of ['DSH_HOME', 'DSH_MYGO_NODE', 'DSH_MYGO_DATA', 'DSH_MYGO_ONBOARDING', 'ELECTRON_RUN_AS_NODE']) delete env[name]
for (const dir of [state, project, env.TEMP, env.APPDATA, env.LOCALAPPDATA]) mkdirSync(dir, { recursive: true })
seedProfile(profileRoot)
const longLine = '    ' + 'long_identifier_'.repeat(18) + '末尾'
const sourceLines = [longLine, ...Array.from({ length: 9 }, (_, i) => 'source line ' + (i + 2))]
writeFileSync(path.join(project, 'long.txt'), sourceLines.join('\n') + '\n')
const report = { evidence, steps: [] }
const driverOut = path.join(evidence, 'driver.stdout')
const driverErr = path.join(evidence, 'driver.stderr')
let desktop, attached = false, stage = 'launch', failure
function runDriver(args, timeout = 5000) {
  const out = openSync(driverOut, 'w'), err = openSync(driverErr, 'w')
  try {
    const result = spawnSync(driver, args, { env, cwd: root, windowsHide: true, timeout, stdio: ['ignore', out, err] })
    if (result.error) throw result.error
    return { status: result.status, stdout: readFileSync(driverOut, 'utf8'), stderr: readFileSync(driverErr, 'utf8') }
  } finally { closeSync(out); closeSync(err) }
}
function drive(...args) {
  const result = runDriver(args)
  assert.equal(result.status, 0, 'Driver ' + args[0] + ': ' + result.stdout + result.stderr)
  return result.stdout
}
function wake() {
  const type = 'using System;using System.Runtime.InteropServices;public static class W{[DllImport("user32.dll")]public static extern bool ShowWindowAsync(IntPtr h,int n);[DllImport("user32.dll")]public static extern bool SetForegroundWindow(IntPtr h);}'
  spawnSync('powershell.exe', ['-NoProfile', '-Command', `Add-Type -TypeDefinition '${type}'; $p=Get-Process -Id ${desktop.pid}; [W]::ShowWindowAsync($p.MainWindowHandle,9); [W]::SetForegroundWindow($p.MainWindowHandle)`], { env, cwd: root, windowsHide: true, timeout: 10000 })
}
const snapshot = () => JSON.parse(drive('snapshot', '--json'))
const nodes = () => snapshot().nodes
async function until(check, what, timeout = 45000) {
  const deadline = Date.now() + timeout
  for (;;) {
    if (desktop?.startError) throw desktop.startError
    assert.ok(desktop?.exitCode === null && desktop?.signalCode === null, what + ': native process exited')
    const value = check()
    if (value) return value
    assert.ok(Date.now() < deadline, 'Timed out: ' + what)
    await delay(150)
  }
}
async function click(label, role) {
  const node = await until(() => nodes().find(n => n.label === label && (!role || n.role === role) && n.actions?.includes('press') && !n.states?.includes('disabled')), 'control ' + label)
  drive('click', 'id=' + node.id, '--settle', '--timeout', '2s')
}
function capture(name) {
  drive('screenshot', path.join(evidence, name + '.png'))
  writeFileSync(path.join(evidence, name + '.snapshot.json'), JSON.stringify(snapshot(), null, 2) + '\n')
}
async function launch() {
  const log = openSync(path.join(evidence, 'desktop-' + (report.steps.length + 1) + '.log'), 'w')
  try {
    desktop = spawn(executable, ['-runtime', runtime, '-state', state, '-project', project, '-node', process.execPath, '-use-provider-env'], { env, cwd: root, windowsHide: false, stdio: ['ignore', log, log] })
  } finally { closeSync(log) }
  desktop.on('error', error => { desktop.startError = error })
  await until(() => runDriver(['open', '--socket', socket], 2000).status === 0, 'native automation socket', 20000)
  attached = true
  await until(() => {
    const windows = JSON.parse(drive('windows', '--json')).windows ?? []
    const content = windows.find(window => window.kind === 'content' && window.visible)
    if (!content) return false
    if (contentWindow !== content.id) {
      drive('window', String(content.id))
      contentWindow = content.id
    }
    return true
  }, 'native content window')
  wake()
  await until(() => {
    const tree = nodes()
    const error = tree.find(n => /DSH 启动失败|打开会话失败/.test(n.label ?? ''))
    if (error) throw new Error(error.label)
    return tree.find(n => n.role === 'textField' && n.label === '消息')
  }, 'composer connected to Host')
}
async function quit() {
  // Quit flushes the real store; closing the window would only hide it to tray.
  drive('key', 'Esc', '--settle', '--timeout', '2s')
  if (contentWindow !== undefined) {
    const windows = JSON.parse(drive('windows', '--json')).windows ?? []
    const content = windows.find(window => window.id === contentWindow && window.visible)
    if (content) drive('window', String(content.id))
  }
  let exit
  wake()
  for (let attempt = 0; attempt < 3 && !exit; attempt++) {
    try {
      const application = await until(() => nodes().find(n => n.role === 'menuButton' && n.label === '应用' && n.actions?.includes('press')), 'application menu', 2500)
      drive('press', 'id=' + application.id, '--settle', '--timeout', '3s')
      exit = await until(() => nodes().find(n => n.role === 'menuItem' && n.label === '退出' && n.actions?.includes('press')), 'quit menu item', 2500)
    } catch (error) {
      if (desktop.exitCode !== null) break
      drive('key', 'Esc', '--settle', '--timeout', '1s')
    }
  }
  assert.ok(exit, 'quit menu item')
  const clicked = runDriver(['click', 'id=' + exit.id])
  assert.ok(clicked.status === 0 || clicked.stderr.includes('no_window: window') && clicked.stderr.includes('closed'), 'Quit click failed: ' + clicked.stdout + clicked.stderr)
  const deadline = Date.now() + 15000
  while (desktop.exitCode === null && desktop.signalCode === null && Date.now() < deadline) await delay(100)
  assert.equal(desktop.exitCode, 0, 'native app must shut down gracefully')
  attached = false
}

let callSeen = false, toolSucceeded = false, originalRequestSeen = false, contentWindow
const server = createServer(async (req, res) => {
  const chunks = []
  for await (const chunk of req) chunks.push(chunk)
  const payload = JSON.parse(Buffer.concat(chunks))
  res.writeHead(200, { 'Content-Type': 'text/event-stream' })
  const emit = (type, fields) => res.write('event: ' + type + '\ndata: ' + JSON.stringify({ type, ...fields }) + '\n\n')
  emit('message_start', { message: { id: 'native-read-wrap', type: 'message', role: 'assistant', model: payload.model, content: [], stop_reason: null, stop_sequence: null, usage: { input_tokens: 25, output_tokens: 0 } } })
  const content = payload.messages?.at(-1)?.content
  const result = Array.isArray(content) && content.find(b => b.type === 'tool_result' && b.tool_use_id === 'native_read')
  let reason = 'end_turn'
  if (!payload.tools?.length) {
    emit('content_block_start', { index: 0, content_block: { type: 'text', text: '读取结果换行验收' } })
  } else if (result) {
    const resultText = typeof result.content === 'string' ? result.content : JSON.stringify(result.content)
    toolSucceeded = !result.is_error && resultText.includes('source line 10')
    emit('content_block_start', { index: 0, content_block: { type: 'text', text: toolSucceeded ? '读取验收完成。' : '读取执行失败：' + resultText } })
  } else {
    callSeen = true
    originalRequestSeen = JSON.stringify(payload.messages).includes('读取 long.txt')
    assert.ok(payload.tools.some(t => t.name === 'read'), 'real runtime must advertise read')
    emit('content_block_start', { index: 0, content_block: { type: 'tool_use', id: 'native_read', name: 'read', input: {} } })
    emit('content_block_delta', { index: 0, delta: { type: 'input_json_delta', partial_json: JSON.stringify({ file_path: path.join(project, 'long.txt') }) } })
    reason = 'tool_use'
  }
  emit('content_block_stop', { index: 0 })
  emit('message_delta', { delta: { stop_reason: reason, stop_sequence: null }, usage: { output_tokens: 40 } })
  emit('message_stop', {})
  res.end()
})
function visible(text) { return nodes().some(n => n.role === 'text' && n.label === text) }
function visibleIn(node, timeline) {
  if (!timeline) return true
  if (node.bounds.height <= 0) return false
  const center = node.bounds.y + node.bounds.height / 2
  return center >= timeline.bounds.y && center <= timeline.bounds.y + timeline.bounds.height
}
async function reveal(predicate, description) {
  for (const direction of [-1, 1]) {
    for (let scroll = 0; scroll < 24; scroll++) {
      const tree = nodes()
      const timeline = tree.find(n => n.role === 'list' && n.label === '会话内容')
      const node = timeline && tree.find(n => predicate(n) && visibleIn(n, timeline))
      if (node) return node
      if (!timeline || scroll === 23) break
      drive('wheel', 'id=' + timeline.id, '0', String(direction * 180), '--precise', '--settle', '--timeout', '3s')
    }
  }
  throw new Error('Missing visible ' + description + '; labels=' + nodes().map(n => n.role + ':' + n.label).filter(Boolean).join(' | '))
}
async function control(label) {
  return reveal(n => n.label === label && n.actions?.includes('press'), 'control ' + label)
}
try {
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  env.DEEPSEEK_BASE_URL = 'http://127.0.0.1:' + server.address().port
  env.DEEPSEEK_API_KEY = 'native-fixture-not-a-real-key'
  console.log('evidence: ' + evidence)
  await launch()
  stage = 'real read tool invocation'
  await click('新会话', 'button')
  const input = await until(() => nodes().find(n => n.role === 'textField' && n.label === '消息' && n.actions?.includes('setValue')), 'composer after new session')
  drive('fill', 'id=' + input.id, '读取 long.txt，检查长行排版。', '--settle', '--timeout', '3s')
  drive('key', 'Ctrl+Enter', '--settle', '--timeout', '3s')
  await until(() => visible('读取验收完成。'), 'real read response')
  assert.ok(callSeen && toolSucceeded && originalRequestSeen, 'installed runtime must read the project file successfully')
  const turnFold = await reveal(n => n.role === 'button' && n.actions?.includes('press') && (n.label ?? '').startsWith('已完成'), 'completed turn fold')
  drive('press', 'id=' + turnFold.id, '--settle', '--timeout', '3s')
  const group = await reveal(n => n.role === 'button' && n.actions?.includes('press') && /已读取文件/.test(n.label ?? ''), 'read process group')
  drive('press', 'id=' + group.id, '--settle', '--timeout', '3s')
  const row = await reveal(n => n.role === 'button' && n.actions?.includes('press') && /long\.txt/.test(n.label ?? ''), 'read disclosure row')
  drive('press', 'id=' + row.id, '--settle', '--timeout', '3s')
  let toggle = await control('自动换行')
  const source = () => nodes().find(n => n.role === 'text' && n.label === longLine)
  const initial = source()
  assert.ok(initial, 'long source line in read card')
  capture('00-source-columns')
  report.steps.push({ stage, pass: true })
  stage = 'wrap long line and preserve gutter'
  drive('click', 'id=' + toggle.id, '--settle', '--timeout', '3s')
  await until(() => source()?.bounds.height > initial.bounds.height, 'wrapped line height')
  const wrapped = source()
  const gutter = nodes().find(n => n.role === 'text' && n.label === '1' && Math.abs(n.bounds.y - wrapped.bounds.y) < 2)
  const next = nodes().find(n => n.role === 'text' && n.label === 'source line 2')
  assert.ok(gutter && next && next.bounds.y >= wrapped.bounds.y + wrapped.bounds.height - 1, 'gutter aligns at top and next line stays below wrapped text')
  capture('01-wrapped')
  report.steps.push({ stage, pass: true, initial: initial.bounds, wrapped: wrapped.bounds })
  stage = 'expand, copy, and restore columns'
  let fold = await control('展开其余 2 行')
  drive('click', 'id=' + fold.id, '--settle', '--timeout', '3s')
  assert.ok(visible('source line 5') && visible('source line 6'), 'hidden source lines appear')
  toggle = await control('自动换行')
  const copy = nodes().find(n => n.role === 'button' && n.label === '复制' && Math.abs(n.bounds.y - toggle.bounds.y) < 2 && n.bounds.x > toggle.bounds.x)
  assert.ok(copy, 'read card clipboard action')
  drive('click', 'id=' + copy.id, '--settle', '--timeout', '3s')
  assert.ok(nodes().some(n => n.label === '复制成功'), 'copy success feedback')
  capture('02-expanded-copy')
  toggle = await control('自动换行')
  drive('click', 'id=' + toggle.id, '--settle', '--timeout', '3s')
  assert.equal(source().bounds.height, initial.bounds.height, 'restore horizontal source columns')
  assert.ok(nodes().some(n => n.role === 'text' && n.label === 'source line 5'), 'wrap toggle must preserve expanded state')
  capture('03-restored-columns')
  assert.ok(nodes().some(n => n.role === 'button' && n.label === '收起内容'), 'expanded card retains its fold control after wrapping changes')
  report.steps.push({ stage, pass: true })
  await quit()
  report.pass = true
  console.log('PASS native read wrap-expand-copy-and-preserve-fold')
} catch (error) {
  failure = error
  report.pass = false
  report.failure = { stage, message: String(error.stack ?? error) }
  if (attached) { try { capture('failure') } catch (captureError) { report.captureError = String(captureError) } }
  console.error(report.failure.message)
} finally {
  if (desktop?.exitCode === null && desktop?.signalCode === null) {
    if (attached) { try { await quit() } catch (error) { report.shutdownError = String(error) } }
    if (desktop.exitCode === null && desktop.signalCode === null) desktop.kill()
  }
  server.closeAllConnections()
  await new Promise(resolve => server.close(resolve))
  report.finishedAt = new Date().toISOString()
  writeFileSync(path.join(evidence, 'result.json'), JSON.stringify(report, null, 2) + '\n')
}
if (failure) process.exitCode = 1
