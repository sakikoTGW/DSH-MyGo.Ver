#!/usr/bin/env node
// Enforces the repository update-report rule: every shipped change has a
// dated report with the promised sections, local images, and a report that is
// not older than the source it describes.
import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const updatesDir = path.join(root, 'updates')
const required = ['## 上一版', '## 改了什么', '## 为什么改', '## 验证', '## 图片']
const codeRoots = ['cmd', 'internal', 'third_party', 'tools', 'scripts', 'ops', 'packages']
const codeExtensions = new Set(['.go', '.ts', '.tsx', '.js', '.mjs', '.cjs', '.ps1', '.cmd', '.css', '.html'])
const skipDirs = new Set(['node_modules', '.git', '.research', 'dist', 'updates', '.cache', 'tmp'])

const fail = message => {
  console.error('RED update report')
  for (const line of message.split('\n')) console.error('  ' + line)
  process.exit(1)
}
const rel = file => path.relative(root, file).replace(/\\/g, '/')

if (!existsSync(updatesDir)) fail('缺少 updates/ 目录；每次更新都要写一份更新报告。')
const reports = readdirSync(updatesDir, { withFileTypes: true })
  .filter(entry => entry.isFile() && entry.name.endsWith('.md') && entry.name !== 'README.md')
  .map(entry => path.join(updatesDir, entry.name))
  .sort()
if (reports.length === 0) fail('updates/ 下没有更新报告；先写 updates/YYYY-MM-DD-<slug>.md。')

const problems = []
let latest = { file: '', mtime: 0, images: 0 }
for (const file of reports) {
  const name = path.basename(file)
  const text = readFileSync(file, 'utf8')
  const date = /^(\d{4}-\d{2}-\d{2})-/.exec(name)?.[1]
  if (!date) problems.push(`${name}: 文件名必须以 YYYY-MM-DD- 开头`)

  const front = /^---\r?\n([\s\S]*?)\r?\n---/.exec(text)
  if (!front) {
    problems.push(`${name}: 缺 front matter（date/status/baseline）`)
  } else {
    const meta = front[1]
    if (!/^date:\s*\d{4}-\d{2}-\d{2}\s*$/m.test(meta)) problems.push(`${name}: front matter 缺 date: YYYY-MM-DD`)
    else if (date && !new RegExp(`^date:\\s*${date}\\s*$`, 'm').test(meta)) problems.push(`${name}: front matter 的 date 与文件名日期不一致`)
    if (!/^status:\s*(active|superseded|archaeology)\s*$/m.test(meta)) problems.push(`${name}: status 只能是 active / superseded / archaeology`)
    if (!/^baseline:\s*\S+/m.test(meta)) problems.push(`${name}: front matter 缺 baseline（上一版是哪个提交/构建）`)
  }

  const sections = {}
  let section = null
  for (const line of text.split(/\r?\n/)) {
    const heading = /^##\s+(.+?)\s*$/.exec(line)
    if (heading) {
      section = heading[1]
      sections[section] = ''
    } else if (section) {
      sections[section] += line + '\n'
    }
  }
  for (const heading of required) {
    const title = heading.slice(3)
    if (!(title in sections)) {
      problems.push(`${name}: 缺章节「${title}」`)
    } else if (sections[title].trim().length < 10) {
      problems.push(`${name}: 章节「${title}」没有写内容`)
    }
  }

  const images = []
  for (const match of text.matchAll(/!\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)/g)) {
    const source = match[1].replace(/^<|>$/g, '')
    if (/^https?:/i.test(source)) {
      problems.push(`${name}: 图片必须放在仓库里，不能只引用外链 ${source}`)
      continue
    }
    const target = path.resolve(path.dirname(file), decodeURIComponent(source.split(/[?#]/)[0]))
    if (!target.startsWith(updatesDir + path.sep)) {
      problems.push(`${name}: 图片必须放在 updates/ 下，当前是 ${source}`)
      continue
    }
    if (!existsSync(target) || !statSync(target).isFile() || statSync(target).size === 0) {
      problems.push(`${name}: 图片不存在或为空 ${source}`)
      continue
    }
    images.push(target)
  }
  if (images.length === 0) problems.push(`${name}: 至少要有一张存在的本地图片`)
  const sectionImages = [...(sections['图片'] ?? '').matchAll(/!\[[^\]]*\]\(([^)\s]+)/g)]
  if (sectionImages.length === 0) problems.push(`${name}: 「图片」章节下至少要有一张图`)

  const mtime = statSync(file).mtimeMs
  if (mtime > latest.mtime) latest = { file, mtime, images: images.length }
}

const newer = []
const walk = directory => {
  if (!existsSync(directory)) return
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    if (entry.name.startsWith('.') || skipDirs.has(entry.name)) continue
    const full = path.join(directory, entry.name)
    if (entry.isDirectory()) {
      walk(full)
      continue
    }
    if (!codeExtensions.has(path.extname(entry.name).toLowerCase())) continue
    const mtime = statSync(full).mtimeMs
    if (mtime > latest.mtime + 2000) newer.push({ file: full, mtime })
  }
}
for (const directory of codeRoots) walk(path.join(root, directory))

if (newer.length > 0) {
  newer.sort((a, b) => b.mtime - a.mtime)
  problems.push(
    '源码比最新更新报告新，先补一份报告或在现有报告里写清这次的改动：\n' +
    newer.slice(0, 8).map(item => `  ${rel(item.file)}`).join('\n') +
    (newer.length > 8 ? `\n  ... 共 ${newer.length} 个文件` : '')
  )
}

if (problems.length > 0) fail(problems.join('\n'))

console.log(`GREEN update report: ${rel(latest.file)} (${latest.images} image${latest.images === 1 ? '' : 's'}, ${reports.length} report${reports.length === 1 ? '' : 's'})`)
