export interface ScheduleCriterion {
  key: string
  title: string
  value: number
  weight: number
  weighted: number
  available: boolean
}

export interface ScheduleSummary {
  id: number
  name: string
  created_at: string
  dataset_version_id?: number
  archived?: boolean
}

export interface ScheduleAudienceMember {
  group: string
  division?: string
  part?: number
}

export type ScheduleTeacherMode = 'single' | 'joint' | 'reserved_all'
export type ScheduleLocationKind = 'physical_room' | 'shared_facility' | 'online' | 'external'

export interface Schedule {
  id: number
  name: string
  created_at: string
  dataset_version_id?: number
  archived?: boolean
  days: number
  periods_per_day: number
  periods: { number: number; starts_at: string; ends_at: string }[]
  teaching_weeks?: number[]
  ready?: boolean
  missing_hours?: number
  violations?: { message: string; lesson_ids: number[] }[]
  lessons: {
    id: number
    placed: boolean
    pinned?: boolean
    weeks?: number[]
    duration?: number
    alternating_with?: number
    day?: string
    period?: number
    parity?: 'every' | 'odd' | 'even'
    discipline: string
    kind: string
    teacher: string
    teacher_ids?: number[]
    teacher_names?: string[]
    teacher_mode?: ScheduleTeacherMode
    location_kind?: ScheduleLocationKind
    audience: string[]
    audience_members?: ScheduleAudienceMember[]
    room?: string
  }[]
  placed: number
  hard_violations: number
  soft_penalty: number
  weight_profile_id?: number
  weights_snapshot?: Record<string, number>
  soft?: ScheduleCriterion[]
}
