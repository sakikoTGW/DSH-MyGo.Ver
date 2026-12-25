import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import vm from 'node:vm'
import { makeTempDir, readJson, runCli } from './helpers.mjs'

function actionCardFixture(t, explicitBody = false) {
  const source = makeTempDir('action-card-source')
  const output = makeTempDir('action-card-output')
  t.after(() => {
    fs.rmSync(source, { recursive: true, force: true })
    fs.rmSync(output, { recursive: true, force: true })
  })
  const entry = path.join(source, 'src', 'client')
  fs.mkdirSync(entry, { recursive: true })
  fs.writeFileSync(path.join(source, 'package.json'), JSON.stringify({
    name: '@mygo-fixture/action-card-parity64',
    version: '0.0.0',
    type: 'module',
    dsh: { client: { platform: 'web', inject: [] } },
  }))
  const bodyValue = explicitBody ? 'Body: (props) => <div>explicit body component</div>,' : 'Body,'
  fs.writeFileSync(path.join(entry, 'index.tsx'), `
export const inject = ['actionCards']
function Body({ proposal, summary, fallback, Folded, act }) {
  if (!proposal.details.valid) return fallback
  return <>
    <div>compiled action card body</div>
    {summary}
    <Folded text={proposal.brief} expandLabel="Expand" collapseLabel="Collapse" />
    <button onClick={() => act('create', { slot: 'sidebar-right' })}>Create compiled card</button>
  </>
}
export function apply(ctx) {
  ctx.inject(['actionCards'], scope => {
    scope.effect(() => scope.actionCards.register({
      action: 'parity64_dynamic_card', locale: 'actionCards', ${bodyValue}
    }), 'parity64 dynamic card')
  })
}
`)
  const result = runCli(['compile', source, '-o', output, '--apply-effects', 'fail'])
  assert.equal(result.status, 0, result.stderr)
  return { output, ir: readJson(path.join(output, 'plugin.ir.json')), logic: fs.readFileSync(path.join(output, 'logic.js'), 'utf8') }
}

test('action cards: compile Body to IR and replay registration with an owned disposer', t => {
  const { ir, logic } = actionCardFixture(t)
  assert.ok(Object.keys(ir.components).length > 0, 'the registered Body must become an IR component')
  assert.ok(Object.values(ir.nodes).some(node => node.ref === 'NativeRenderContent'), 'summary, fallback and Folded need the native content primitive')
  assert.equal(ir.slots.length, 0, 'action card registration is itself a render surface')
  assert.ok(ir.plugin.root, 'renderless registration document needs a valid root')

  const sandbox = vm.createContext({})
  vm.runInContext(logic, sandbox)
  const registrations = []
  const cleanups = []
  sandbox.__np.apply({
    effect(effect) {
      const cleanup = effect()
      if (typeof cleanup === 'function') cleanups.push(cleanup)
      return cleanup
    },
    actionCards: {
      register(descriptor) {
        registrations.push(descriptor)
        return () => { registrations.splice(registrations.indexOf(descriptor), 1) }
      },
    },
    inject(_dependencies, callback) { return callback(Object.create(this)) },
  })
  assert.equal(registrations.length, 1)
  const bodyID = registrations[0].Body
  assert.equal(typeof bodyID, 'string')
  assert.ok(ir.components[bodyID], `replayed Body id ${bodyID} must name compiled IR`)
  assert.equal(registrations[0].action, 'parity64_dynamic_card')
  assert.equal(registrations[0].locale, 'actionCards')
  assert.equal(cleanups.length, 1)
  cleanups[0]()
  assert.equal(registrations.length, 0, 'effect cleanup removes the registered body')
})

test('action cards: explicit Body property is replaced with its compiled IR component id', t => {
  const { ir, logic } = actionCardFixture(t, true)
  const sandbox = vm.createContext({})
  vm.runInContext(logic, sandbox)
  let registration
  sandbox.__np.apply({
    effect(effect) { return effect() },
    actionCards: { register(descriptor) { registration = descriptor; return () => {} } },
    inject(_dependencies, callback) { return callback(Object.create(this)) },
  })
  assert.ok(ir.components[registration.Body])
  assert.equal(typeof registration.Body, 'string')
  assert.notEqual(registration.Body, 'function Body')
})
