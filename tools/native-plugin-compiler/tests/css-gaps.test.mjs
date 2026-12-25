/**
 * CSS gaps: box-sizing, currentColor, em/rem/ch, two-value gap and useCallback.
 *
 * The golden covers the whole document (`UPDATE_GOLDEN=1 node --test`); this
 * file names the input each number comes from, so a change in one conversion
 * fails with the rule that broke instead of a wall of JSON diff.
 */
import assert from 'node:assert/strict'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import vm from 'node:vm'
import { fixturesDir, makeTempDir, readJson, runCli } from './helpers.mjs'

let cached

function artifacts() {
  if (cached !== undefined) return cached
  const outDir = makeTempDir('css-gaps')
  const result = runCli(['compile', path.join(fixturesDir, 'css-gaps'), '-o', outDir])
  assert.equal(result.status, 0, `compile failed:\n${result.stderr}`)
  cached = {
    ir: readJson(path.join(outDir, 'plugin.ir.json')),
    coverage: readJson(path.join(outDir, 'coverage.json')),
    logic: fs.readFileSync(path.join(outDir, 'logic.js'), 'utf8'),
  }
  return cached
}

const styles = () => Object.values(artifacts().ir.styles)
const styleWhere = (predicate) => styles().find(predicate)

test('box-sizing: border-box keeps the declared size (the native default)', () => {
  const boxed = styleWhere((style) => style.width === 100 && style.height === 40 && style.padding?.top === 10)
  assert.ok(boxed, 'no border-box style with the declared 100x40')
  assert.equal(boxed.border.width, 2)
})

test('box-sizing: content-box converts to the border box IR v0 carries', () => {
  // 100x40 content + 10px padding each side + 2px border each side.
  const content = styleWhere((style) => style.width === 124 && style.height === 64)
  assert.ok(content, 'no content-box style converted from 100x40 + 10px padding + 2px border')
  assert.equal(content.border.width, 2)
})

test('currentColor: a block that sets color resolves its own currentColor', () => {
  const tint = styleWhere((style) => typeof style.color === 'string'
    && style.background === style.color && style.border?.color === style.color)
  assert.ok(tint, 'tint style lost currentColor')
  assert.equal(tint.color, '#cfd3d6')
})

test('currentColor: a state patch resolves to the base color', () => {
  const tint = styleWhere((style) => style.color === '#cfd3d6')
  assert.equal(tint.states.hover.border.color, '#cfd3d6')
})

test('currentColor: a child inherits the ancestor class color', () => {
  const owner = styleWhere((style) => style.color === '#adb2b8')
  const child = styleWhere((style) => style.background === '#adb2b8')
  assert.ok(owner, 'no .owner color')
  assert.ok(child, 'child background did not inherit .owner color')
})

test('relative units resolve at the 16px root (em/rem/ch, also inside calc)', () => {
  const action = styleWhere((style) => style.fontSize === 14 && style.width === 80)
  assert.ok(action, 'no .action style with 0.875rem / 10ch')
  assert.equal(action.padding.top, 16) // 1em
  assert.equal(action.gap, 40) // 2.5em
  assert.equal(action.minWidth, 36) // calc(2rem + 4px)
  assert.equal(action.lineHeight, 20) // 1.25em
})

test('two-value gap with equal row/column collapses to one number', () => {
  const root = styleWhere((style) => style.display === 'flex' && style.flexDirection === 'column')
  assert.equal(root.gap, 8)
})

test('useCallback is an owner-local memoized function: stable identity and a working handler', () => {
  const { ir, logic } = artifacts()
  const component = Object.values(ir.components)[0]
  assert.deepEqual(component.hooks.map((hook) => hook.kind), ['state', 'ref', 'ref'])
  assert.deepEqual(component.hooks[0], { kind: 'state', slot: 0, init: false })
  for (const ref of component.hooks.filter((hook) => hook.kind === 'ref')) assert.deepEqual(ref.init, {})

  const button = Object.values(ir.nodes)
    .find((node) => node.kind === 'component' && node.events?.onClick !== undefined)
  assert.ok(button, 'no onClick handler on the button')
  const handlerStart = logic.indexOf(`globalThis.__np["${button.events.onClick}"] = `)
  assert.ok(handlerStart >= 0, `handler ${button.events.onClick} missing from logic.js`)
  const handlerCode = logic.slice(handlerStart, logic.indexOf('\n};', handlerStart) + 3)
  const callbackSlot = Number(/ctx\.state\((\d+)\)\.current\.callback/.exec(handlerCode)?.[1])
  assert.ok(Number.isInteger(callbackSlot), 'handler must dispatch through an owner ref callback')

  const lines = logic.split('\n')
  let memoId
  for (let index = 0; index < lines.length; index += 1) {
    if (!lines[index].includes(`var previous = ctx.state(${callbackSlot}).current;`)) continue
    for (let start = index; start >= 0; start -= 1) {
      const match = /^globalThis\.__np\["(e\d+)"\] = function \(ctx\) \{ return \(\(function \(\) \{/.exec(lines[start])
      if (match) { memoId = match[1]; break }
    }
    break
  }
  assert.ok(memoId, 'no memo expression initializes the callback slot')

  const sandbox = vm.createContext({})
  vm.runInContext(logic, sandbox)
  const np = sandbox.__np
  const state = []
  for (const hook of component.hooks) state[hook.slot] = structuredClone(hook.init)
  const ctx = {
    state: (slot) => state[slot],
    setState: (slot, value) => { state[slot] = typeof value === 'function' ? value(state[slot]) : value },
  }
  np[memoId](ctx)
  assert.equal(state[0], false)
  const first = state[callbackSlot].current.callback
  assert.equal(typeof first, 'function')
  np[memoId](ctx)
  assert.equal(state[callbackSlot].current.callback, first, 'same deps must preserve callback identity')
  np[button.events.onClick](ctx, {})
  assert.equal(state[0], true, 'handler must invoke the memoized callback')
  np[memoId](ctx)
  const second = state[callbackSlot].current.callback
  assert.notEqual(second, first, 'changed deps must replace the callback')
  np[button.events.onClick](ctx, {})
  assert.equal(state[0], false)
})

test('coverage records the new CSS support and the real useCallback metadata', () => {
  const { coverage } = artifacts()
  assert.ok(coverage.supported.cssProperties.some((entry) => entry.startsWith('box-sizing')))
  assert.ok(coverage.supported.cssProperties.some((entry) => entry.includes('currentColor')))
  assert.ok(coverage.supported.cssProperties.some((entry) => entry.includes('em/rem/ch')))
  assert.ok(coverage.supported.hooks.includes('useCallback (owner-local memoized function; Object.is dependencies)'))
  assert.ok(coverage.notes.some((note) => note.includes("useCallback 'toggle' memoized in owner ref slot 2")))
  assert.ok(coverage.notes.some((note) => note.includes('relative units em/rem/ch resolved')))
  assert.ok(coverage.supported.events.includes('onKeyUpCapture'))
  assert.ok(!coverage.unsupported.propForms.includes('dynamic JSX key'))
  assert.equal(coverage.deferred.approximations.length, 0)
})

// ---------------------------------------------------------------- edge cases

/** A throwaway package with one CSS class and one component, for error paths. */
function tempPackage(cssText, body = '<div className={css.x}>a</div>') {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'np-css-gap-'))
  fs.mkdirSync(path.join(dir, 'src', 'client'), { recursive: true })
  fs.writeFileSync(path.join(dir, 'package.json'), JSON.stringify({ name: '@mygo-fixture/temp-css-gap' }), 'utf8')
  fs.writeFileSync(path.join(dir, 'src', 'client', 'Bad.module.css'), cssText, 'utf8')
  fs.writeFileSync(
    path.join(dir, 'src', 'client', 'Bad.tsx'),
    `import css from './Bad.module.css'\n\nexport function Bad({ t }: { t: (key: string) => string }) {\n  return ${body}\n}\n`,
    'utf8',
  )
  fs.writeFileSync(
    path.join(dir, 'src', 'client', 'index.ts'),
    "import { Bad } from './Bad.tsx'\n\nexport function apply(ctx: { slots: { register(options: { name: string }, component: unknown): void } }): void {\n  ctx.slots.register({ name: 'settings.general.item' }, Bad)\n}\n",
    'utf8',
  )
  return { dir, outDir: path.join(dir, 'out') }
}

test('attachment remove control keeps its desktop opacity under a touch-only media list', () => {
  // dsh-client-ui-attachment: AttachmentRail.module.css and ComposerAttachments.module.css.
  const { dir, outDir } = tempPackage(`
    .remove { opacity: 0; }
    .remove:focus-visible { opacity: 1; }
    @media (hover: none), (pointer: coarse) {
      .remove { opacity: 1; }
    }
  `, '<button className={css.remove}>Remove</button>')
  const result = runCli(['compile', dir, '-o', outDir])
  assert.equal(result.status, 0, result.stderr)
  const style = Object.values(readJson(path.join(outDir, 'plugin.ir.json')).styles)[0]
  assert.equal(style.opacity, 0)
  assert.equal(style.states['focus-visible'].opacity, 1)
})

test('pointer media lists match any branch and require every condition within it', () => {
  const { dir, outDir } = tempPackage(`
    .x { width: 10px; height: 10px; }
    @media (hover: none), (any-hover: hover) and (pointer: fine) { .x { width: 20px; } }
    @media (hover: hover), (pointer: coarse) { .x { height: 30px; } }
    @media (hover: hover) and (any-pointer: coarse), (hover: none) { .x { width: 40px; } }
  `)
  const result = runCli(['compile', dir, '-o', outDir])
  assert.equal(result.status, 0, result.stderr)
  const style = Object.values(readJson(path.join(outDir, 'plugin.ir.json')).styles)[0]
  assert.equal(style.width, 20)
  assert.equal(style.height, 30)
})

test('a matching pointer branch does not hide unsupported media queries', () => {
  const { dir, outDir } = tempPackage('@media (hover: hover), (orientation: portrait) { .x { opacity: 1; } }')
  const result = runCli(['compile', dir, '-o', outDir])
  assert.equal(result.status, 1)
  assert.match(result.stderr, /Bad\.module\.css:1:1: error: @media .*orientation.* is not lowered/)
})

test('box-sizing: content-box refuses a percentage size it cannot convert', () => {
  const { dir, outDir } = tempPackage('.x {\n  box-sizing: content-box;\n  width: 100%;\n  padding: 8px;\n}\n')
  const result = runCli(['compile', dir, '-o', outDir])
  assert.equal(result.status, 1)
  assert.match(result.stderr, /Bad\.module\.css:2:3: error: box-sizing: content-box cannot convert width '100%'/)
})

test('box-sizing: content-box converts once, after a later rule adds padding', () => {
  const { dir, outDir } = tempPackage([
    '.x {',
    '  box-sizing: content-box;',
    '  width: 100px;',
    '}',
    '',
    '.x {',
    '  padding: 10px;',
    '}',
    '',
  ].join('\n'))
  const result = runCli(['compile', dir, '-o', outDir])
  assert.equal(result.status, 0, result.stderr)
  const style = Object.values(readJson(path.join(outDir, 'plugin.ir.json')).styles)[0]
  assert.equal(style.width, 120) // 100 content + 10 padding each side, added once
})

test('box-sizing rejects an unknown mode instead of guessing', () => {
  const { dir, outDir } = tempPackage('.x { box-sizing: padding-box; width: 10px; }\n')
  const result = runCli(['compile', dir, '-o', outDir])
  assert.equal(result.status, 1)
  assert.match(result.stderr, /Bad\.module\.css:1:6: error: box-sizing: 'padding-box' is not supported/)
})

test('a two-color 90deg gradient with rgb() colors emits hex stops', () => {
  const { dir, outDir } = tempPackage(
    '.x { background-image: linear-gradient(90deg, rgb(0, 0, 0), rgba(0, 0, 0, 0.5)); }\n',
  )
  const result = runCli(['compile', dir, '-o', outDir])
  assert.equal(result.status, 0, result.stderr)
  const style = Object.values(readJson(path.join(outDir, 'plugin.ir.json')).styles)[0]
  assert.deepEqual(style.backgroundImage, {
    kind: 'linear',
    angle: 90,
    stops: [{ color: '#000000', pos: 0 }, { color: '#00000080', pos: 1 }],
  })
})

test('currentColor in a state patch prefers the patch color over the base color', () => {
  const { dir, outDir } = tempPackage([
    '.x {',
    '  color: var(--dsw-alias-label-secondary);',
    '}',
    '',
    '.x:hover {',
    '  color: var(--dsw-alias-label-primary);',
    '  border-color: currentColor;',
    '}',
    '',
  ].join('\n'))
  const result = runCli(['compile', dir, '-o', outDir])
  assert.equal(result.status, 0, result.stderr)
  const style = Object.values(readJson(path.join(outDir, 'plugin.ir.json')).styles)[0]
  assert.equal(style.color, '#cfd3d6') // label-secondary
  assert.equal(style.states.hover.border.color, '#f9fafb') // label-primary, not the base color
})

test('currentColor without a styled ancestor inherits the theme root text color', () => {
  const { dir, outDir } = tempPackage('.x { background: currentColor; }\n')
  const result = runCli(['compile', dir, '-o', outDir])
  assert.equal(result.status, 0, result.stderr)
  const ir = readJson(path.join(outDir, 'plugin.ir.json'))
  const style = Object.values(ir.styles)[0]
  assert.match(style.background, /^#[0-9a-f]{6,8}$/)
})
