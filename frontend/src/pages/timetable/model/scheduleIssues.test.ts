import { describe, expect, it } from 'vitest'
import type { Lesson } from '@/entities/review-report'
import type { MergedModel } from './types'
import { collectGaps } from './scheduleIssues'

function lesson(id: number, period: number, subgroup: number | null, weeks?: number[]): Lesson {
  return {
    id,
    refs: [],
    day: 'mon',
    period,
    parity: 'every',
    audience: [{ group: 'G-1', subgroup, division: subgroup ? 'lab' : undefined }],
    lesson_type: 'seminar',
    discipline: 'Synthetic discipline',
    teachers: [`T-${id}`],
    ...(weeks ? { weeks } : {}),
  }
}

function model(lessons: Lesson[], teachingWeeks?: number[]): MergedModel {
  return {
    periods: [1, 2, 3, 4].map((n) => ({ n, start: '', end: '' })),
    lessons,
    teachers: lessons.flatMap((l) => l.teachers),
    groups: ['G-1'],
    rooms: [],
    violations: [],
    soft: [],
    softTotal: 0,
    sources: [
      {
        id: 'synthetic',
        adapter: 'ttx',
        ...(teachingWeeks ? { teaching_weeks: teachingWeeks } : {}),
      },
    ],
    issues: [],
    violatedLessons: new Set(),
  }
}

describe('subgroup gaps', () => {
  it('finds gaps hidden by the other subgroup on the combined group grid', () => {
    const data = model([lesson(1, 1, null), lesson(2, 2, 1), lesson(3, 3, 2), lesson(4, 4, null)])
    expect(collectGaps(data, 'group')).toEqual([])
    const subgroups = collectGaps(data, 'subgroup')
    expect(subgroups.map((item) => item.totalLength)).toEqual([2, 2])
    expect(subgroups.every((item) => item.openName === 'G-1')).toBe(true)
  })

  it('checks individual teaching weeks in an exact-week schedule', () => {
    const data = model(
      [lesson(1, 1, null, [1, 2]), lesson(2, 2, 1, [1]), lesson(3, 3, 1, [1, 2])],
      [1, 2],
    )
    const [subgroup] = collectGaps(data, 'subgroup')
    expect(subgroup?.totalLength).toBe(1)
    expect(subgroup?.gaps[0]?.teachingWeek).toBe(2)
  })
})
