import fs from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const root = path.resolve(here, '../..')
const out = path.join(root, '.tmp/genui-catalog')
const catalog = JSON.parse(await fs.readFile(path.join(root, 'internal/features/genui/catalog.json'), 'utf8'))
if (catalog.length !== 65 || new Set(catalog.map(x => x.type)).size !== 65) throw Error('The comparison must include all 65 official types.')
const esc = text => String(text).replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;')
await fs.mkdir(out, { recursive: true })
const result = await Bun.build({ entrypoints: [path.join(here, 'official.tsx')], outdir: out, naming: 'reference.[ext]', format: 'iife', target: 'browser', minify: true, define: { 'process.env.NODE_ENV': JSON.stringify('production'), 'process.env': '{}' } })
if (!result.success) { console.error(result.logs); process.exit(1) }
await fs.cp(path.join(root, '.tmp/dsh-genui/lib/assets'), path.join(out, 'genui-assets'), { recursive: true })
for (const name of ['tokens.css', 'app.css', 'boot.js']) await fs.copyFile(path.join(here, name), path.join(out, name))
await fs.writeFile(path.join(out, 'catalog.json'), JSON.stringify(catalog))
const groups = [...new Set(catalog.map(x => x.group))]
const rows = catalog.map((entry, index) => `<section class="component-row" id="row-${esc(entry.type)}" data-type="${esc(entry.type)}" data-group="${esc(entry.group)}" style="--surface-height:${Math.max(entry.height + 50, entry.type === 'image' || entry.type === 'video' ? 560 : 170)}px"><div class="row-heading"><h2><span class="ordinal">${String(index + 1).padStart(2, '0')}</span>${esc(entry.type)}<span class="label">${esc(entry.label)}</span></h2><span class="group">${esc(entry.group)}</span></div><div class="pair"><article class="cell"><div class="engine-label">官方 GenUI <span>React · 0.17.0</span></div><div class="surface reference" id="official-${esc(entry.type)}"><span class="loading">滚动至此处后启动</span></div><output class="action" id="action-official-${esc(entry.type)}">等待操作</output></article><article class="cell"><div class="engine-label">MyGo <span>${entry.type === 'visual' ? 'Go + 隔离 HTML 沙箱' : 'Go · 原生 MyGo / WASM'}</span></div><div class="surface native" id="native-${esc(entry.type)}" data-mygo-theme="light"><span class="loading">滚动至此处后启动</span></div><output class="action" id="action-native-${esc(entry.type)}">等待操作</output></article></div><details class="source"><summary>查看两侧共用的 JSON</summary><pre>${esc(JSON.stringify(entry.spec, null, 2))}</pre></details></section>`).join('\n')
const template = await fs.readFile(path.join(here, 'template.html'), 'utf8')
const html = template.replace('{{GROUPS}}', groups.map(g => `<option>${esc(g)}</option>`).join('')).replace('{{ROWS}}', rows)
await fs.writeFile(path.join(out, 'components.html'), html)
console.log(JSON.stringify({ output: out, components: catalog.length, rows: rows.match(/class="component-row"/g).length, bundled: result.outputs.map(x => path.basename(x.path)) }))
