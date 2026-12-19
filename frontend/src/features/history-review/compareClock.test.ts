import { describe, expect, it } from 'vitest'
import type { HistoryMatch } from './api/history'
import { compareClock } from './compareClock'
const entry: HistoryMatch = {
  id: 1,
  historical_id: 'a',
  activity_id: '2',
  state: 'confirmed',
  confidence: 1,
  manual: true,
  dataset_version_id: 3,
  provenance: {},
  historical: { format: 'weekly_tandem', day: 'пн.', period: 2 },
}
const target = {
  dataset_version_id: 3,
  lessons: [
    {
      id: 2,
      placed: true,
      day: 'MO',
      period: 2,
      discipline: '',
      teacher: '',
      kind: '',
      audience: [],
    },
  ],
}
describe('historical start-time stability', () => {
  it('only compares manually confirmed weekly rows against the identical dataset', () => {
    const rows: HistoryMatch[] = [
      entry,
      { ...entry, historical: { ...entry.historical, period: 3 } },
      { ...entry, state: 'stale' },
      { ...entry, manual: false },
      { ...entry, dataset_version_id: 2 },
      { ...entry, historical: { ...entry.historical, date: '2026-09-01' } },
      { ...entry, historical: {} },
      { ...entry, activity_id: '9' },
    ]
    expect(compareClock(rows, target)).toEqual({
      total: 8,
      same: 1,
      compared: 2,
      unconfirmed: 2,
      wrongDataset: 1,
      unknown: 2,
      unplaced: 1,
    })
  })
  it('never promotes an unknown dataset, missing week format or unplaced result', () => {
    expect(compareClock([entry], { ...target, dataset_version_id: undefined }).wrongDataset).toBe(1)
    expect(
      compareClock([{ ...entry, historical: { day: 'MO', period: 2 } }], target).compared,
    ).toBe(0)
    expect(
      compareClock([entry], { ...target, lessons: [{ ...target.lessons[0]!, placed: false }] })
        .unplaced,
    ).toBe(1)
    expect(compareClock([], target).compared).toBe(0)
  })
})
