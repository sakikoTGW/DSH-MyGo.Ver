// Extracted from official guard.ts validateComputedReferences (dsh-genui 0.17.0).
import { GENUI_LIMITS } from './genui-runtime/index.ts'
import { getComputedTemplateScope, getComputedChildNodeScope } from './computed.ts'
import type { ComputedTemplateScope, ComputedNodeScope } from './computed.ts'

export function validateComputedReferences(title: unknown, items: unknown, computedIds: ReadonlySet<string>, errors: string[], allowExternalReferences = false): void {
  const visited = new WeakSet<object>()
  let visitedCount = 0
  const visit = (value: unknown, path: string, referenceAllowed: boolean, depth: number, templateAllowed: ComputedTemplateScope = false, nodeScope: ComputedNodeScope = false): void => {
    if (depth > GENUI_LIMITS.maxDepth * 2 || visitedCount >= GENUI_LIMITS.maxNodes * 8) return
    if (typeof value === 'string') {
      if (!templateAllowed) return
      for (const match of value.matchAll(/\{\{([A-Za-z_][A-Za-z0-9_]*)\}\}/g)) {
        const id = match[1]!
        if (!allowExternalReferences && !computedIds.has(id)) errors.push(`${path} references unknown computed field '${id}'`)
      }
      return
    }
    if (value === null || typeof value !== 'object') return
    if (nodeScope === false && !referenceAllowed && !templateAllowed) return
    if (visited.has(value)) return
    visited.add(value)
    visitedCount += 1
    if (Array.isArray(value)) {
      value.forEach((item, index) => visit(item, `${path}[${index}]`, referenceAllowed, depth + 1, templateAllowed, nodeScope))
      return
    }
    const record = value as Record<string, unknown>
    const nodeType = nodeScope === true ? record.type : undefined
    if (referenceAllowed && Object.keys(record).length === 1 && typeof record.$computed === 'string') {
      if (!allowExternalReferences && !computedIds.has(record.$computed)) errors.push(`${path} references unknown computed field '${record.$computed}'`)
      return
    }
    for (const [key, child] of Object.entries(record)) {
      const childAllowsReference = referenceAllowed
        || nodeType === 'table' && key === 'rows'
        || (nodeType === 'chart' || nodeType === 'echart') && (key === 'data' || key === 'series')
        || nodeType === 'echart' && key === 'option'
      visit(child, `${path}.${key}`, childAllowsReference, depth + 1, getComputedTemplateScope(nodeType, key, templateAllowed), getComputedChildNodeScope(nodeType, key, nodeScope))
    }
  }
  visit(title, 'spec.title', false, 0, true)
  visit(items, 'spec.items', false, 0, false, true)
}
