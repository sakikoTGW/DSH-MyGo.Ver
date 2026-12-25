// The geometry and layout implementations below are unmodified official source.
// This bridge adds JSON transport and first-incoming-edge parent lookup used by
// the official React renderer. All drawing and interaction remain native MyGo.
import { resolveLayout } from '../../internal/features/genui/vendor/diagram/blocks/diagram/layout.ts'
import { wrapNodeText } from '../../internal/features/genui/vendor/diagram/blocks/diagram/geometry.ts'

export function resolveJSON(input: string, positions = '{}'): string {
  let diagram = JSON.parse(input)
  const moved = JSON.parse(positions)
  if (Object.keys(moved).length) {
    const initial = resolve(diagram)
    diagram = { ...diagram, kind: 'architecture', nodes: initial.nodes.map(({ node, box }) => ({
      ...node, ...box, ...(moved[node.id] ?? {}),
    })) }
  }
  const layout = resolve(diagram)
  return JSON.stringify({ ...layout, nodes: layout.nodes.map(item => ({ ...item, text: {
    name: wrapNodeText(item.node.label, item.box.w - 12, 12, 2),
    sub: item.node.sub ? wrapNodeText(item.node.sub, item.box.w - 12, 9, 1)[0] : undefined,
    tag: item.node.tag ? wrapNodeText(item.node.tag, item.box.w - 18, 7, 1)[0] : undefined,
  } })) })
}
function resolve(diagram: any) {
  const parents = new Map<string, string>()
  for (const edge of diagram.edges ?? []) if (!parents.has(edge.to)) parents.set(edge.to, edge.from)
  return resolveLayout(diagram, id => parents.get(id))
}
