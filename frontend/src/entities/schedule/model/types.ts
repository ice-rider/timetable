import type { ScheduleExternalFact } from '@/features/external-facts/model'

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

export interface CourseTermSummary {
  item_id: number
  start_week?: number
  teaching_weeks: number
  confirmed: boolean
  assumed: boolean
  draft_surplus_hours?: number
  available_weeks: number
  required_hours: number
  planned_hours: number
}

export type MissingReasonCode =
  | 'room_domain_empty'
  | 'slot_domain_empty'
  | 'blocked_observed'
  | 'search_cutoff'
  | 'missing_room'
  | 'series_shortfall'
  | 'external_pe_reconciliation'
  | 'unknown'

export interface MissingDiagnosticItem {
  scope: 'lesson' | 'series'
  lesson_id?: number
  item_id: number
  missing_hours: number
  discipline: string
  kind: string
  teacher_names: string[]
  audience_members: ScheduleAudienceMember[]
  reason_code: MissingReasonCode
  reason: string
  source_status: 'unknown' | 'recorded'
  source_file?: string
  source_row?: number
}

export interface MissingDiagnostics {
  total_hours: number
  layer?: Schedule['layer']
  items: MissingDiagnosticItem[]
  by_reason: { reason_code: MissingReasonCode; missing_hours: number }[]
  undistributed_hours?: number
}

export interface Schedule {
  external_facts?: ScheduleExternalFact[]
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
  calendars_confirmed?: boolean
  missing_hours?: number
  missing_diagnostics?: MissingDiagnostics
  surplus_hours?: number
  course_terms?: CourseTermSummary[]
  warnings?: string[]
  layer?: 'full_time' | 'full_time_part_time' | 'all_forms'
  included_forms?: ('full_time' | 'part_time' | 'correspondence')[]
  remaining_lesson_ids?: number[]
  layer_complete?: boolean
  changes_from_previous?: ScheduleLayerDifference
  changes_from_first_layer?: ScheduleLayerDifference
  violations?: { rule?: string; strictness?: string; message: string; lesson_ids: number[] }[]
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
    room_reason?: string
    display_room?: string
    place?: string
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

export interface ScheduleLayerDifference {
  changed_lessons: number
  changed_weeks: number
  room_changes: number
  time_changes: number
  cost: number
  week_basis: string
}
