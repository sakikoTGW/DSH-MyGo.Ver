// Rebuild the native regression oracle using Node's independent ICU-backed Intl.
// This file imports neither the vendored runtime nor FormatJS.
import {writeFile} from 'node:fs/promises'
const cases = [
  [1234567.89, {locale:'en-US'}],
  [1234567.89, {locale:'de-DE'}],
  [1234567.89, {locale:'fr-FR'}],
  [1234567.89, {locale:'hi-IN'}],
  [1234567.89, {locale:'ar-EG'}],
  [1234567.89, {locale:'fa-IR'}],
  [1234567.89, {locale:'bn-BD'}],
  [1234567.89, {locale:'en-US-u-nu-arab'}],
  [1234.56, {locale:'en-US-u-nu-arab',style:'currency',currency:'USD'}],
  [0.125, {locale:'en-US-u-nu-arab',style:'percent',maximumFractionDigits:1}],
  [1234567.89, {locale:'en-US-u-nu-arabext'}],
  [1234567.89, {locale:'en-US-u-nu-deva'}],
  [1234567.89, {locale:'en-US-u-nu-thai'}],
  [1234567.89, {locale:'zh-CN-u-nu-hanidec'}],
  [1234.56, {locale:'de-DE-u-nu-arab',style:'currency',currency:'EUR'}],
  [0.125, {locale:'de-DE-u-nu-arab',style:'percent',maximumFractionDigits:1}],
  [1234567.89, {locale:'ar-EG-u-nu-latn'}],
  [1234567.89, {locale:'en-US-u-nu-fullwide'}],
  [1234567.89, {locale:'en-US-u-nu-mathbold'}],
  [120000, {locale:'zh-CN',style:'currency',currency:'CNY',maximumFractionDigits:0}],
  [120000, {locale:'en-US',style:'currency',currency:'USD',maximumFractionDigits:0}],
  [1234.56, {locale:'de-DE',style:'currency',currency:'EUR'}],
  [1234.56, {locale:'fr-FR',style:'currency',currency:'EUR'}],
  [1234.56, {locale:'ja-JP',style:'currency',currency:'JPY'}],
  [1234.5678, {locale:'en-US',style:'currency',currency:'KWD'}],
  [1234.5678, {locale:'en-US',style:'currency',currency:'CLF'}],
  [1234.5678, {locale:'en-US',style:'currency',currency:'XXX'}],
  [1234.5, {locale:'de-CH',style:'currency',currency:'CHF'}],
  [0.125, {locale:'en-US',style:'percent',maximumFractionDigits:1}],
  [0.125, {locale:'de-DE',style:'percent',maximumFractionDigits:1}],
  [0.125, {locale:'ar-EG',style:'percent',maximumFractionDigits:1}],
  [0.125, {locale:'tr-TR',style:'percent',maximumFractionDigits:1}],
  [-1234.56, {locale:'ar-EG',style:'currency',currency:'USD'}],
  [-1234.56, {locale:'sv-SE'}],
  [1.005, {locale:'en-US',minimumFractionDigits:2,maximumFractionDigits:2}],
  [1.2345, {locale:'en-US',minimumFractionDigits:3,maximumFractionDigits:3}],
  [-0.0001, {locale:'en-US',maximumFractionDigits:2}],
  [0, {locale:'en-US',minimumFractionDigits:2}],
  [12.3, {locale:'en-US',minimumFractionDigits:5}],
  [12.3, {locale:'en-US',maximumFractionDigits:0}],
  [1234567.89, {locale:'zh-Hant-TW'}],
  [1234567.89, {locale:'en-IN'}],
  [1234567.89, {locale:'es-MX'}],
  [1234567.89, {locale:'pt-PT'}],
]
const output = {node:process.version, icu:process.versions.icu, cases:cases.map(([value, format]) => {
  const {locale,...options} = format
  return {value, format, expected:new Intl.NumberFormat(locale, options).format(value)}
})}
await writeFile(new URL('intl-reference.json',import.meta.url), JSON.stringify(output,null,2)+'\n')
console.log(`Generated ${output.cases.length} independent ICU formatting expectations`)
