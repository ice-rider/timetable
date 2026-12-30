import type { PortableExternalPE } from '@/features/external-facts/model'

export interface PortableDataset {
  format: 'timetable-dataset'
  version: 2
  name: string
  source_notes?: string[]
  semester_weeks: number
  exact_weeks?: boolean
  time_grid: { days: number; periods_per_day: number }
  periods: { number: number; start: string; end: string }[]
  room_types: { code: string; name: string }[]
  buildings: { key: string; name: string; address?: string }[]
  rooms: {
    key: string
    building: string
    name: string
    type: string
    capacity: number
    equipment?: string[]
    source_department?: string
    source_floor?: string
    source_status?: string
  }[]
  groups: {
    key: string
    course: number
    size: number
    study_form?: string
    education_level?: string
    program?: string
    faculty?: string
    department_key?: string
    calendar_key?: string
    vuc_day?: 'MO' | 'TU' | 'WE' | 'TH' | 'FR' | 'SA' | 'SU'
    vuc_day_note?: string
  }[]
  subgroups: { group: string; division: string; part: number; size: number }[]
  teachers: { key: string; full_name: string; short_name?: string }[]
  disciplines: { key: string; name: string }[]
  external_pe?: PortableExternalPE[]
  external_teacher_blocks?: { teacher: string; day: number; period: number }[]
  teacher_availability?: {
    teacher: string
    day: number
    period: number
    parity: 'every' | 'odd' | 'even'
    status: 'preferred' | 'undesired' | 'unavailable'
  }[]
  room_availability?: {
    room: string
    day: number
    period: number
    parity: 'every' | 'odd' | 'even'
    status: 'preferred' | 'undesired' | 'unavailable'
  }[]
  curriculum_items: {
    discipline: string
    kind: 'lecture' | 'seminar' | 'lab'
    department_key?: string
    preferred_slots?: { day: string; period: number }[]
    display_room?: string
    location_kind?: 'physical_room' | 'shared_facility' | 'online' | 'external'
    teacher: string
    room_type?: string
    required_equipment?: string[]
    semester_hours: number
    draft_reserve_occurrences?: number
    audience: { group: string; division?: string; part?: number }[]
  }[]
}

export interface GroupDTO {
  id: number
  name: string
  course: number
  size: number
  study_form?: string
  education_level?: string
  education_level_hint?: string
  program?: string
  faculty?: string
  department_key?: string
  calendar_key?: string
  vuc_day?: 'MO' | 'TU' | 'WE' | 'TH' | 'FR' | 'SA' | 'SU'
  vuc_day_note?: string
}

export interface GroupInputDTO {
  name: string
  course?: number
  size: number
  study_form?: string
  education_level?: string
  program?: string
  faculty?: string
  department_key?: string
  calendar_key?: string
}

export interface DatasetImportCounts {
  dataset_version_id: number
  periods: number
  buildings: number
  room_types: number
  rooms: number
  groups: number
  subgroups: number
  teachers: number
  disciplines: number
  curriculum_items: number
  curriculum_audience: number
  lessons: number
}

export interface DatasetSummary {
  groups: number
  teachers: number
  rooms: number
  items: number
  lessons: number
}

export type LessonKind = PortableDataset['curriculum_items'][number]['kind']
