import type { CriterionKey } from '@/entities/weight-profile'

const STORAGE_KEY = 'timetable-weight-last-positive'

export function readLastPositive(): Partial<Record<CriterionKey, number>> {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    return raw ? (JSON.parse(raw) as Partial<Record<CriterionKey, number>>) : {}
  } catch {
    return {}
  }
}

export function writeLastPositive(v: Partial<Record<CriterionKey, number>>): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(v))
  } catch {
    // localStorage may be unavailable; ordering still works in memory.
  }
}
