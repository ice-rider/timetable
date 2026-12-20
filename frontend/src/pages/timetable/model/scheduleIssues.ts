import type { Violation } from '@/entities/review-report'
import {
  findGapsWithParity,
  groupWeek,
  roomWeek,
  subgroupWeek,
  teacherWeek,
  type EntityWeek,
  type HalfGap,
} from './schedule.ts'
import type { MergedModel } from './types.ts'

export type GapKind = 'group' | 'subgroup' | 'teacher' | 'room'

interface EntityGaps {
  name: string
  openName: string
  gaps: HalfGap[]
  totalLength: number
  maxLength: number
}

function weekForGaps(
  model: MergedModel,
  kind: Exclude<GapKind, 'subgroup'>,
  name: string,
): EntityWeek {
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
  const teachingWeeks = [
    ...new Set(model.sources.flatMap((source) => source.teaching_weeks ?? [])),
  ].sort((a, b) => a - b)
  const entities: { name: string; openName: string; week: EntityWeek }[] = []
  if (kind === 'subgroup') {
    const members = new Map<string, { group: string; division: string; part: number }>()
    for (const lesson of model.lessons) {
      for (const member of lesson.audience) {
        if (member.subgroup == null) continue
        const division = member.division ?? ''
        const key = JSON.stringify([member.group, division, member.subgroup])
        members.set(key, { group: member.group, division, part: member.subgroup })
      }
    }
    for (const { group, division, part } of members.values()) {
      const name = `${group} · ${division ? `${division}, ` : ''}подгруппа ${part}`
      entities.push({ name, openName: group, week: subgroupWeek(model, group, division, part) })
    }
  } else {
    const names =
      kind === 'teacher'
        ? model.teachers
        : kind === 'group'
          ? model.groups
          : model.rooms.map((room) => room.key)
    for (const name of names)
      entities.push({ name, openName: name, week: weekForGaps(model, kind, name) })
  }
  const list: EntityGaps[] = []
  for (const { name, openName, week } of entities) {
    const gaps = findGapsWithParity(week, teachingWeeks).sort(
      (a, b) => b.length - a.length || a.day.localeCompare(b.day),
    )
    if (gaps.length === 0) continue
    list.push({
      name,
      openName,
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
