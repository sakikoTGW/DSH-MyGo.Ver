import assert from 'node:assert/strict'
import { spawn, spawnSync } from 'node:child_process'
import { closeSync, existsSync, mkdirSync, mkdtempSync, openSync, readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { fileURLToPath } from 'node:url'
import { seedProfile } from './fixtures/fake-profile.mjs'

const root = fileURLToPath(new URL('..', import.meta.url))
const runtime = process.argv[2] ?? process.env.DSH_MYGO_RUNTIME_ROOT
const driver = path.resolve(process.argv[3] ?? path.join(root, '.research', 'windows-probe', 'mygo-automation.exe'))
const app = path.resolve(process.argv[4] ?? path.join(root, 'dist', 'DSH-MyGo-automation.exe'))
if (!runtime) throw new Error('Usage: node scripts/test-rich-desktop.mjs <installed DSH runtime> [mygo-automation.exe] [app.exe]')
for (const exe of [driver, app]) assert.ok(existsSync(exe), `Missing executable: ${exe}`)
assert.ok(existsSync(path.join(runtime, 'node_modules', '@deepseek-ai', 'dsh', 'lib', 'profile-boot.js')), `Missing installed DSH runtime: ${runtime}`)

const scratch = path.join(root, '.research')
mkdirSync(scratch, { recursive: true })
const testRoot = mkdtempSync(path.join(scratch, 'rich-e2e-'))
const dist = path.join(root, 'dist')
const state = path.join(testRoot, 'state')
const project = path.join(testRoot, '发布记录')
const socket = path.join(testRoot, 'app.sock')
const portFile = path.join(testRoot, 'model-port.txt')
const stdoutFile = path.join(testRoot, 'driver.stdout')
const stderrFile = path.join(testRoot, 'driver.stderr')
const note = path.join(project, 'release-note.md')
const systemKeys = new Set(['PATH', 'PATHEXT', 'SYSTEMROOT', 'WINDIR', 'COMSPEC', 'SYSTEMDRIVE', 'NUMBER_OF_PROCESSORS'])
const env = {
  ...Object.fromEntries(Object.entries(process.env).filter(([key]) => systemKeys.has(key.toUpperCase()))),
  TEMP: path.join(testRoot, 'tmp'),
  TMP: path.join(testRoot, 'tmp'),
  HOME: path.join(testRoot, 'home'),
  USERPROFILE: path.join(testRoot, 'home'),
  APPDATA: path.join(testRoot, 'appdata'),
  LOCALAPPDATA: path.join(testRoot, 'cache'),
  MYGO_AUTOMATION: socket,
  MYGO_AUTOMATION_SESSION: `mygo-${path.basename(testRoot)}`,
  DEEPSEEK_API_KEY: 'mygo-fixture-not-a-real-key',
}
for (const dir of [dist, state, project, env.TEMP, env.HOME, env.APPDATA, env.LOCALAPPDATA]) mkdirSync(dir, { recursive: true })
writeFileSync(path.join(state, 'client-preferences.json'), JSON.stringify({ locale: 'zh-CN', theme: 'dark', developerTools: true }) + '\n')
seedProfile(env.HOME)
writeFileSync(path.join(project, 'README.md'), '# 发布检查\n\n核对 release-note.md 的状态与实际文件改动。\n')
writeFileSync(note, '# 发布记录\n\n版本状态：草稿\n- 等待核对\n')
writeFileSync(path.join(project, 'release-status.svg'), `<svg xmlns="http://www.w3.org/2000/svg" width="112" height="28" viewBox="0 0 112 28">
  <rect width="112" height="28" rx="6" fill="#1c3930"/>
  <path d="M13 14l4 4 8-8" fill="none" stroke="#85d8ac" stroke-width="2" stroke-linecap="round"/>
  <path d="M36 11h61M36 17h36" stroke="#6bc096" stroke-width="2" stroke-linecap="round"/>
</svg>\n`)

function start(file, args, windowsHide = true) {
  const child = spawn(file, args, { env, cwd: root, stdio: 'inherit', windowsHide })
  child.on('error', error => { child.startError = error })
  return child
}

async function eventually(check, description, child, timeout = 20_000) {
  const deadline = Date.now() + timeout
  while (true) {
    if (child?.startError) throw child.startError
    if (child && (child.exitCode !== null || child.signalCode !== null)) {
      throw new Error(`${description}: child exited with ${child.exitCode ?? child.signalCode}`)
    }
    const value = check()
    if (value) return value
    if (Date.now() >= deadline) throw new Error(`Timed out waiting for ${description}`)
    await delay(100)
  }
}

function runDriver(args, timeout = 53_000) {
  // Passing file descriptors keeps Node from opening a subprocess pipe in the Windows sandbox.
  const stdout = openSync(stdoutFile, 'w')
  try {
    const stderr = openSync(stderrFile, 'w')
    try {
      const result = spawnSync(driver, args, { env, cwd: root, windowsHide: true, timeout, stdio: ['ignore', stdout, stderr] })
      if (result.error) throw result.error
      return {
        status: result.status,
        stdout: readFileSync(stdoutFile, 'utf8'),
        stderr: readFileSync(stderrFile, 'utf8'),
      }
    } finally {
      closeSync(stderr)
    }
  } finally {
    closeSync(stdout)
  }
}

function drive(...args) {
  const result = runDriver(args)
  if (result.status !== 0) throw new Error(`${args.join(' ')} failed (${result.status})\n${result.stderr}${result.stdout}`)
  return result.stdout
}

const waitText = (text, timeout = '10s') => drive('wait', '--text', text, '--timeout', timeout)
const key = (...keys) => drive('key', ...keys, '--settle', '--timeout', '3s')
const type = text => drive('type', text, '--settle', '--timeout', '3s')
const nodes = () => JSON.parse(drive('snapshot', '--json')).nodes
const textOf = node => node.label ?? node.value ?? ''
const exact = label => node => node.label === label
const action = label => node => node.label === label && node.actions?.includes('press')

function press(node) {
  drive('press', `id=${node.id}`, '--settle', '--timeout', '3s')
}

function reveal(predicate, description, direction = 0) {
  for (let scroll = 0; scroll <= 8; scroll++) {
    const tree = nodes()
    const timeline = tree.find(exact('会话内容'))
    const node = tree.find(node => {
      if (!predicate(node)) return false
      if (!timeline || direction === 0) return true
      // The list can materialize rows outside the viewport as overscan.
      const center = node.bounds.y + node.bounds.height / 2
      return node.bounds.height > 0 && center >= timeline.bounds.y && center <= timeline.bounds.y + timeline.bounds.height
    })
    if (node) return node
    if (direction === 0 || !timeline || scroll === 8) break
    drive('wheel', `id=${timeline.id}`, '0', String(direction * 260), '--precise', '--settle', '--timeout', '3s')
  }
  throw new Error(`Window did not show ${description}`)
}

function revealList(listLabel, predicate, description, direction) {
  for (let scroll = 0; scroll <= 12; scroll++) {
    const tree = nodes()
    const list = tree.find(node => node.role === 'list' && node.label === listLabel)
    const node = list && tree.find(node => {
      if (!predicate(node)) return false
      if (node.bounds.height <= 0) return false
      const center = node.bounds.y + node.bounds.height / 2
      return center >= list.bounds.y && center <= list.bounds.y + list.bounds.height
    })
    if (node) return node
    if (!list || scroll === 12) break
    drive('wheel', `id=${list.id}`, '0', String(direction * 200), '--precise', '--settle', '--timeout', '3s')
  }
  throw new Error(`Window did not show ${description}`)
}

function screenshot(name) {
  const file = path.join(dist, `Go官方前端-${name}.png`)
  console.log(drive('screenshot', file).trim())
}

let model, desktop, attached
try {
  model = start(process.execPath, [path.join(root, 'scripts', 'fixtures', 'test-model.mjs'), portFile])
  const port = await eventually(() => {
    if (!existsSync(portFile)) return false
    return Number(readFileSync(portFile, 'utf8'))
  }, 'local test model', model)
  assert.ok(Number.isInteger(port) && port > 0 && port <= 65535, 'The fixture must publish a loopback port')
  env.DEEPSEEK_BASE_URL = `http://127.0.0.1:${port}`
  desktop = start(app, [
    '-runtime', path.resolve(runtime), '-state', state, '-project', project,
    '-node', process.execPath, '-use-provider-env',
  ], false)
  // On Windows an AF_UNIX socket can exist even when stat reports it absent.
  await eventually(() => runDriver(['open', '--socket', socket], 3_000).status === 0, 'native automation socket', desktop)
  attached = true
  await eventually(() => drive('windows').includes('[content] "DSH-MyGo"'), 'native DSH-MyGo content window', desktop)
  const contentWindow = drive('windows').split('\n').find(line => line.includes('[content] "DSH-MyGo"'))
  if (!contentWindow) throw new Error('native DSH-MyGo content window disappeared')
  drive('window', contentWindow.trim().split(/\s+/)[0])
  drive('screenshot', path.join(testRoot, 'startup.png'))
  waitText('探索未至之境', '47s')
  waitText('消息')
  await eventually(() => nodes().some(node => node.role === 'button' && /^选择模型，当前 DeepSeek-V4\.1-Flash/.test(node.label ?? '')), 'the model catalog provider becoming ready', desktop, 30_000)
  key('Ctrl+L')
  type('官方前端复刻验收。请读取项目说明和已有发布记录，更新文件并记录任务进度。')
  key('Ctrl+Enter')

  // The completion text is sent only after the fixture sees successful DSH tool results.
  await eventually(() => {
    const tree = nodes()
    const failure = tree.find(node => textOf(node).includes('验收 fixture 失败'))
    if (failure) throw new Error(textOf(failure))
    return tree.some(node => textOf(node).includes('发布记录已更新'))
  }, 'model response after DSH executes the tools', desktop, 45_000)
  waitText('DSH 已连接')
  await eventually(() => {
    const tree = nodes()
    return tree.some(node => /^1 轮 5 步 · /.test(node.label ?? '')) &&
      tree.some(node => node.label === '325 tok · 缓存命中 0%')
  }, 'the official SDK footer showing one turn, five steps and 325 tokens', desktop)
  assert.equal(readFileSync(note, 'utf8'), '# 发布记录\n\n版本状态：可发布\n- 核对会话输出\n- 保留真实文件差异\n')

  const taskControl = action('任务')
  const taskDock = await eventually(() => {
    const node = nodes().find(taskControl)
    const summary = node?.description ?? ''
    if (!/(?<!\d)2 已完成/.test(summary) || !/(?<!\d)1 进行中/.test(summary)) return false
    return node
  }, 'the task dock announcing 2 completed and 1 in progress', desktop)
  press(taskDock)
  for (const label of ['阅读项目说明', '更新发布记录', '核对原生窗口']) waitText(label)
  reveal(node => node.role === 'table', 'rendered Markdown table', 1)
  waitText('检查项')
  reveal(node => node.role === 'group' && node.label === 'Code, text', 'rendered Markdown code block', 1)
  waitText('release_ready = true')
  await eventually(() => {
    // The placeholder has an alt-text child. Wait for the actual image and its aspect ratio.
    const tree = nodes()
    const image = tree.find(node => node.role === 'image' && node.label === '发布状态标记')
    return image && !tree.some(node => node.parent === image.id && node.label === image.label) &&
      image.bounds.width > 0 && Math.abs(image.bounds.width / image.bounds.height - 4) < 0.15
  }, 'local SVG rendered in Markdown', desktop)
  screenshot('会话')
  press(reveal(taskControl, 'task dock'))

  const completedTurn = node => node.actions?.includes('press') && node.label?.startsWith('已完成')
  press(reveal(completedTurn, 'completed turn fold', -1))
  assert.ok(!nodes().some(node => node.actions?.includes('press') && /^read\s*·/.test(node.label ?? '')),
    'the process group must start collapsed')
  const processGroup = node => node.actions?.includes('press') && /已读取文件.*已写入文件.*更新了计划/.test(node.label)
  press(reveal(processGroup, 'collapsed process group for reads and write', -1))
  reveal(node => node.actions?.includes('press') && /^read\s*·.*README\.md$/.test(node.label), 'README read inside the process group', -1)
  press(reveal(node => node.actions?.includes('press') && /^write\s*·.*release-note\.md$/.test(node.label), 'write call inside the process group', -1))
  waitText('Updated file')
  press(reveal(node => node.actions?.includes('press') && /查看改动.*release-note\.md$/.test(node.label), 'write diff disclosure', 1))
  waitText('内容预览')
  await eventually(() => {
    const tree = nodes()
    return tree.some(node => node.role === 'deletion' && textOf(node).includes('版本状态：草稿')) &&
      tree.some(node => node.role === 'insertion' && textOf(node).includes('版本状态：可发布'))
  }, 'actual removed and added lines in the diff viewer', desktop)
  screenshot('工具')
  key('Escape')
  drive('wait', '--text', '内容预览', '--gone', '--timeout', '5s')

  press(reveal(action('轨迹'), 'trajectory tab'))
  waitText('轨迹事件')
  revealList('轨迹事件', node => node.actions?.includes('press') && textOf(node).includes('先核对项目说明和原始发布记录。'), 'trajectory reasoning row', -1)
  revealList('轨迹事件', node => node.actions?.includes('press') && /^工具\s*·\s*write\s*·/.test(textOf(node)) && textOf(node).endsWith('release-note.md'), 'trajectory write row', 1)
  screenshot('轨迹')
  console.log(`PASS native rich output, Markdown image/table/code, recorded file diff, tasks and trajectory (${testRoot})`)
} catch (error) {
  if (attached && desktop.exitCode === null) {
    try {
      drive('screenshot', path.join(testRoot, 'failure.png'))
      const snapshotFile = path.join(testRoot, 'failure.snapshot.txt')
      writeFileSync(snapshotFile, drive('snapshot', '--full'))
      console.error(`Window snapshot: ${snapshotFile}`)
    } catch (snapshotError) {
      console.error(`Could not read the window on failure: ${snapshotError.message}`)
    }
  }
  throw error
} finally {
  if (attached && desktop.exitCode === null && desktop.signalCode === null) {
    // A graceful close lets the app tear down its DSH child process.
    try { runDriver(['key', 'Ctrl+W'], 3_000) } catch { /* the window can close before replying */ }
    try { await eventually(() => desktop.exitCode !== null || desktop.signalCode !== null, 'desktop exit', undefined, 5_000) } catch { desktop.kill() }
  }
  for (const child of [desktop, model]) {
    if (child?.pid && child.exitCode === null && child.signalCode === null) child.kill()
  }
}
