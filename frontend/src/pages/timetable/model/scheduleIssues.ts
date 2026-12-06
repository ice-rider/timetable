import type { Violation } from '@/entities/review-report'
import {
  findGapsWithParity,
  groupWeek,
  roomWeek,
  teacherWeek,
  type EntityWeek,
  type HalfGap,
} from './schedule.ts'
import type { MergedModel } from './types.ts'

export type GapKind = 'group' | 'teacher' | 'room'

interface EntityGaps {
  name: string
  gaps: HalfGap[]
  totalLength: number
  maxLength: number
}

function weekForGaps(model: MergedModel, kind: GapKind, name: string): EntityWeek {
  switch (kind) {
    case 'teacher':
      return teacherWeek(model, name, 'combine')
    case 'group':
      return groupWeek(model, name, 'combine')
    case 'room':
      return roomWeek(model, name, 'combine')
  }
}

export function collectGaps(model: MergedModel, kind: GapKind): EntityGaps[] {
  const names =
    kind === 'teacher'
      ? model.teachers
      : kind === 'group'
        ? model.groups
        : model.rooms.map((room) => room.key)

  const list: EntityGaps[] = []
  for (const name of names) {
    const gaps = findGapsWithParity(weekForGaps(model, kind, name)).sort(
      (a, b) => b.length - a.length || a.day.localeCompare(b.day),
    )
    if (gaps.length === 0) continue
    list.push({
      name,
      gaps,
      totalLength: gaps.reduce((sum, gap) => sum + gap.length, 0),
      maxLength: Math.max(...gaps.map((gap) => gap.length)),
    })
  }
  list.sort(
    (a, b) =>
      b.totalLength - a.totalLength ||
      b.maxLength - a.maxLength ||
      a.name.localeCompare(b.name, 'ru'),
  )
  return list
}

export function groupViolations(violations: Violation[]) {
  const map = new Map<string, { rule: string; title: string; items: Violation[] }>()
  for (const violation of violations) {
    const key = `${violation.rule}|${violation.title}`
    const entry = map.get(key)
    if (entry) entry.items.push(violation)
    else {
      map.set(key, {
        rule: violation.rule,
        title: violation.title,
        items: [violation],
      })
    }
  }
  return [...map.values()].sort((a, b) => b.items.length - a.items.length)
}
