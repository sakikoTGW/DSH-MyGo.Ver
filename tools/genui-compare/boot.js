(() => {
  const rows = [...document.querySelectorAll('.component-row')]
  const mounted = new Set()
  const near = new Set()
  let catalog = [], nativeReady = false, referenceReady = false
  const setStatus = (id, text) => { document.getElementById(id).textContent = text }
  const fail = (host, error) => { host.replaceChildren(Object.assign(document.createElement('div'), { className: 'error', textContent: String(error?.stack || error) })); host.dataset.error = 'true' }
  const report = (side, type, action) => { const out = document.getElementById(`action-${side}-${type}`); out.textContent = JSON.stringify(action); out.classList.add('changed'); out.dataset.events = String(Number(out.dataset.events || 0) + 1) }
  const entries = new Map()
  function mount(row) {
    const type = row.dataset.type, entry = entries.get(type)
    if (!entry || row.hidden) return
    const official = document.getElementById(`official-${type}`), native = document.getElementById(`native-${type}`)
    if (referenceReady && !official.dataset.mounted) {
      try { official.replaceChildren(); window.genuiReference.mount(official, entry.spec, (action, payload) => report('official', type, { action, payload })); official.dataset.mounted = 'true' } catch (error) { fail(official, error) }
    }
    if (nativeReady && !native.dataset.mounted) {
      try { native.replaceChildren(); const status = window.genuiNative.mount(native.id, JSON.stringify(entry.spec)); if (status !== 'mounted') throw Error(status); native.dataset.mounted = 'true'; mounted.add(row) } catch (error) { fail(native, error) }
    }
  }
  function unmount(row) {
    const type = row.dataset.type
    const native = document.getElementById(`native-${type}`)
    if (native.dataset.mounted && window.genuiNative) {
      window.genuiNative.unmount(native.id); native.replaceChildren(); delete native.dataset.mounted; delete native.dataset.ready
      native.append(Object.assign(document.createElement('span'), { className: 'loading', textContent: '滚动至此处后恢复控件' })); mounted.delete(row)
    }
    const official = document.getElementById(`official-${type}`)
    if (official.dataset.mounted && window.genuiReference) { window.genuiReference.unmount(official); delete official.dataset.mounted; delete official.dataset.ready }
  }
  function refresh() { for (const row of [...mounted]) if (!near.has(row) || row.hidden) unmount(row); for (const row of near) mount(row) }
  const observer = new IntersectionObserver(changes => { for (const item of changes) { if (item.isIntersecting) near.add(item.target); else near.delete(item.target) } refresh() }, { rootMargin: '80px 0px' })
  rows.forEach(row => observer.observe(row))
  function filter() {
    const query = document.getElementById('search').value.toLowerCase().trim(), group = document.getElementById('group').value
    for (const row of rows) { row.hidden = !!((query && !row.querySelector('h2').textContent.toLowerCase().includes(query)) || (group && row.dataset.group !== group)); if (row.hidden) unmount(row) }
    document.getElementById('visible-count').textContent = `${rows.filter(row => !row.hidden).length} / 65 项`
    refresh()
  }
  document.getElementById('search').addEventListener('input', filter)
  document.getElementById('group').addEventListener('change', filter)
  window.addEventListener('genui-reference-ready', () => { referenceReady = true; setStatus('reference-status', '官方渲染器：已就绪'); refresh() })
  window.addEventListener('genui-native-ready', () => { nativeReady = true; setStatus('native-status', 'MyGo：实际 Go 控件已就绪'); refresh() })
  window.addEventListener('genui-native-action', event => { const detail = JSON.parse(event.detail); report('native', detail.host.replace('native-', ''), detail.action) })
  window.addEventListener('error', event => { setStatus('native-status', `页面错误：${event.message}`) })
  Promise.all([fetch('catalog.json').then(response => { if (!response.ok) throw Error(`catalog HTTP ${response.status}`); return response.json() }), fetch('native.wasm').then(response => { if (!response.ok) throw Error(`WASM HTTP ${response.status}`); return response.arrayBuffer() })]).then(async ([data, bytes]) => {
    catalog = data; for (const entry of catalog) entries.set(entry.type, entry)
    if (catalog.length !== 65 || rows.length !== 65) throw Error(`完整性错误：JSON ${catalog.length} / 页面 ${rows.length}，必须都是 65`)
    refresh()
    const go = new Go()
    const result = await WebAssembly.instantiate(bytes, go.importObject)
    go.run(result.instance).catch(error => { setStatus('native-status', `MyGo 运行时错误：${error.message}`); for (const row of mounted) fail(document.getElementById(`native-${row.dataset.type}`), error) })
  }).catch(error => { setStatus('native-status', `MyGo 加载失败：${error.message}`); console.error(error) })
  window.genuiCompare = { types: rows.map(row => row.dataset.type), mountType(type) { const row = rows.find(row => row.dataset.type === type); if (!row) throw Error(`unknown type ${type}`); row.scrollIntoView({ behavior: 'instant', block: 'center' }); near.add(row); mount(row) }, report }
})()
