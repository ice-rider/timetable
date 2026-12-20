import {
  DEFAULT_WEIGHTS,
  SOFT_CRITERIA,
  normalizeCriterionWeight,
  type CriterionKey,
  type Weights,
} from '@/entities/weight-profile'

export type Row = {
  key: CriterionKey
  title: string
  weight: number
  stableOrder: number
}

function clampInt(v: number, lo: number, hi: number): number {
  return Math.max(lo, Math.min(hi, Math.trunc(v)))
}

export function makeRows(weights: Weights): Row[] {
  return SOFT_CRITERIA.map((c, i) => ({
    key: c.key,
    title: c.title,
    weight: weights[c.key],
    stableOrder: i,
  }))
}

export function sortRows(rows: Row[]): Row[] {
  const checked = rows
    .filter((r) => r.weight > 0)
    .sort((a, b) => b.weight - a.weight || a.stableOrder - b.stableOrder)
  const unchecked = rows.filter((r) => r.weight === 0).sort((a, b) => a.stableOrder - b.stableOrder)
  return [...checked, ...unchecked]
}

export function toWeights(rows: Row[]): Weights {
  const out = { ...DEFAULT_WEIGHTS }
  for (const c of SOFT_CRITERIA) out[c.key] = 0
  for (const r of rows) out[r.key] = normalizeCriterionWeight(r.key, r.weight)
  return out
}

export function moveCriterion(rows: Row[], movedKey: CriterionKey, newIndex: number): Row[] {
  const sorted = sortRows(rows)
  const moved = sorted.find((r) => r.key === movedKey)
  if (!moved || moved.weight === 0) return sorted

  const checked = sorted.filter((r) => r.weight > 0 && r.key !== movedKey)
  const unchecked = sorted.filter((r) => r.weight === 0)
  const insertion = clampInt(newIndex, 0, checked.length)

  const upper = checked[insertion - 1]?.weight ?? null
  const lower = checked[insertion]?.weight ?? null

  let weight = 1

  if (upper == null && lower == null) {
    weight = 1
  } else if (upper == null) {
    weight = (lower ?? 0) + 1
  } else if (lower == null) {
    weight = Math.max(1, upper - 1)
  } else {
    const mid = Math.floor((upper + lower) / 2)
    if (mid > lower && mid < upper) {
      weight = mid
      const next = [...checked]
      next.splice(insertion, 0, { ...moved, weight })
      return sortRows([...next, ...unchecked])
    }

    const above = checked
      .slice(0, insertion)
      .map((x) => (x.weight >= upper ? { ...x, weight: x.weight + 1 } : x))
    const rest = checked.slice(insertion)
    const next = [...above, ...rest]
    next.splice(insertion, 0, { ...moved, weight: (lower ?? 0) + 1 })
    return sortRows([...next, ...unchecked])
  }

  const next = [...checked]
  next.splice(insertion, 0, { ...moved, weight })
  return sortRows([...next, ...unchecked])
}
