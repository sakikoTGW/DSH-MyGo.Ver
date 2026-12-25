import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import { makeTempDir, readJson, runCli } from './helpers.mjs'
import { createCtx, loadPlugin, render, runHandler } from './reference-renderer.mjs'

function installedFixture(t, name) {
  const dir = makeTempDir('installed-helper')
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }))
  const scope = path.join(dir, 'node_modules', '@deepseek-ai')
  const helper = path.join(scope, name)
  const pkg = path.join(scope, 'dsh-client-ui-fixture')
  const entry = path.join(pkg, 'src', 'client')
  fs.mkdirSync(path.join(helper, 'src'), { recursive: true })
  fs.mkdirSync(entry, { recursive: true })
  fs.writeFileSync(path.join(pkg, 'package.json'), JSON.stringify({ name: '@deepseek-ai/dsh-client-ui-fixture' }))
  return { pkg, helper, entry, output: path.join(dir, 'out') }
}

test('a published DSH utility is inlined from source without executing its JS entry', t => {
  const { pkg, helper, entry, output } = installedFixture(t, 'dsh-util-example')
  fs.writeFileSync(path.join(helper, 'package.json'), JSON.stringify({
    name: '@deepseek-ai/dsh-util-example',
    exports: { '.': './index.js', './src/*': './src/*' },
  }))
  fs.writeFileSync(path.join(helper, 'index.js'), 'throw new Error("must not execute package JS")')
  fs.writeFileSync(path.join(helper, 'src/index.ts'), 'export function double(n: number) { return n * 2 }')
  fs.writeFileSync(path.join(entry, 'index.tsx'), `
    import { double as twice } from '@deepseek-ai/dsh-util-example'
    function Row({ count }) { return <span>{twice(count)}</span> }
    export function apply(ctx) { ctx.slots.register({ name: 'shell.overlay', id: 'test' }, Row) }
  `)
  const compile = () => runCli(['compile', pkg, '-o', output])
  const result = compile()
  assert.equal(result.status, 0, result.stderr)
  const { ir, np } = loadPlugin(output)
  const ctx = createCtx({ np, props: { count: 12 } })
  assert.equal(render(ir, np, ctx, Object.values(ir.components)[0].render).children[0].value, '24')

  fs.writeFileSync(path.join(helper, 'src/index.ts'), 'export function double(n: number) { return notAvailable(n) }')
  const unsupported = compile()
  assert.equal(unsupported.status, 1)
  assert.match(unsupported.stderr, /dsh-util-example\/src\/index\.ts:1:\d+: error: function 'notAvailable'/)
})

test('installed ScheduleDeleteToast compiles and preserves every outcome', {
  skip: !process.env.DSH_MYGO_RUNTIME_ROOT && 'set DSH_MYGO_RUNTIME_ROOT to exercise the installed DSH package',
}, t => {
  const { pkg, helper, entry, output } = installedFixture(t, 'dsh-util-values')
  const scope = path.join(process.env.DSH_MYGO_RUNTIME_ROOT, 'node_modules', '@deepseek-ai')
  for (const file of ['package.json', 'src/index.ts']) {
    fs.copyFileSync(path.join(scope, 'dsh-util-values', file), path.join(helper, file))
  }
  // Use the original TSX with an isolated slot. The store and Host are inputs to this component test.
  fs.copyFileSync(path.join(scope, 'dsh-client-ui-schedule/src/client/DeleteToast.tsx'), path.join(entry, 'DeleteToast.tsx'))
  fs.writeFileSync(path.join(entry, 'index.ts'), `
    import { ScheduleDeleteToast } from './DeleteToast.tsx'
    export function apply(ctx) {
      ctx.slots.register({ name: 'shell.overlay', id: 'schedule.delete-toast' }, ScheduleDeleteToast)
    }
  `)
  const result = runCli(['compile', pkg, '-o', output])
  assert.equal(result.status, 0, result.stderr)
  assert.deepEqual(readJson(path.join(output, 'coverage.json')).deferred.approximations, [])
  const { ir, np } = loadPlugin(output)
  const root = Object.values(ir.components)[0].render
  let toast = null
  const ctx = createCtx({ np, props: { useToast: select => select(toast), dismiss: () => { toast = null } } })
  const draw = () => render(ir, np, ctx, root)
  assert.equal(draw().value, '')
  for (const [kind, count, message] of [
    ['deleted', 1, 'deleted'], ['deleteFailed', 1, 'deleteFailed'], ['clearFailed', 1, 'clearFailed'],
    ['cleared', 0, 'clearedNone'], ['cleared', 1, 'cleared.one'], ['cleared', 2, 'cleared.other'],
  ]) {
    toast = { kind, count, seq: 1 }
    const row = draw()
    assert.equal(row.ref, 'Toast')
    assert.equal(row.props.text, 't:toast.' + message)
    runHandler(np, ctx, row.events.onDone)
    assert.equal(toast, null)
  }
  toast = { kind: 'unexpected' }
  assert.throws(draw, /unreachable variant.*unexpected/)
})
