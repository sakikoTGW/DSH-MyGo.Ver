import { readFile, writeFile } from 'node:fs/promises'

const values = {
  VERSION: '0.2.3-beta.1',
  DSH: '0.3.0-rc.4',
  RELEASE: 'https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/tag/nightly',
}
const template = await readFile(new URL('./source.html', import.meta.url), 'utf8')
const page = template.replace(/{{(\w+)}}/g, (_, key) => {
  if (!Object.hasOwn(values, key)) throw new Error(`Unknown overview variable ${key}`)
  return values[key]
})
await writeFile(new URL('../index.html', import.meta.url), page, 'utf8')
