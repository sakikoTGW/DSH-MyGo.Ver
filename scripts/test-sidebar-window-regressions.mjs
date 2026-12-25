#!/usr/bin/env node
// Native-window regression acceptance; run under ops/build-lock.ps1 -Resource gui.
// Uses an isolated profile, real directory watches and the native automation socket.
import assert from 'node:assert/strict'
import { spawn, spawnSync } from 'node:child_process'
import { closeSync, existsSync, mkdirSync, mkdtempSync, openSync, readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { setTimeout as delay } from 'node:timers/promises'
import { seedProfile } from './fixtures/fake-profile.mjs'

const root = fileURLToPath(new URL('..', import.meta.url)), args = process.argv.slice(2)
const option = (name, fallback) => { const i = args.indexOf(name); return i < 0 ? fallback : args[i + 1] }
const runtime = path.resolve(option('--runtime', process.env.DSH_MYGO_RUNTIME_ROOT ?? 'E:/DSH-Tauri-data/dependencies/dsh-0.2.1-rc.5-41234040595'))
const app = path.resolve(option('--app', path.join(root, '.research/builds/sidebar-window-fix-automation.exe')))
const driver = path.resolve(option('--driver', path.join(root, '.research/windows-probe/mygo-automation.exe')))
for (const file of [runtime, app, driver]) assert.ok(existsSync(file), 'Missing validation dependency: ' + file)
const evidence = path.resolve(option('--evidence', path.join(root, '.research/sidebar-window-regressions')))
mkdirSync(evidence, { recursive: true })
const scratch = mkdtempSync(path.join(root, '.research/sidebar-window-regression-'))
const state = path.join(scratch, 'state'), project = path.join(scratch, 'project')
const systemKeys = new Set(['PATH', 'PATHEXT', 'SYSTEMROOT', 'WINDIR', 'COMSPEC', 'SYSTEMDRIVE', 'NUMBER_OF_PROCESSORS'])
const env = { ...Object.fromEntries(Object.entries(process.env).filter(([key]) => systemKeys.has(key.toUpperCase()))), HOME: path.join(scratch, 'home'), USERPROFILE: path.join(scratch, 'home'), TEMP: path.join(scratch, 'tmp'), TMP: path.join(scratch, 'tmp'), APPDATA: path.join(scratch, 'appdata'), LOCALAPPDATA: path.join(scratch, 'cache'), MYGO_AUTOMATION: path.join(scratch, 'app.sock'), MYGO_AUTOMATION_SESSION: path.basename(scratch) }
for (const dir of [state, project, env.HOME, env.TEMP, env.APPDATA, env.LOCALAPPDATA, path.join(project, 'folder-one', 'folder-two')]) mkdirSync(dir, { recursive: true })
seedProfile(env.HOME)
writeFileSync(path.join(project, 'folder-one', 'folder-two', 'nested-proof.txt'), 'Native directory expansion fixture\n')
writeFileSync(path.join(project, 'main-proof.txt'), 'Independent main window preview\n')
const report = { ok: false, app, scratch, checks: [], screenshots: [] }
const save = () => writeFileSync(path.join(evidence, 'report.json'), JSON.stringify(report, null, 2) + '\n')
let child, mainID, sequence = 0
function command(executable, argv, timeout = 30_000) {
  const base = path.join(evidence, 'command-' + String(++sequence).padStart(4, '0'))
  const out = openSync(base + '.stdout', 'w'), err = openSync(base + '.stderr', 'w')
  let result
  try { result = spawnSync(executable, argv, { cwd: root, env, windowsHide: true, timeout, stdio: ['ignore', out, err] }) }
  finally { closeSync(out); closeSync(err) }
  if (result.error) throw result.error
  assert.equal(result.status, 0, executable + ' ' + argv.join(' ') + '\n' + readFileSync(base + '.stderr', 'utf8'))
  return readFileSync(base + '.stdout', 'utf8')
}
const drive = (...argv) => command(driver, argv)
const windows = () => JSON.parse(drive('windows', '--json')).windows
const snapshot = id => JSON.parse(drive('snapshot', '--json', '--window', String(id)))
const enabled = n => !n.states?.some(s => s === 'disabled' || s === 'offscreen')
async function until(test, label) {
  const deadline = Date.now() + 45_000
  for (;;) {
    if (child && child.exitCode !== null) throw new Error('Desktop exited during ' + label + ': ' + child.exitCode)
    const result = test(); if (result) return result
    if (Date.now() >= deadline) throw new Error('Timed out: ' + label)
    await delay(100)
  }
}
const node = (id, label, predicate = () => true) => until(() => snapshot(id).nodes.find(n => n.label === label && enabled(n) && predicate(n)), label + ' in window ' + id)
async function press(id, label, predicate) {
  const target = await node(id, label, predicate)
  drive('press', 'id=' + target.id, '--window', String(id), '--settle')
}
// A control that closes its own window (the dock button) can destroy the HWND
// before the driver reads back the press. That is the action succeeding, not a
// failed click: only tolerate the vanished window when it is really gone.
async function pressThatMayClose(id, label, predicate) {
  try { await press(id, label, predicate) }
  catch (error) {
    if (!/no_window/.test(String(error)) || windows().some(w => w.id === id)) throw error
  }
}
// A small detached guide shows its first choices only; scroll the content until
// the requested choice is on screen, then press it by id.
async function pressChoice(id, label, predicate = () => true) {
  for (let i = 0; i < 8; i++) {
    const target = snapshot(id).nodes.find(n => n.label === label && n.role === 'button' && predicate(n))
    if (target && enabled(target)) {
      drive('press', 'id=' + target.id, '--window', String(id), '--settle')
      return
    }
    drive('wheel', '170', '240', '0', '240', '--window', String(id), '--settle')
  }
  await press(id, label, predicate)
}
async function capture(name, id) {
  const file = path.join(evidence, name + '.png')
  writeFileSync(path.join(evidence, name + '.snapshot.json'), JSON.stringify(snapshot(id), null, 2))
  drive('screenshot', file, '--window', String(id))
  report.screenshots.push(file); save()
}
async function check(name, action) {
  const row = { name, status: 'running' }; report.checks.push(row); save()
  try { await action(); row.status = 'passed' }
  catch (error) { row.status = 'failed'; row.error = error.stack; throw error }
  finally { save() }
}
async function detachGuide() {
  await press(mainID, '新标签页')
  const guide = await node(mainID, '开始', n => n.role === 'button')
  const before = windows().map(w => w.id)
  drive('click', 'id=' + guide.id, '--button', 'right', '--window', String(mainID), '--settle')
  await press(mainID, '在独立窗口打开')
  const detached = await until(() => windows().find(w => !before.includes(w.id) && w.title === '开始 · DSH-MyGo'), 'detached guide HWND')
  await node(detached.id, '停靠面板')
  return detached.id
}
// Expanding a hidden folder keeps its own expanded state, so a later pass must
// only toggle what is actually collapsed.
async function expandNested(id) {
  const visible = label => snapshot(id).nodes.some(n => n.label === label && n.role === 'button' && enabled(n))
  if (!visible('folder-two')) await press(id, 'folder-one', n => n.role === 'button')
  if (!visible('nested-proof.txt')) await press(id, 'folder-two', n => n.role === 'button')
  await node(id, 'nested-proof.txt', n => n.role === 'button')
}
try {
  await check('isolated native application starts without model requests', async () => {
    for (const mode of ['create', 'verify']) command(process.execPath, [path.join(root, 'scripts/fixtures/sidebar-dock-sessions.mjs'), '--runtime', runtime, '--scratch', scratch, '--mode', mode], 90_000)
    const fixture = JSON.parse(readFileSync(path.join(scratch, 'seeded-sessions.json'), 'utf8'))
    assert.equal(fixture.coldReadVerified, true); assert.equal(fixture.promptsSent, 0)
    writeFileSync(path.join(state, 'workspace.json'), JSON.stringify({ selectedPath: project, projects: [{ path: project, name: 'Sidebar regression', sessionId: fixture.sessions[0].id, draft: '' }] }))
    const log = openSync(path.join(evidence, 'desktop.log'), 'w')
    child = spawn(app, ['-runtime', runtime, '-state', state, '-node', process.execPath, '-use-provider-env', '-project', project], { cwd: root, env, stdio: ['ignore', log, log] }); closeSync(log)
    await until(() => { try { drive('open', '--socket', env.MYGO_AUTOMATION); return true } catch { return false } }, 'isolated automation endpoint')
    mainID = JSON.parse(drive('snapshot', '--json')).window; report.mainID = mainID
    await node(mainID, '消息')
  })
  await check('docked Files expands nested directories and remains responsive', async () => {
    const composer = await node(mainID, '消息')
    drive('focus', 'id=' + composer.id, '--window', String(mainID))
    drive('key', 'Ctrl+Alt+B', '--window', String(mainID), '--settle')
    await press(mainID, '工作区文件', n => n.key === 'files')
    report.mainFilesTabKey = (await node(mainID, '文件', n => n.role === 'button' && /^tab/.test(n.key))).key
    await expandNested(mainID)
    await capture('01-docked-nested-files', mainID)
    await press(mainID, 'folder-one', n => n.role === 'button')
    assert.ok(!snapshot(mainID).nodes.some(n => n.label === 'folder-two'), 'main Files starts collapsed for the independence check')
  })
  let filesID
  await check('detached guide opens Files in the same native window', async () => {
    filesID = await detachGuide(); report.filesID = filesID
    await capture('02-detached-guide', filesID)
    await press(filesID, '工作区文件', n => n.key === 'files')
    assert.ok(windows().some(w => w.id === filesID && w.title === '文件 · DSH-MyGo'), 'Files choice must preserve the native window')
    await node(filesID, 'folder-one', n => n.role === 'button')
    await capture('03-detached-files-same-window', filesID)
  })
  await check('both Files windows retain expansion while real watches refresh', async () => {
    await expandNested(filesID)
    assert.ok(!snapshot(mainID).nodes.some(n => n.label === 'folder-two'), 'expanding detached Files must leave main Files collapsed')
    await capture('04a-main-unaffected-by-detached-expansion', mainID)
    await press(filesID, 'nested-proof.txt', n => n.role === 'button')
    await node(filesID, '关闭预览')
    await node(mainID, 'folder-one', n => n.role === 'button')
    assert.ok(!snapshot(mainID).nodes.some(n => n.label === '关闭预览'), 'floating file preview must not replace the main tree')
    await press(mainID, 'main-proof.txt', n => n.role === 'button')
    await node(mainID, '关闭预览')
    await node(filesID, '关闭预览')
    await capture('04b-detached-own-preview', filesID)
    await capture('04c-main-own-preview', mainID)
    await press(mainID, '关闭预览')
    await node(filesID, '关闭预览')
    await press(filesID, '关闭预览')
    await node(filesID, 'nested-proof.txt', n => n.role === 'button')
    await expandNested(mainID)
    writeFileSync(path.join(project, 'folder-one', 'folder-two', 'watch-proof.txt'), 'A real filesystem watch must reveal this file\n')
    for (const id of [mainID, filesID]) await node(id, 'watch-proof.txt', n => n.role === 'button')
    // Each collapse/expand starts another real directory watch while the other window exists.
    for (let i = 0; i < 3; i++) {
      await press(filesID, 'folder-two', n => n.role === 'button')
      await press(filesID, 'folder-two', n => n.role === 'button')
      await node(filesID, 'nested-proof.txt', n => n.role === 'button')
    }
    await press(mainID, 'folder-two', n => n.role === 'button')
    assert.ok(!snapshot(mainID).nodes.some(n => n.label === 'nested-proof.txt'), 'main Files must retain its own collapsed folder')
    await node(filesID, 'nested-proof.txt', n => n.role === 'button')
    await capture('04-detached-nested-files-watch', filesID)
    await capture('05-main-files-independently-collapsed', mainID)
  })
  await check('detached guide opens Browser in the same native window', async () => {
    const id = await detachGuide(); report.browserID = id
    await pressChoice(id, '浏览器', n => n.key === 'browser')
    assert.ok(windows().some(w => w.id === id && w.title === '浏览器 · DSH-MyGo'), 'Browser choice must preserve the native window')
    const address = await node(id, '输入 HTTP(S) 地址', n => n.role === 'textField')
    drive('fill', 'id=' + address.id, 'https://independent.example/retained-draft', '--window', String(id), '--settle')
    await node(filesID, 'nested-proof.txt', n => n.role === 'button')
    await capture('06-detached-browser-same-window', id)
  })
  await check('explicit docking still returns Files to the main window', async () => {
    await press(filesID, 'nested-proof.txt', n => n.role === 'button')
    await node(filesID, '关闭预览')
    assert.ok(!snapshot(mainID).nodes.some(n => n.label === '关闭预览'), 'main tree stays independent before docking a preview')
    await pressThatMayClose(filesID, '停靠面板')
    await until(() => !windows().some(w => w.id === filesID), 'explicit dock closes only the old Files host')
    await node(mainID, '关闭预览')
    await capture('07-explicit-dock-retains-preview', mainID)
    await press(mainID, '关闭预览')
    await node(mainID, 'nested-proof.txt', n => n.role === 'button')
    const fileTabs = snapshot(mainID).nodes.filter(n => n.label === '文件' && n.role === 'button' && /^tab/.test(n.key))
    assert.equal(fileTabs.length, 2, 'docking must retain both independent Files occurrences')
    const returnedKey = fileTabs.find(n => n.key !== report.mainFilesTabKey).key
    await press(mainID, '文件', n => n.key === report.mainFilesTabKey)
    await node(mainID, 'folder-two', n => n.role === 'button')
    assert.ok(!snapshot(mainID).nodes.some(n => n.label === 'nested-proof.txt'), 'original Files keeps its collapsed folder after docking')
    await press(mainID, '文件', n => n.key === returnedKey)
    await node(mainID, 'nested-proof.txt', n => n.role === 'button')
    await capture('08-returned-files-still-independent', mainID)
    assert.ok(windows().some(w => w.id === report.browserID), 'Docking Files must retain Browser window')
    const browserAddress = await node(report.browserID, '输入 HTTP(S) 地址', n => n.role === 'textField')
    assert.equal(browserAddress.value, 'https://independent.example/retained-draft', 'docking Files must preserve the other window browser draft')
    assert.ok(!/panic:|fatal error:|DATA RACE/.test(readFileSync(path.join(evidence, 'desktop.log'), 'utf8')), 'No native panic or data race')
  })
  report.ok = true
  console.log('PASS sidebar window regressions: ' + report.checks.length + ' checks; ' + path.join(evidence, 'report.json'))
} catch (error) {
  report.error = error.stack; console.error(error.stack); process.exitCode = 1
  try {
    for (const id of [mainID, report.filesID, report.browserID].filter(Boolean)) {
      if (windows().some(w => w.id === id)) await capture('failure-window-' + id, id)
    }
  } catch (captureError) { report.captureError = String(captureError) }
} finally {
  if (child && child.exitCode === null) {
    try {
      await press(mainID, '应用')
      const quit = await node(mainID, '退出')
      try { command(driver, ['click', 'id=' + quit.id, '--window', String(mainID), '--timeout', '3s'], 5_000) }
      catch (error) { report.quitReply = String(error) } // Quit may close the socket before replying.
      const deadline = Date.now() + 15_000
      while (child.exitCode === null && Date.now() < deadline) await delay(50)
      assert.equal(child.exitCode, 0, 'isolated application must quit normally')
      assert.equal(child.signalCode, null, 'normal quit must not require a kill signal')
      report.normalExit = true
    } catch (error) { report.cleanupError = String(error); report.ok = false; process.exitCode = 1 }
  }
  try { drive('close') } catch { /* The isolated process may already be closed. */ }
  save()
}
