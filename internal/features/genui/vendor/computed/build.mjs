import * as esbuild from 'esbuild'
import { readFile, writeFile, mkdir, readdir } from 'node:fs/promises'
import { gzipSync } from 'node:zlib'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { XMLParser } from 'fast-xml-parser'
const root = path.dirname(fileURLToPath(import.meta.url))
const cldr = new XMLParser({ignoreAttributes:false, trimValues:false}).parse(await readFile(path.join(root,'sources/cldr-root.xml'),'utf8')).ldml.numbers
const array = value => value === undefined ? [] : Array.isArray(value) ? value : [value]
const text = value => typeof value === 'string' ? value : value?.['#text']
const pattern = value => array(value).map(v => typeof v === 'object' && v['@_alt'] ? undefined : text(v)).find(v => v !== undefined)
const numberSystems = {}
for (const [category, xmlCategory] of [['symbols','symbols'],['decimal','decimalFormats'],['percent','percentFormats'],['currency','currencyFormats']]) {
  numberSystems[category] = {}
  for (const entry of array(cldr[xmlCategory])) {
    const system = entry['@_numberSystem']
    if (!system) continue
    const alias = entry.alias?.['@_path']?.match(/numberSystem='([^']+)'/)?.[1]
    if (alias) { numberSystems[category][system] = {$alias:alias}; continue }
    if (category === 'symbols') numberSystems[category][system] = Object.fromEntries(Object.entries(entry).filter(([key]) => !key.startsWith('@_')))
    if (category === 'decimal') {
      const length = array(entry.decimalFormatLength).find(v => !v['@_type'])
      numberSystems[category][system] = {standard:pattern(length?.decimalFormat?.pattern)}
    }
    if (category === 'percent') numberSystems[category][system] = pattern(entry.percentFormatLength?.percentFormat?.pattern)
    if (category === 'currency') {
      const length = array(entry.currencyFormatLength).find(v => !v['@_type'])
      const formats = array(length?.currencyFormat)
      const standard = pattern(formats.find(v => !v['@_type'] || v['@_type'] === 'standard')?.pattern)
      const accounting = formats.find(v => v['@_type'] === 'accounting')
      numberSystems[category][system] = {standard, accounting:pattern(accounting?.pattern) ?? standard, $currencySpacingAlias:'latn'}
    }
  }
}
await writeFile(path.join(root,'number-system-root.json'),JSON.stringify(numberSystems))
const bundle = await esbuild.build({
  absWorkingDir: root, entryPoints: ['entry.js'], outfile: 'runtime.js',
  bundle: true, format: 'iife', platform: 'neutral', target: 'es2020', minify: true,
  banner: {js: '/* Official dsh-genui computation + MIT-licensed FormatJS Intl polyfills. */\nvar Intl = globalThis.Intl || (globalThis.Intl = {});'},
  legalComments: 'eof', metafile:true,
  plugins: [{name:'formatjs-unicode-digit-grouping',setup(build) {
    build.onLoad({filter:/[\\/]NumberFormat[\\/]format_to_parts\.js$/}, async ({path: sourcePath}) => {
      let contents = await readFile(sourcePath,'utf8')
      const edits = [
        ['var i = integer.length - primaryGroupingSize;', 'var integerDigits = Array.from(integer);\n    var i = integerDigits.length - primaryGroupingSize;'],
        ['groups.push(integer.slice(i, i + primaryGroupingSize));', "groups.push(integerDigits.slice(i, i + primaryGroupingSize).join(''));"],
        ['groups.push(integer.slice(i, i + secondaryGroupingSize));', "groups.push(integerDigits.slice(i, i + secondaryGroupingSize).join(''));"],
        ['groups.push(integer.slice(0, i + secondaryGroupingSize));', "groups.push(integerDigits.slice(0, i + secondaryGroupingSize).join(''));"],
      ]
      for (const [before,after] of edits) {
        if (contents.split(before).length !== 2) throw new Error('FormatJS Unicode patch no longer matches pinned upstream: '+before)
        contents = contents.replace(before,after)
      }
      return {contents,loader:'js'}
    })
  }}],
})
await mkdir(path.join(root, 'locale-data'), {recursive: true})
const locales = {}
for (const [kind, packageName] of [['number', 'intl-numberformat'], ['plural', 'intl-pluralrules']]) {
  const dir = path.join(root, 'node_modules', '@formatjs', packageName, 'locale-data')
  const names = (await readdir(dir)).filter(name => name.endsWith('.js')).sort()
  locales[kind] = names.map(name => name.slice(0, -3))
  for (const name of names) {
    const source = await readFile(path.join(dir, name), 'utf8')
    const minified = await esbuild.transform(source, {minify: true, target: 'es2020', legalComments: 'none'})
    await writeFile(path.join(root, 'locale-data', `${kind}-${name}.gz`), gzipSync(minified.code, {level: 9}))
  }
}
await writeFile(path.join(root, 'locales.json'), JSON.stringify(locales))
const packageNames = new Set(['cldr-numbers-full'])
for (const input of Object.keys(bundle.metafile.inputs)) {
  const name = input.replaceAll('\\\\','/').match(/(?:^|\/)node_modules\/((?:@[^/]+\/)?[^/]+)/)?.[1]
  if (name) packageNames.add(name)
}
const packages = [...packageNames].sort()
await writeFile(path.join(root,'runtime-inputs.json'),JSON.stringify({packages,inputs:Object.keys(bundle.metafile.inputs)},null,2)+'\n')
let licenses = 'Bundled runtime third-party licenses\n===================================\n'
for (const packageName of packages) {
  const dir = path.join(root, 'node_modules', packageName)
  const metadata = JSON.parse(await readFile(path.join(dir, 'package.json'), 'utf8'))
  const files = await readdir(dir)
  const license = files.find(name => /^LICEN[CS]E(?:\.txt|\.md)?$/i.test(name))
  if (!license) throw new Error('Bundled dependency has no license text: '+packageName)
  licenses += `\n${packageName}@${metadata.version}\n${await readFile(path.join(dir, license), 'utf8')}\n`
}
await writeFile(path.join(root, 'LICENSE-FormatJS.txt'), licenses)
console.log(`Bundled NumberFormat locales: ${locales.number.length}; PluralRules locales: ${locales.plural.length}`)
