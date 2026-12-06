import type { Lesson, SourceRef } from '@/entities/review-report'

export const DAYS = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat'] as const
export const DAY_NAMES: Record<string, string> = {
  mon: 'Пн',
  tue: 'Вт',
  wed: 'Ср',
  thu: 'Чт',
  fri: 'Пт',
  sat: 'Сб',
  sun: 'Вс',
}
export const TYPE_NAMES: Record<string, string> = {
  lecture: 'лек',
  practice: 'пр',
  lab: 'лаб',
  curator: 'кур',
  internship: 'практика',
  credit: 'зачёт',
  graded_credit: 'диф. зачёт',
  exam: 'экзамен',
  consultation: 'конс',
  other: '?',
}
export const PLACE_NAMES: Record<string, string> = { online: 'онлайн', none: 'без аудитории' }

export type EntityKind = 'group' | 'teacher' | 'room'
export type Week = 'odd' | 'even'

export function refText(r?: SourceRef): string {
  return r ? `лист ${r.sheet}, ${r.col}${r.row}` : ''
}

export function involves(l: Lesson, kind: EntityKind, name: string): boolean {
  if (kind === 'group') return l.audience.some((m) => m.group === name)
  if (kind === 'teacher') return l.teachers.includes(name)
  return l.room === name
}
