import type { PortableDataset } from '../model/types.ts'

const ROOM_TYPES = [
  { code: 'lecture', name: 'Лекционная аудитория' },
  { code: 'seminar', name: 'Аудитория для практики' },
  { code: 'lab', name: 'Лаборатория' },
  { code: 'computer', name: 'Компьютерный класс' },
  { code: 'gym', name: 'Спортивный зал' },
]

const PERIODS: [string, string][] = [
  ['08:30', '10:00'],
  ['10:10', '11:40'],
  ['12:20', '13:50'],
  ['14:00', '15:30'],
  ['15:40', '17:10'],
  ['17:20', '18:50'],
  ['19:00', '20:30'],
]

export function blankDataset(name: string): PortableDataset {
  return {
    format: 'timetable-dataset',
    version: 2,
    name,
    semester_weeks: 18,
    time_grid: { days: 6, periods_per_day: PERIODS.length },
    periods: PERIODS.map(([start, end], index) => ({ number: index + 1, start, end })),
    room_types: ROOM_TYPES,
    buildings: [],
    rooms: [],
    groups: [],
    subgroups: [],
    teachers: [],
    disciplines: [],
    curriculum_items: [],
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isPortableDataset(value: unknown): value is PortableDataset {
  if (
    !isRecord(value) ||
    value.format !== 'timetable-dataset' ||
    value.version !== 2 ||
    typeof value.semester_weeks !== 'number' ||
    !isRecord(value.time_grid) ||
    typeof value.time_grid.days !== 'number' ||
    typeof value.time_grid.periods_per_day !== 'number'
  ) {
    return false
  }
  const all = (key: string, guard: (entry: unknown) => boolean) =>
    Array.isArray(value[key]) && value[key].every(guard)
  const hasString = (entry: unknown, key: string) =>
    isRecord(entry) && typeof entry[key] === 'string'
  const hasNumber = (entry: unknown, key: string) =>
    isRecord(entry) && typeof entry[key] === 'number'
  const hasValidLocation = (entry: unknown) => {
    if (!isRecord(entry)) return false
    const kind = entry.location_kind
    if (kind === undefined) return typeof entry.room_type === 'string'
    if (!['physical_room', 'shared_facility', 'online', 'external'].includes(String(kind))) {
      return false
    }
    return kind !== 'physical_room' || typeof entry.room_type === 'string'
  }
  return (
    all(
      'periods',
      (entry) => hasNumber(entry, 'number') && hasString(entry, 'start') && hasString(entry, 'end'),
    ) &&
    all('room_types', (entry) => hasString(entry, 'code') && hasString(entry, 'name')) &&
    all('buildings', (entry) => hasString(entry, 'key') && hasString(entry, 'name')) &&
    all(
      'rooms',
      (entry) =>
        hasString(entry, 'key') &&
        hasString(entry, 'building') &&
        hasString(entry, 'name') &&
        hasString(entry, 'type') &&
        hasNumber(entry, 'capacity'),
    ) &&
    all(
      'groups',
      (entry) => hasString(entry, 'key') && hasNumber(entry, 'course') && hasNumber(entry, 'size'),
    ) &&
    all(
      'subgroups',
      (entry) =>
        hasString(entry, 'group') &&
        hasString(entry, 'division') &&
        hasNumber(entry, 'part') &&
        hasNumber(entry, 'size'),
    ) &&
    all('teachers', (entry) => hasString(entry, 'key') && hasString(entry, 'full_name')) &&
    all('disciplines', (entry) => hasString(entry, 'key') && hasString(entry, 'name')) &&
    all(
      'curriculum_items',
      (entry) =>
        hasString(entry, 'discipline') &&
        hasString(entry, 'kind') &&
        hasString(entry, 'teacher') &&
        hasValidLocation(entry) &&
        hasNumber(entry, 'semester_hours') &&
        isRecord(entry) &&
        (entry.draft_reserve_occurrences === undefined ||
          (typeof entry.draft_reserve_occurrences === 'number' &&
            Number.isInteger(entry.draft_reserve_occurrences) &&
            entry.draft_reserve_occurrences >= 0 &&
            entry.draft_reserve_occurrences <= 16)) &&
        Array.isArray(entry.audience) &&
        entry.audience.every((member) => hasString(member, 'group')),
    )
  )
}

export function readDataset(value: unknown): PortableDataset {
  if (!isPortableDataset(value)) {
    throw new Error(
      'Файл должен содержать набор формата timetable-dataset версии 2 с нагрузкой в часах.',
    )
  }
  return value
}
