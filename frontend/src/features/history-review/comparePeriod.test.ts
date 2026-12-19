import { describe, expect, it } from 'vitest'
import type { Schedule } from '@/entities/schedule'
import type { HistoryMatch } from './api/history'
import { comparePeriod, type PeriodSelection } from './comparePeriod'

const periods = [1, 2, 3, 4, 5, 6, 7].map((number) => ({
  number,
  starts_at: `${number + 8}:00`,
  ends_at: `${number + 8}:45`,
}))
const snapshot: Schedule = {
  id: 33,
  name: 'Синтетический',
  created_at: '',
  dataset_version_id: 4,
  calendars_confirmed: true,
  days: 6,
  periods_per_day: 7,
  teaching_weeks: [1, 2],
  periods,
  placed: 3,
  hard_violations: 0,
  soft_penalty: 0,
  lessons: [
    {
      id: 10,
      placed: true,
      day: 'MO',
      period: 1,
      duration: 2,
      weeks: [1],
      discipline: 'Физика',
      kind: 'lecture',
      teacher: 'А. Тестов',
      teacher_names: ['А. Тестов'],
      teacher_ids: [80],
      room: '101',
      location_kind: 'physical_room',
      audience: ['ГР-1', 'ГР-2'],
      audience_members: [{ group: 'ГР-1' }, { group: 'ГР-2' }],
    },
    {
      id: 11,
      placed: true,
      day: 'MO',
      period: 4,
      duration: 1,
      weeks: [1],
      discipline: 'Физика',
      kind: 'lecture',
      teacher: 'А. Тестов',
      teacher_names: ['А. Тестов'],
      teacher_ids: [80],
      room: '101',
      location_kind: 'physical_room',
      audience: ['ГР-1'],
      audience_members: [{ group: 'ГР-1' }],
    },
    {
      id: 12,
      placed: true,
      day: 'TU',
      period: 6,
      duration: 1,
      weeks: [2],
      discipline: 'История',
      kind: 'lecture',
      teacher: 'А. Тестов',
      teacher_names: ['А. Тестов'],
      teacher_ids: [80],
      room: '101',
      location_kind: 'physical_room',
      audience: ['ГР-1'],
    },
  ],
}

function observation(
  id: number,
  overrides: Partial<HistoryMatch['historical']> = {},
): HistoryMatch {
  const block = id === 10
  return {
    id,
    historical_id: String(id),
    activity_id: String(id),
    state: 'confirmed',
    confidence: 1,
    manual: true,
    dataset_version_id: 4,
    provenance: {},
    historical: {
      format: 'dated',
      date: '2026-09-07T00:00:00Z',
      day: 'MO',
      period: block ? 1 : 5,
      start_time: block ? '09:00' : '13:00',
      end_time: block ? '10:45' : '13:45',
      group: block ? 'ГР-1;ГР-2' : 'ГР-1',
      teachers: ['А. Тестов'],
      room: block ? '101' : '202',
      ...overrides,
    },
  }
}

const options: PeriodSelection = {
  source: { type: 'dated', monday: '2026-09-07' },
  target: { type: 'dated', week: 1 },
  sameNumbering: true,
  periodMap: '',
  fullSource: true,
  singlePeriodWhenUnknown: false,
  junior: 'ГР-1',
  masters: 'ГР-2',
  sharedRoomCatalogue: true,
  rooms: '101 | А | К1\n202 | Б | К2',
  teacherDepartments: 'А. Тестов | К1',
}

describe('comparePeriod', () => {
  it('aligns a dated week, counts a flow teacher once per occupied period, and avoids a transition within a double lesson', () => {
    const duplicate = { ...observation(10), id: 99, historical_id: 'different worksheet row' }
    const outside = observation(12, { date: '2026-09-14T00:00:00Z' })
    const result = comparePeriod(
      [observation(10), duplicate, observation(11), outside],
      snapshot,
      options,
    )
    const metric = (id: string) => result.metrics.find((item) => item.id === id)
    expect(result.complete).toBe(true)
    expect(result.coverage).toMatchObject({ matched: 2, targetKnown: 2, outside: 1, duplicates: 1 })
    expect(metric('teacher_use')).toMatchObject({
      before: { value: 3, sample: 1 },
      after: { value: 3, sample: 1 },
    })
    expect(metric('junior')).toMatchObject({
      before: { value: 2, sample: 3 },
      after: { value: 3, sample: 3 },
    })
    expect(metric('gaps_teachers')).toMatchObject({
      before: { value: 2, sample: 1 },
      after: { value: 1, sample: 1 },
    })
    expect(metric('free_teachers')).toMatchObject({ before: { value: 5, sample: 6 } })
    expect(metric('transitions_teachers')).toMatchObject({
      before: { value: 1, sample: 1 },
      after: { value: 0, sample: 1 },
    })
    expect(metric('dept')).toMatchObject({
      before: { value: 1, sample: 2 },
      after: { value: 2, sample: 2 },
    })
    expect(metric('stable_rooms')).toMatchObject({
      before: { value: 1, sample: 2 },
      after: { value: 2, sample: 2 },
    })
  })

  it('keeps unsupplied scopes and ambiguous observations out of denominators', () => {
    const unknown = { ...observation(11), state: 'proposed' as const, manual: false }
    const result = comparePeriod([observation(10), unknown], snapshot, options)
    expect(result.complete).toBe(false)
    expect(result.coverage).toMatchObject({ matched: 1, targetKnown: 2, unconfirmed: 1 })
    expect(result.metrics.find((item) => item.id === 'gaps_groups')?.after.sample).toBe(0)
    expect(
      comparePeriod([], snapshot, options).metrics.every(
        (item) => item.after.sample === 0 && item.before.sample === 0,
      ),
    ).toBe(true)
    const ambiguous = comparePeriod(
      [observation(10), observation(10, { period: 2, start_time: '10:00' })],
      snapshot,
      options,
    )
    expect(ambiguous.coverage).toMatchObject({ ambiguous: 2, matched: 0 })
  })

  it('does not silently align a different weekday, period, grid, or dataset', () => {
    expect(
      comparePeriod([observation(10)], snapshot, {
        ...options,
        source: { type: 'dated', monday: '2026-09-08' },
      }).error,
    ).toMatch(/понедельника/)
    expect(
      comparePeriod([observation(10, { day: 'TU' })], snapshot, options).coverage
        .unknownSourcePeriod,
    ).toBe(1)
    expect(
      comparePeriod([observation(10)], snapshot, {
        ...options,
        sameNumbering: false,
        periodMap: '1=2\n2=1',
      }).error,
    ).toMatch(/порядка/)
    expect(
      comparePeriod([observation(10)], { ...snapshot, dataset_version_id: 9 }, options).coverage
        .differentDataset,
    ).toBe(1)
    expect(
      comparePeriod([observation(10)], snapshot, { ...options, target: { type: 'dated', week: 2 } })
        .coverage.targetUnavailable,
    ).toBe(1)
  })
})
