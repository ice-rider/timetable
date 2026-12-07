export function subgroupLabels(
  audience: { group: string; part?: number }[],
  selectedGroup?: string,
): string[] {
  const showGroup = !selectedGroup && new Set(audience.map(({ group }) => group)).size > 1
  const labels = new Set<string>()
  for (const { group, part } of audience) {
    if (!part || (selectedGroup && group !== selectedGroup)) continue
    const label = `П/г ${part}`
    labels.add(showGroup ? `${group} · ${label}` : label)
  }
  return [...labels]
}
