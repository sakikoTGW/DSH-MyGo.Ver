import '@formatjs/intl-getcanonicallocales/polyfill-force.js'
import '@formatjs/intl-locale/polyfill-force.js'
import '@formatjs/intl-pluralrules/polyfill-force.js'
import '@formatjs/intl-numberformat/polyfill-force.js'
import { match } from '@formatjs/intl-localematcher'
import { digitMapping } from '@formatjs/ecma402-abstract/NumberFormat/digit-mapping.generated.js'
import numberSystemRoots from './number-system-root.json'
import { buildComputedGraph, evaluateComputed, resolveComputedSpec, getComputedInputIds, getDuplicateComputedInputIds } from './sources/computed.ts'
import { GENUI_COMPUTED_CELL, GENUI_CHECKBOX_VALUE } from './sources/spec.ts'
import { walkGenuiNodes } from './sources/walk-spec.ts'
import { validateComputedReferences } from './sources/guard-computed.ts'
import { parseDecimalNumber } from './sources/safe-math.ts'

// Official guard.ts repairComputedFields format subset, with the same bounds.
// Formula declarations remain intact so buildComputedGraph can report their errors.
function repairFormat(raw) {
  if (raw === null || typeof raw !== 'object' || Array.isArray(raw)) return undefined
  const style = ['decimal', 'currency', 'percent'].includes(raw.style) ? raw.style : 'decimal'
  const currency = typeof raw.currency === 'string' && /^[A-Z]{3}$/.test(raw.currency) ? raw.currency : undefined
  let locale
  if (typeof raw.locale === 'string' && raw.locale.length <= 35) {
    try { if (Intl.getCanonicalLocales(raw.locale).length === 1) locale = raw.locale } catch {}
  }
  const digits = value => typeof value === 'number' && Number.isFinite(value) ? Math.max(0, Math.min(12, Math.trunc(value))) : undefined
  const minimumFractionDigits = digits(raw.minimumFractionDigits)
  const maximumFractionDigits = digits(raw.maximumFractionDigits)
  if ((style === 'currency' && currency === undefined) || (minimumFractionDigits !== undefined && maximumFractionDigits !== undefined && minimumFractionDigits > maximumFractionDigits)) return undefined
  return {style, ...(currency === undefined ? {} : {currency}), ...(locale === undefined ? {} : {locale}), ...(minimumFractionDigits === undefined ? {} : {minimumFractionDigits}), ...(maximumFractionDigits === undefined ? {} : {maximumFractionDigits})}
}
function readSpec(raw) {
  const spec = JSON.parse(raw)
  spec.items ??= []
  spec.computed = (spec.computed ?? []).map(definition => ({...definition, format: repairFormat(definition.format)}))
  return spec
}
const formatterCache = new Map()
const OfficialNumberFormat = Intl.NumberFormat
function CachedNumberFormat(locales, options) {
  const key = JSON.stringify([locales, options])
  if (formatterCache.has(key)) return formatterCache.get(key)
  const formatter = new OfficialNumberFormat(locales, options)
  if (formatterCache.size >= 512) formatterCache.delete(formatterCache.keys().next().value)
  formatterCache.set(key, formatter)
  return formatter
}
Object.setPrototypeOf(CachedNumberFormat, OfficialNumberFormat)
CachedNumberFormat.prototype = OfficialNumberFormat.prototype
CachedNumberFormat.__addLocaleData = (...data) => {
  for (const locale of data) {
    const numbers = locale.data.numbers
    for (const category of ['symbols','decimal','percent','currency']) {
      const fill = (system, depth = 0) => {
        if (numbers[category][system] !== undefined) return numbers[category][system]
        if (depth > 4) return undefined
        const root = numberSystemRoots[category][system]
        if (root === undefined) return undefined
        let value
        if (root.$alias) value = fill(root.$alias, depth + 1)
        else if (category === 'currency') {
          const {$currencySpacingAlias, ...patterns} = root
          value = {...patterns, currencySpacing:fill($currencySpacingAlias, depth + 1)?.currencySpacing}
        } else value = root
        if (value !== undefined) numbers[category][system] = value
        return value
      }
      for (const system of Object.keys(digitMapping)) fill(system)
    }
    const supported = Object.keys(numbers.symbols).filter(system => Object.hasOwn(digitMapping, system))
    locale.data.nu = [...new Set([...locale.data.nu, ...supported])]
    numbers.nu = [...locale.data.nu]
  }
  OfficialNumberFormat.__addLocaleData(...data)
  formatterCache.clear()
}
Intl.NumberFormat = CachedNumberFormat

const localeCache = new Map()
function localeNames(locale, numberNames, pluralNames) {
  const key = locale ?? 'en'
  if (localeCache.has(key)) return localeCache.get(key)
  const requested = Intl.getCanonicalLocales(key)
  const choose = names => {
    // A direct CLDR locale match needs no distance calculation.
    const base = new Intl.Locale(requested[0] ?? 'en').baseName
    if (names.includes(base)) return base
    const language = new Intl.Locale(base).language
    const related = names.filter(name => name.split('-')[0] === language)
    if (related.length === 1) return related[0]
    const maximized = new Intl.Locale(base).maximize().baseName
    const equivalent = related.find(name => new Intl.Locale(name).maximize().baseName === maximized)
    if (equivalent !== undefined) return equivalent
    if (names.includes(language) && new Intl.Locale(base).maximize().baseName === new Intl.Locale(language).maximize().baseName) return language
    return match(requested, names, 'en', {algorithm: 'best fit'})
  }
  const names = [choose(numberNames), choose(pluralNames)]
  localeCache.set(key, names)
  return names
}
// Preserve symbol-authenticated cells across JSON transport without accepting
// author-supplied lookalike {value, formatted} objects as computed cells.
function transport(value, path, cells) {
  if (value === null || typeof value !== 'object') return value
  if (Array.isArray(value)) return value.map((entry, i) => transport(entry, `${path}/${i}`, cells))
  if (Object.hasOwn(value, GENUI_COMPUTED_CELL) && value[GENUI_COMPUTED_CELL] === true) cells.push(path)
  const out = Object.fromEntries(Object.entries(value).map(([key, entry]) => [key, transport(entry, `${path}/${key.replaceAll('~', '~0').replaceAll('/', '~1')}`, cells)]))
  if (Object.hasOwn(value, GENUI_CHECKBOX_VALUE)) out['\u0000genui.computed:checkbox-value'] = value[GENUI_CHECKBOX_VALUE]
  return out
}
globalThis.__nativeComputed = {
  evaluate(raw, fields) { return JSON.stringify(evaluateComputed(readSpec(raw), JSON.parse(fields))) },
  resolve(raw, evaluation) {
    const cells = []
    const spec = transport(resolveComputedSpec(readSpec(raw), JSON.parse(evaluation)), '', cells)
    return JSON.stringify({spec, cells})
  },
  graph(definitions, inputs, duplicates, external = false) {
    return JSON.stringify(buildComputedGraph(JSON.parse(definitions), new Set(JSON.parse(inputs)), new Set(JSON.parse(duplicates)), external))
  },
  inputs(raw) {
    const spec = readSpec(raw)
    const numeric = []
    const secrets = []
    const options = Object.create(null)
    walkGenuiNodes(spec, node => {
      if (node.type === 'input' && node.inputType === 'number' && typeof node.id === 'string') numeric.push(node.id)
      if (node.type === 'input' && node.inputType === 'password' && typeof node.id === 'string') secrets.push(node.id)
      if (node.type === 'select' && typeof node.id === 'string') options[node.id] = node.options
    })
    return JSON.stringify({inputs: [...getComputedInputIds(spec)], duplicates: getDuplicateComputedInputIds(spec), numeric, secrets, options})
  },
  localeNames(locale, numbers, plurals) { return JSON.stringify(localeNames(locale || undefined, JSON.parse(numbers), JSON.parse(plurals))) },
  validate(raw, external) {
    const source = JSON.parse(raw)
    const spec = readSpec(raw)
    const errors = []
    if ((source.computed ?? []).length > 50) errors.push('spec.computed exceeds 50 fields')
    for (const [index, formula] of (source.computed ?? []).slice(0, 50).entries()) {
      const at = `spec.computed[${index}]`
      if (!/^[A-Za-z_][A-Za-z0-9_]{0,63}$/.test(formula.id)) errors.push(`${at}.id must be a field name of at most 64 characters`)
      if (formula.expr.length > 512) errors.push(`${at}.expr exceeds 512 characters`)
      const format = formula.format
      if (format) {
        if (format.style !== undefined && !['decimal', 'currency', 'percent'].includes(format.style)) errors.push(`${at}.format.style must be decimal, currency, or percent`)
        if (format.style === 'currency' && !/^[A-Z]{3}$/.test(format.currency ?? '')) errors.push(`${at}.format.currency must be a three-letter uppercase currency code`)
        if (format.locale !== undefined) {
          try { if (format.locale.length > 35 || Intl.getCanonicalLocales(format.locale).length !== 1) errors.push(`${at}.format.locale is invalid`) }
          catch { errors.push(`${at}.format.locale is invalid`) }
        }
        for (const key of ['minimumFractionDigits', 'maximumFractionDigits']) {
          if (format[key] !== undefined && (!Number.isInteger(format[key]) || format[key] < 0 || format[key] > 12)) errors.push(`${at}.format.${key} must be an integer from 0 to 12`)
        }
        if (format.minimumFractionDigits > format.maximumFractionDigits) errors.push(`${at}.format.minimumFractionDigits cannot exceed maximumFractionDigits`)
      }
    }
    const graph = buildComputedGraph(spec.computed ?? [], getComputedInputIds(spec), new Set(getDuplicateComputedInputIds(spec)), external)
    for (const [id, error] of Object.entries(graph.errors)) errors.push(`spec.computed.${id}: ${error}`)
    validateComputedReferences(spec.title, spec.items, new Set((spec.computed ?? []).map(item => item.id)), errors, external)
    for (const id of getDuplicateComputedInputIds(spec)) errors.push(`spec.items contains duplicate input field ID '${id}'`)
    return JSON.stringify([...new Set(errors)])
  },
  validDecimal(value) { return value.trim() === '' || parseDecimalNumber(value) !== undefined },
}
