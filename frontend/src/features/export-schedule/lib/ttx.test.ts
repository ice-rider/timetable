import { describe, expect, it } from 'vitest'
import type { Schedule } from '@/entities/schedule'
import { serializeSchedule } from './ttx.ts'

const schedule: Schedule = {
  id: 3,
  name: 'План весна',
  created_at: '2026-01-01T00:00:00Z',
  days: 2,
  periods_per_day: 1,
  periods: [{ number: 1, starts_at: '08:30', ends_at: '10:00' }],
  lessons: [
    {
      id: 12,
      placed: true,
      day: 'MO',
      period: 1,
      parity: 'every',
      discipline: 'Алгебра',
      kind: 'lecture',
      teacher: 'А. Примеров',
      audience: ['ГР-1'],
      room: 'А-101',
    },
  ],
  placed: 1,
  hard_violations: 0,
  soft_penalty: 12,
}

describe('serializeSchedule', () => {
  it('exports a saved schedule as a complete TTX/1 JSON Lines batch', () => {
    const records = serializeSchedule(schedule)
      .trimEnd()
      .split('\n')
      .map((line) => JSON.parse(line) as Record<string, unknown>)

    expect(records.map((record) => record.kind)).toEqual([
      'source',
      'period',
      'group',
      'teacher',
      'room',
      'lesson',
    ])
    expect(records[0]).toMatchObject({
      id: 'schedule-3',
      format: 'ttx/1',
      title: 'План весна',
    })
    expect(records.at(-1)).toMatchObject({
      id: 12,
      day: 'mon',
      audience: [{ group: 'ГР-1', subgroup: null }],
      room: 'А-101',
    })
  })

  it('exports one group and preserves subgroup numbers and divisions', () => {
    const base = schedule.lessons[0]!
    const records = serializeSchedule({
      ...schedule,
      lessons: [
        base,
        {
          ...base,
          id: 13,
          audience: ['ГР-1 · п/г 1'],
          audience_members: [{ group: 'ГР-1', division: 'lab', part: 1 }],
        },
        { ...base, id: 14, audience: ['ГР-1 · п/г 2'] },
      ],
    })
      .trimEnd()
      .split('\n')
      .map((line) => JSON.parse(line) as Record<string, unknown>)

    expect(records.filter(({ kind }) => kind === 'group')).toEqual([
      { kind: 'group', key: 'ГР-1', size: null },
    ])
    expect(records.filter(({ kind }) => kind === 'lesson').map(({ audience }) => audience)).toEqual(
      [
        [{ group: 'ГР-1', subgroup: null }],
        [{ group: 'ГР-1', subgroup: 1, division: 'lab' }],
        [{ group: 'ГР-1', subgroup: 2 }],
      ],
    )
  })

  it('removes duplicate team members and audience entries before export', () => {
    const base = schedule.lessons[0]!
    const records = serializeSchedule({
      ...schedule,
      lessons: [
        {
          ...base,
          teacher_names: [' А. Примеров ', 'А. Примеров'],
          audience: ['ГР-1', 'ГР-1'],
          audience_members: [
            { group: 'ГР-1', division: 'lab', part: 1 },
            { group: 'ГР-1', division: 'lab', part: 1 },
          ],
        },
      ],
    })
      .trim()
      .split('\n')
      .map((line) => JSON.parse(line) as Record<string, unknown>)

    expect(records.filter(({ kind }) => kind === 'teacher')).toHaveLength(1)
    expect(records.filter(({ kind }) => kind === 'group')).toHaveLength(1)
    expect(records.at(-1)).toMatchObject({
      teachers: ['А. Примеров'],
      audience: [{ group: 'ГР-1', subgroup: 1, division: 'lab' }],
    })
  })

  it('refuses to export unplaced lessons as a complete timetable', () => {
    expect(() =>
      serializeSchedule({
        ...schedule,
        lessons: [{ ...schedule.lessons[0]!, placed: false }],
      }),
    ).toThrow('не размещено занятий — 1')
  })

  it('opens a diagnostic preview with placed lessons only', () => {
    const records = serializeSchedule(
      {
        ...schedule,
        lessons: [
          schedule.lessons[0]!,
          { ...schedule.lessons[0]!, id: 13, placed: false, day: undefined },
        ],
      },
      true,
    )
      .trim()
      .split('\n')
      .map((line) => JSON.parse(line) as { kind: string; id?: number; title?: string })
    expect(records[0]?.title).toContain('частичный просмотр')
    expect(records.filter((record) => record.kind === 'lesson').map((record) => record.id)).toEqual(
      [12],
    )
  })
})

it('exports both alternating blocks with their exact teaching weeks', () => {
  const base = schedule.lessons[0]!
  const batch = serializeSchedule({
    ...schedule,
    periods_per_day: 2,
    periods: [...schedule.periods, { number: 2, starts_at: '10:10', ends_at: '11:40' }],
    teaching_weeks: [1, 2, 5, 6, 9, 10, 13, 14],
    lessons: [
      { ...base, id: 1, duration: 2, weeks: [1, 5, 9, 13], alternating_with: 2 },
      { ...base, id: 2, duration: 2, weeks: [2, 6, 10, 14], alternating_with: 1 },
    ],
  })
    .trim()
    .split('\n')
    .map((line) => JSON.parse(line))
  expect(batch[0]).toMatchObject({ format: 'ttx/2', teaching_weeks: [1, 2, 5, 6, 9, 10, 13, 14] })
  expect(batch.filter((record) => record.kind === 'lesson')).toMatchObject([
    { id: 1, duration: 2, weeks: [1, 5, 9, 13], alternating_with: 2 },
    { id: 2, duration: 2, weeks: [2, 6, 10, 14], alternating_with: 1 },
  ])
})

it.each(['full_time', 'full_time_part_time', 'all_forms'] as const)(
  'preserves normalized lesson data for the %s layer',
  (layer) => {
    const base = schedule.lessons[0]!
    const exported = serializeSchedule({
      ...schedule,
      layer,
      teaching_weeks: [1, 2, 3, 4],
      lessons: [
        {
          ...base,
          weeks: [1, 3],
          duration: 1,
          teacher_names: ['А. Примеров', 'Б. Примерова'],
          teacher_mode: 'joint',
          location_kind: 'shared_facility',
          place: 'Учебный центр',
          audience_members: [{ group: 'ГР-1', division: 'lab', part: 2 }],
        },
      ],
    })
    const lesson = exported
      .trim()
      .split('\n')
      .map(
        (line) =>
          JSON.parse(line) as {
            kind: string
            id?: number
            discipline?: string
            teachers?: string[]
            weeks?: number[]
            duration?: number
            audience?: { group: string; subgroup: number | null }[]
            place?: string
          },
      )
      .find((record) => record.kind === 'lesson')

    expect(lesson).toMatchObject({
      id: base.id,
      discipline: base.discipline,
      teachers: ['А. Примеров', 'Б. Примерова'],
      weeks: [1, 3],
      duration: 1,
      audience: [{ group: 'ГР-1', subgroup: 2 }],
      place: 'shared_facility:Учебный центр',
    })
  },
)
