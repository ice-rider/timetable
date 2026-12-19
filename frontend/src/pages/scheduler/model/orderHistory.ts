import type { ScenarioVersion } from '@/entities/scenario'

export function orderHistory(versions: ScenarioVersion[]) {
  const unique = new Map<number, ScenarioVersion>()
  for (const version of versions) if (!unique.has(version.id)) unique.set(version.id, version)
  const children = new Map<number | null, ScenarioVersion[]>()
  for (const version of unique.values()) {
    const parent = version.parent_id && unique.has(version.parent_id) ? version.parent_id : null
    const siblings = children.get(parent)
    if (siblings) siblings.push(version)
    else children.set(parent, [version])
  }
  const rows: Array<{ version: ScenarioVersion; depth: number }> = []
  const visited = new Set<number>()
  function appendSubtree(root: ScenarioVersion) {
    const stack = [{ version: root, depth: 0 }]
    while (stack.length) {
      const row = stack.pop()!
      if (visited.has(row.version.id)) continue
      visited.add(row.version.id)
      rows.push(row)
      const descendants = children.get(row.version.id) ?? []
      for (let i = descendants.length - 1; i >= 0; i--) {
        stack.push({ version: descendants[i]!, depth: row.depth + 1 })
      }
    }
  }
  for (const root of children.get(null) ?? []) appendSubtree(root)
  for (const version of unique.values()) if (!visited.has(version.id)) appendSubtree(version)
  return rows
}
