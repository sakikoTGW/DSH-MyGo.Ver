#!/usr/bin/env node
// Local release feed for the DSH-MyGo test channel. Serves the latest manifest
// and the matching shell artifact with no caching, so an update check always
// observes the file currently on disk.
import http from 'node:http'
import { createReadStream, existsSync, statSync, unlinkSync, writeFileSync } from 'node:fs'
import path from 'node:path'

const args = process.argv.slice(2)
const option = (name, fallback) => {
  const index = args.indexOf(name)
  return index < 0 ? fallback : args[index + 1]
}
const root = path.resolve(option('--dir', '.research/test-channel/feed'))
const host = option('--host', '127.0.0.1')
const port = Number(option('--port', '8765'))
const pidFile = option('--pid-file', '')
if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error('invalid --port: ' + port)
if (!existsSync(root) || !statSync(root).isDirectory()) throw new Error('feed directory does not exist: ' + root)

const types = {
  '.json': 'application/json; charset=utf-8',
  '.exe': 'application/vnd.microsoft.portable-executable',
  '.zip': 'application/zip',
  '.txt': 'text/plain; charset=utf-8'
}

const server = http.createServer((request, response) => {
  if (request.method !== 'GET' && request.method !== 'HEAD') {
    response.writeHead(405, { Allow: 'GET, HEAD' }).end()
    return
  }
  let pathname
  try {
    pathname = decodeURIComponent(new URL(request.url ?? '/', 'http://' + host).pathname)
  } catch {
    response.writeHead(400).end()
    return
  }
  const relative = pathname === '/' ? 'latest.json' : pathname.replace(/^\/+/, '')
  const file = path.resolve(root, relative)
  if (file !== root && !file.startsWith(root + path.sep)) {
    response.writeHead(403).end()
    return
  }
  if (!existsSync(file) || !statSync(file).isFile()) {
    response.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' }).end('not found\n')
    return
  }
  const stat = statSync(file)
  response.writeHead(200, {
    'Content-Type': types[path.extname(file).toLowerCase()] ?? 'application/octet-stream',
    'Content-Length': stat.size,
    'Cache-Control': 'no-store, max-age=0',
    'X-DSH-MyGo-Feed': path.basename(file)
  })
  if (request.method === 'HEAD') {
    response.end()
    return
  }
  const stream = createReadStream(file)
  stream.on('error', () => response.destroy())
  stream.pipe(response)
})

server.listen(port, host, () => {
  if (pidFile) writeFileSync(pidFile, String(process.pid) + '\n', 'ascii')
  console.log(`DSH-MyGo test feed: http://${host}:${port}/latest.json`)
  console.log(`serving: ${root}`)
})

const stop = () => server.close(() => process.exit(0))
process.on('SIGINT', stop)
process.on('SIGTERM', stop)
process.on('exit', () => {
  if (!pidFile) return
  try { unlinkSync(pidFile) } catch { /* already gone */ }
})
