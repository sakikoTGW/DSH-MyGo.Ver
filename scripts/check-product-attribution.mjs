import { readFile, readdir } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const defaultRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const requiredSources = [
  'promo/plan.md',
  'promo/site/index.html',
  'promo/overview/_build/build.mjs',
  'promo/overview/_build/source.html',
]
const sourceExtensions = new Set(['.html', '.md', '.mjs', '.svg'])
const ignoredRelativePaths = new Set([
  'promo/duo/_build/source.html', // legacy local snapshot, not a product page
])
const ignoredDirectories = new Set([
  '.git', 'node_modules', 'vendor', '_vendor', 'illustration-library',
])
const isIgnoredDirectory = (name) => ignoredDirectories.has(name) || name.endsWith('_files')
const rules = [
  {
    id: 'single-window-claim',
    description: 'Do not claim MyGo newly gathered DSH workflows into one window.',
    expression: /(?:会话|轨迹|终端|文件|子智能体)[^。\n]{0,55}(?:收进|放进|装进|集中到|都塞进)[^。\n]{0,18}(?:一个|同一个|单个)[^。\n]{0,8}窗口/giu,
  },
  {
    id: 'invented-context-switching-pain',
    description: 'Do not invent a browser/terminal/file-manager switching problem for DSH users.',
    expression: /(?:对话|会话)在浏览器里[^。\n]{0,100}(?:终端|命令行)[^。\n]{0,80}(?:文件管理器|第三个窗口)|(?:以前|原来)[^。\n]{0,40}(?:子智能体|智能体团队|团队协作|并行任务)[^。\n]{0,40}(?:开三个终端|开多个终端|多个终端)[^。\n]{0,30}(?:现在|而现在)[^。\n]{0,20}窗口/giu,
  },
  {
    id: 'new-dsh-capability-claim',
    description: 'Do not present a DSH-owned workflow as a capability invented by MyGo.',
    expression: /(?:MyGo|DSH-MyGo)[^。\n]{0,24}(?:首创|首次实现|新造|新增|带来|发明|自带)[^。\n]{0,20}(?:会话|对话|轨迹|工具调用|终端|子智能体|团队协作|定时任务|Agent 循环)/giu,
  },
]

function parseRoot(args) {
  const index = args.indexOf('--root')
  if (index < 0) return defaultRoot
  if (!args[index + 1]) throw new Error('Usage: node scripts/check-product-attribution.mjs [--root <project-root>]')
  return path.resolve(args[index + 1])
}

async function collectFiles(directory, root, files = []) {
  const entries = await readdir(directory, { withFileTypes: true })
  for (const entry of entries) {
    if (entry.isDirectory() && isIgnoredDirectory(entry.name)) continue
    const absolute = path.join(directory, entry.name)
    if (entry.isDirectory()) {
      await collectFiles(absolute, root, files)
      continue
    }
    if (!entry.isFile() || !sourceExtensions.has(path.extname(entry.name).toLowerCase())) continue
    const relative = path.relative(root, absolute).split(path.sep).join('/')
    if (ignoredRelativePaths.has(relative)) continue
    files.push({ absolute, relative })
  }
  return files
}

function visibleCopy(source) {
  const text = source
    .replace(/data:image\/[^;]+;base64,[a-z\d+/=\s]+(?=["'])/giu, (payload) => '\n'.repeat((payload.match(/\n/g) || []).length))
    .replace(/<!--[\s\S]*?-->|<[^>]*>/g, (tag) => '\n'.repeat((tag.match(/\n/g) || []).length) + ' ')
    .replace(/&nbsp;|&#160;/gi, ' ')
    .replace(/&amp;/gi, '&')
  let normalized = ''
  const offsets = []
  for (let index = 0; index < text.length;) {
    if (/\s/u.test(text[index])) {
      const start = index++
      while (index < text.length && /\s/u.test(text[index])) index++
      normalized += ' '
      offsets.push(start)
      continue
    }
    normalized += text[index]
    offsets.push(index)
    index++
  }
  return { normalized, offsets }
}

export async function auditProject(root) {
  const promoRoot = path.join(root, 'promo')
  const missing = []
  for (const relative of requiredSources) {
    try {
      await readFile(path.join(root, relative), 'utf8')
    } catch {
      missing.push(relative)
    }
  }
  if (missing.length) {
    return { errors: missing.map(file => ({ file, line: 1, rule: 'required-source', description: 'Required promotional source is missing; refusing to silently skip the audit.' })), checked: 0 }
  }

  const sources = await collectFiles(promoRoot, root)
  const errors = []
  for (const { absolute, relative } of sources) {
    const source = await readFile(absolute, 'utf8')
    const { normalized, offsets } = visibleCopy(source)
    for (const rule of rules) {
      rule.expression.lastIndex = 0
      let match
      while ((match = rule.expression.exec(normalized)) !== null) {
        const sourceOffset = offsets[match.index] ?? 0
        const line = source.slice(0, sourceOffset).split('\n').length
        errors.push({ file: relative, line, rule: rule.id, description: rule.description })
        if (match[0].length === 0) rule.expression.lastIndex++
      }
    }
  }
  return { errors, checked: sources.length }
}

async function main() {
  let root
  try {
    root = parseRoot(process.argv.slice(2))
  } catch (error) {
    console.error(error.message)
    process.exitCode = 2
    return
  }
  let result
  try {
    result = await auditProject(root)
  } catch (error) {
    console.error(`RED product attribution: audit failed: ${error.message}`)
    process.exitCode = 2
    return
  }
  if (result.errors.length) {
    for (const error of result.errors) {
      console.error(`RED product attribution: ${error.file}:${error.line} [${error.rule}] ${error.description} State that the workflow belongs to DSH; describe MyGo's Go/MyGo Windows desktop implementation, DSH runtime integration, or verified desktop integration separately.`)
    }
    process.exitCode = 1
    return
  }
  console.log(`GREEN product attribution: checked ${result.checked} promotional source files; DSH workflows and MyGo desktop implementation are distinguished.`)
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await main()
