import { getJSON, postJSON } from '@/shared/api'
import type { Schedule, ScheduleSummary } from '../model/types.ts'

export interface ScheduleDraftChange {
  lesson_id: number
  unplace?: boolean
  slot: { day: string; period: number; parity?: 'every' | 'odd' | 'even' }
  room_id?: number
  pinned?: boolean
}

export interface ScheduleDraft {
  scenario_id: number
  base_version_id: number
  base_schedule_id: number
  revision: number
  changes: ScheduleDraftChange[]
  can_undo: boolean
  can_redo: boolean
  stale: boolean
}

export function getScenarioDraft(scenarioID: number, signal?: AbortSignal): Promise<ScheduleDraft> {
  return getJSON(`/api/scenarios/${scenarioID}/draft`, signal)
}

export function rejectScenarioDraft(
  scenarioID: number,
  revision: number,
): Promise<{ rejected: boolean }> {
  return postJSON(`/api/scenarios/${scenarioID}/draft/reject`, { revision })
}

export function getScheduleDraft(scheduleId: number, signal?: AbortSignal): Promise<ScheduleDraft> {
  return getJSON(`/api/schedules/${scheduleId}/draft`, signal)
}

export interface ScheduleDraftEvaluation {
  valid: boolean
  revision: number
  layer_revision: number
  before: { lesson_id: number; placed: boolean; day?: string; period?: number; duration?: number }[]
  after: { lesson_id: number; placed: boolean; day?: string; period?: number; duration?: number }[]
  before_soft_penalty: number
  after_soft_penalty: number
  incremental_soft_delta_weighted: number
  evaluation: {
    violations: { rule: string; strictness: string; message: string }[] | null
    introduced: { rule: string; strictness: string; message: string }[] | null
    blocking_count: number
    soft_delta: Record<string, number>
  }
}

export function evaluateScheduleDraft(
  scheduleId: number,
  scenarioID: number,
  revision: number,
  layerRevision: number,
  changes: ScheduleDraftChange[],
) {
  return postJSON<ScheduleDraftEvaluation>(`/api/schedules/${scheduleId}/draft/evaluate`, {
    scenario_id: scenarioID,
    revision,
    layer_revision: layerRevision,
    changes,
  })
}

type DraftTarget = { scenario_id: number; layer_revision: number }

export function moveScheduleDraft(
  scheduleId: number,
  revision: number,
  changes: ScheduleDraftChange[],
  target?: DraftTarget,
) {
  return postJSON<{ draft: ScheduleDraft; evaluation: unknown }>(
    `/api/schedules/${scheduleId}/draft/move`,
    { revision, changes, ...target },
  )
}

export function updateScheduleDraft(
  scheduleId: number,
  action: 'undo' | 'redo' | 'reject',
  revision: number,
  target?: DraftTarget,
) {
  return postJSON<ScheduleDraft | { rejected: boolean }>(
    `/api/schedules/${scheduleId}/draft/${action}`,
    { revision, ...target },
  )
}

export function commitScheduleDraft(scheduleId: number, revision: number, target?: DraftTarget) {
  return postJSON<{ version_id: number; schedule_id: number }>(
    `/api/schedules/${scheduleId}/draft/commit`,
    { revision, ...target },
  )
}

export function listSchedules(signal?: AbortSignal): Promise<ScheduleSummary[]> {
  return getJSON('/api/schedules', signal)
}

export function getSchedule(id: number, signal?: AbortSignal): Promise<Schedule> {
  return getJSON(`/api/schedules/${id}`, signal)
}

export function moveScheduleLesson(
  scheduleId: number,
  lessonId: number,
  day: string,
  period: number,
) {
  return postJSON(`/api/schedules/${scheduleId}/move`, {
    changes: [{ lesson_id: lessonId, slot: { day, period } }],
  })
}
