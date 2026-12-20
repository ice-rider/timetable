import { describe, expect, it } from 'vitest'
import { blankDataset, readDataset } from './portableDataset.ts'

function withLocation(location_kind: string, room_type?: string) {
  const dataset = blankDataset('Synthetic locations')
  dataset.teachers.push({ key: 'teacher-1', full_name: 'Synthetic Teacher' })
  dataset.disciplines.push({ key: 'discipline-1', name: 'Synthetic Course' })
  dataset.groups.push({ key: 'SYN-01', course: 1, size: 20 })
  dataset.curriculum_items.push({
    discipline: 'discipline-1',
    kind: 'lecture',
    teacher: 'teacher-1',
    location_kind: location_kind as 'physical_room' | 'shared_facility' | 'online' | 'external',
    ...(room_type ? { room_type } : {}),
    semester_hours: 36,
    audience: [{ group: 'SYN-01' }],
  })
  return dataset
}

describe('portable dataset location kinds', () => {
  it.each(['shared_facility', 'online', 'external'])(
    'accepts %s without a room type',
    (locationKind) => {
      const dataset = withLocation(locationKind)
      expect(readDataset(dataset).curriculum_items[0]?.location_kind).toBe(locationKind)
    },
  )

  it('requires a room type for an explicit physical room', () => {
    expect(() => readDataset(withLocation('physical_room'))).toThrow(/должен содержать/)
    expect(
      readDataset(withLocation('physical_room', 'lecture')).curriculum_items[0]?.room_type,
    ).toBe('lecture')
  })

  it('continues to accept legacy physical items without location_kind', () => {
    const dataset = withLocation('physical_room', 'lecture')
    delete dataset.curriculum_items[0]!.location_kind
    expect(readDataset(dataset).curriculum_items[0]?.location_kind).toBeUndefined()
  })
})

it('preserves the explicit reserve count for ExactWeeks portable rows', () => {
  const dataset = withLocation('physical_room', 'lecture')
  dataset.exact_weeks = true
  dataset.curriculum_items[0]!.draft_reserve_occurrences = 3
  const reloaded = readDataset(JSON.parse(JSON.stringify(dataset)))
  expect(reloaded.exact_weeks).toBe(true)
  expect(reloaded.curriculum_items[0]!.draft_reserve_occurrences).toBe(3)
  dataset.curriculum_items[0]!.draft_reserve_occurrences = 17
  expect(() => readDataset(dataset)).toThrow()
})
