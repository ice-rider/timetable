import type { Schedule } from '@/entities/schedule/@x/generation-job'

export interface GenerationResult {
  vuc_day?: 'MO' | 'TH'
  ready?: boolean
  calendars_confirmed?: boolean
  missing_hours?: number
  missing_diagnostics?: Schedule['missing_diagnostics']
  surplus_hours?: number
  course_terms?: Schedule['course_terms']
  warnings?: string[]
  optional_saturday_pairs?: number
  schedule_id: number
  name: string
  lessons: number
  placed: number
  hard_violations: number
  soft_penalty: number
  steps: number
  duration: string
  cancelled: boolean
  violations: { rule: string; message: string; lesson_ids: number[]; strictness: string }[]
  weight_profile_id?: number
  weights_snapshot?: Record<string, number>
}

export interface GenerationJob {
  id: string
  scenario_id?: number
  layer?: 'full_time' | 'full_time_part_time' | 'all_forms'
  status: 'queued' | 'running' | 'completed' | 'failed' | 'cancelled'
  stage: string
  progress: number
  lessons: number
  placed: number
  hard_violations: number
  soft_penalty: number
  steps: number
  elapsed: string
  time_mode?: 'duration' | 'until_stopped'
  duration_seconds?: number
  budget_seconds: number
  best_revision?: string
  preview?: GenerationPreview
  schedule_id?: number
  result?: GenerationResult
  error?: string
  weight_profile_id?: number
  weights_snapshot?: Record<string, number>
}

export interface GenerationPreview {
  missing_hours?: Schedule['missing_hours']
  missing_diagnostics?: Schedule['missing_diagnostics']
  teaching_weeks?: number[]
  days: number
  periods_per_day: number
  lessons: Schedule['lessons']
  placed: number
  hard_violations: number
  soft_penalty: number
}

export interface PinnedGenerationPreview {
  version_id: number
  job_id: string
  best_revision: string
  preview: GenerationPreview
}
