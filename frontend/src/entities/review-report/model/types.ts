export type Day = 'mon' | 'tue' | 'wed' | 'thu' | 'fri' | 'sat' | 'sun'
export type Parity = 'every' | 'odd' | 'even'

export interface SourceRef {
  sheet: string
  row: number
  col: string
}
export interface AudienceMember {
  group: string
  subgroup: number | null
  division?: string
}
export interface Period {
  n: number
  start: string
  end: string
}
export interface Source {
  teaching_weeks?: number[]
  id: string
  adapter: string
  file?: string
  sha256?: string
  title?: string
}
export interface Stats {
  lessons: number
  groups: number
  teachers: number
  rooms: number
  disciplines: number
  hard: number
}
export interface Room {
  key: string
  building: string
  type: string
  title: string
  capacity: number | null
  status?: 'operational' | 'repair' | 'retired'
  availability_known?: boolean
  availability_slots?: RoomSlot[]
  equipment?: string[]
  equipment_known?: boolean
  department?: string
  department_confirmed?: boolean
}
export interface RoomSlot {
  week: string
  day: Day
  period: number
}
export interface ViolationResource {
  kind: 'teacher' | 'group' | 'room'
  name: string
}
export interface Violation {
  rule: string
  title: string
  message: string
  lesson_ids: number[]
  resource?: ViolationResource
  day?: Day
  period?: number
}
export interface Criterion {
  key: string
  title: string
  value: number
  weight: number
  weighted: number
  available: boolean
}
export interface EntityScore {
  name: string
  lessons: number
  gaps: number
  transitions: number
  max_per_day: number
  conflicts: number
}
export interface Issue {
  kind?: 'issue'
  code: string
  ref?: SourceRef
  message: string
}

export interface Lesson {
  weeks?: number[]
  duration?: number
  alternating_with?: number
  id: number
  refs: SourceRef[]
  audience: AudienceMember[]
  day: Day
  period: number
  parity: Parity
  lesson_type: string
  discipline: string
  teachers: string[]
  room?: string
  place?: string
  raw?: Record<string, string>
  note?: string
  flags?: string[]
  required_equipment?: string[]
  equipment_requirement_known?: boolean
  department?: string
  department_confirmed?: boolean
}

export interface ReviewReport {
  source: Source
  periods: Period[]
  stats: Stats
  lessons: Lesson[]
  rooms: Room[]
  violations: Violation[]
  soft: Criterion[]
  soft_total: number
  groups: EntityScore[]
  teachers: EntityScore[]
  issues: Issue[]
  notes: string[]
  room_analytics: RoomAnalytics
}

export interface RoomUsage {
  building: string
  department: string
  room: string
  week: string
  occupied_periods: number
  available_periods: number | null
  shared: boolean
  physical_room_candidate: boolean
}

export interface RoomFinding {
  building: string
  department: string
  room: string
  week?: string
  reason: string
}

export interface RoomAnalytics {
  rooms: RoomUsage[]
  week_basis: 'teaching_weeks' | 'parity_cycle'
  equipment_shortages: RoomFinding[]
  other_department_use: RoomFinding[]
  availability_complete: boolean
  equipment_data_available: boolean
  department_data_available: boolean
  limitations: string[]
}
