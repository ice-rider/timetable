import { getJSON } from '@/shared/api'

export type RunActor = { type: 'human' | 'agent' | 'system'; id: string; display_name?: string }

export type Run = {
  id: string
  name: string
  status: string
  layer?: string
  scenario_id?: number
  scenario_name?: string
  owner?: RunActor
  can_manage: boolean
  initiator?: RunActor
  stopper?: RunActor
  dataset?: {
    id: number
    academic_period?: string
    name?: string
    summary?: {
      groups?: number
      teachers?: number
      rooms?: number
      curriculum_items?: number
      lessons?: number
    }
  }
  effective_weights?: Record<string, number>
  weight_profile_id?: number
  weight_profile_name?: string
  seed?: number
  seed_exact?: string
  continuation_of?: string
  attempt?: number
  time_mode: string
  duration_seconds?: number
  created_at: string
  started_at?: string
  finished_at?: string
  schedule_id?: number
  parent_schedule_id?: number
  result_version_id?: number
  approval_state: 'approved' | 'draft' | 'not_applicable'
  outcome?: {
    placed: number
    lessons: number
    hard_violations: number
    soft_penalty: number
    ready?: boolean
  }
}

export type RunEvent = {
  id: string
  kind: string
  at: string
  actor?: RunActor
  scenario_id?: number
  job_id?: string
  before_schedule_id?: number
  after_schedule_id?: number
  before_version_id?: number
  after_version_id?: number
  draft_revision?: number
  details?: Record<string, unknown>
}

export type RunsResponse = { runs: Run[]; next_before?: string }
export type RunDetail = {
  run: Run
  events: RunEvent[]
  events_truncated?: boolean
  next_events_before?: string
}
export type RunsFilter = { scenarioID?: number }

export function listRuns(
  filter: RunsFilter,
  before?: string,
  signal?: AbortSignal,
): Promise<RunsResponse> {
  const query = new URLSearchParams({ limit: '50' })
  if (filter.scenarioID) query.set('scenario_id', String(filter.scenarioID))
  if (before) query.set('before', before)
  return getJSON(`/api/runs?${query}`, signal)
}

export function getRun(id: string, signal?: AbortSignal, before?: string): Promise<RunDetail> {
  const query = before ? `?${new URLSearchParams({ events_before: before })}` : ''
  return getJSON(`/api/runs/${encodeURIComponent(id)}${query}`, signal)
}
