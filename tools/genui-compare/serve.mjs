import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { gzipSync } from 'node:zlib'
import { stat } from 'node:fs/promises'
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../.tmp/genui-catalog')
const wasmPath = path.join(root, 'native.wasm')
let compressedWasm = null
async function currentWasm() {
  const { mtimeMs, size } = await stat(wasmPath)
  if (!compressedWasm || compressedWasm.mtimeMs !== mtimeMs || compressedWasm.size !== size) {
    compressedWasm = { mtimeMs, size, bytes: gzipSync(Buffer.from(await Bun.file(wasmPath).arrayBuffer())) }
  }
  return compressedWasm.bytes
}
const server = Bun.serve({ hostname: '127.0.0.1', port: Number(process.env.GENUI_COMPARE_PORT || 3093), async fetch(request) {
  const pathname = decodeURIComponent(new URL(request.url).pathname)
  const relative = pathname === '/' ? 'components.html' : pathname.replace(/^\/+/, '')
  const target = path.resolve(root, relative)
  const headers = { 'Access-Control-Allow-Origin': '*', 'Cache-Control': 'no-store' }
  if (!target.startsWith(root + path.sep)) return new Response('Forbidden', { status: 403, headers })
  if (relative === 'native.wasm' && request.headers.get('accept-encoding')?.includes('gzip')) return new Response(await currentWasm(), { headers: { ...headers, 'Content-Type': 'application/wasm', 'Content-Encoding': 'gzip' } })
  const file = Bun.file(target)
  if (!await file.exists()) return new Response(`Not found: ${relative}`, { status: 404, headers })
  if (relative.endsWith('.js')) headers['Content-Type'] = 'text/javascript; charset=utf-8'
  if (relative.endsWith('.wasm')) headers['Content-Type'] = 'application/wasm'
  headers['Accept-Ranges'] = 'bytes'
  const range = request.headers.get('range')
  if (range) {
    const match = /^bytes=(\d*)-(\d*)$/.exec(range)
    if (!match || (!match[1] && !match[2])) return new Response(null, { status: 416, headers: { ...headers, 'Content-Range': `bytes */${file.size}` } })
    const start = match[1] ? Number(match[1]) : Math.max(0, file.size - Number(match[2]))
    const end = match[1] && match[2] ? Math.min(file.size - 1, Number(match[2])) : file.size - 1
    if (!Number.isSafeInteger(start) || !Number.isSafeInteger(end) || start < 0 || start >= file.size || end < start) return new Response(null, { status: 416, headers: { ...headers, 'Content-Range': `bytes */${file.size}` } })
    return new Response(request.method === 'HEAD' ? null : file.slice(start, end + 1), { status: 206, headers: { ...headers, 'Content-Type': headers['Content-Type'] || file.type, 'Content-Length': String(end - start + 1), 'Content-Range': `bytes ${start}-${end}/${file.size}` } })
  }
  headers['Content-Length'] = String(file.size)
  return new Response(request.method === 'HEAD' ? null : file, { headers })
} })
console.log(`GenUI comparison ready: ${server.url}components.html`)
