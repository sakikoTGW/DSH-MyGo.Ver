import { createElement } from '../../.tmp/dsh-genui/node_modules/react'
import { createRoot } from '../../.tmp/dsh-genui/node_modules/react-dom/client'
import { GenuiBlock, GenuiActionContext, ErrorBoundary, processGenuiSpec, setGenuiAssetBase } from '../../.tmp/dsh-genui/src/client/embed'

setGenuiAssetBase(new URL('./genui-assets/', document.baseURI).href)
const roots = new Map()
const states = new Map()
window.genuiReference = {
  mount(host, value, onAction) {
    const processed = processGenuiSpec(value)
    if (!processed.spec) throw new Error(JSON.stringify(processed))
    const root = createRoot(host)
    roots.set(host, root)
    root.render(createElement(ErrorBoundary, {}, createElement(GenuiActionContext.Provider, { value: onAction }, createElement(GenuiBlock, { spec: processed.spec, stateKey: host.id, initialState: states.get(host.id), onStateSnapshot: state => states.set(host.id, state), animateEntrance: false }))))
    host.dataset.ready = 'true'
  },
  unmount(host) { const root = roots.get(host); if (root) { root.unmount(); roots.delete(host) } },
}
window.dispatchEvent(new Event('genui-reference-ready'))
