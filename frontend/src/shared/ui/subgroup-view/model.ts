export type SubgroupMode = 'standard' | 'first' | 'second' | 'emphasis'

type Member = { group: string; part?: number | null }

export function matchesSubgroupMode(audience: Member[], group: string, mode: SubgroupMode) {
  const part = mode === 'first' ? 1 : mode === 'second' ? 2 : undefined
  return audience.some(
    (member) => member.group === group && (!part || !member.part || member.part === part),
  )
}

export function subgroupEmphasis(audience: Member[], group?: string) {
  if (!group) return
  const members = audience.filter((member) => member.group === group)
  if (members.some(({ part }) => !part)) return
  const first = members.some(({ part }) => part === 1)
  const second = members.some(({ part }) => part === 2)
  if (first && second) return 'mixed'
  if (first) return 'first'
  if (second) return 'second'
}
