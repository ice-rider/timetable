import { getJSON, postJSON } from '@/shared/api'
import type {
  AdvanceScenarioLayerInput,
  CreateScenarioInput,
  ForkScenarioInput,
  RestoreScenarioVersionResult,
  Scenario,
  ScenarioLayerState,
  ScenarioVersion,
  VUCDayVersionInput,
} from '../model/types.ts'

export interface VersionComparisonPlacement {
  lesson_id: number
  placed: boolean
  day?: number
  period?: number
  parity?: string
  weeks?: number[]
  room_id?: number
  audience?: string[]
  teacher_ids?: number[]
}
export interface VersionComparisonChange {
  lesson_id: number
  kind: 'added' | 'removed' | 'changed'
  fields?: string[]
  before?: VersionComparisonPlacement
  after?: VersionComparisonPlacement
}
export interface VersionComparisonViolation {
  rule: string
  strictness: string
  lesson_ids: number[]
  resource?: { kind: string; id: number }
  slot?: { day: string; period: number; parity?: string }
  message: string
}
export interface VersionComparison {
  left_version_id: number
  right_version_id: number
  dataset_compatible: boolean
  calendar_compatible: boolean
  compatibility_reason?: string
  teaching_weeks?: number[]
  week_parities?: Array<{ week: number; cycle: 'odd' | 'even' }>
  days?: number
  periods_per_day?: number
  changes?: { added: number; removed: number; changed: number; changes: VersionComparisonChange[] }
  left_metrics?: {
    soft_penalty: number
    hard_violations: number
    violations: VersionComparisonViolation[]
  }
  right_metrics?: {
    soft_penalty: number
    hard_violations: number
    violations: VersionComparisonViolation[]
  }
}

export function createScenario(input: CreateScenarioInput): Promise<Scenario> {
  return postJSON('/api/scenarios', input)
}

export function getScenario(id: number, signal?: AbortSignal): Promise<Scenario> {
  return getJSON(`/api/scenarios/${id}`, signal)
}

export function listScenarioVersions(id: number, signal?: AbortSignal): Promise<ScenarioVersion[]> {
  return getJSON(`/api/scenarios/${id}/versions`, signal)
}

export function listScenarioHistory(id: number, signal?: AbortSignal): Promise<ScenarioVersion[]> {
  return getJSON(`/api/scenarios/${id}/history`, signal)
}

export function forkScenario(id: number, input: ForkScenarioInput): Promise<Scenario> {
  return postJSON(`/api/scenarios/${id}/branches`, input)
}

export function approveScenarioVersion(
  id: number,
  versionID: number,
  confirmedSurplusHours?: number,
): Promise<{ scenario_id: number; version_id: number; approved: boolean }> {
  return postJSON(
    `/api/scenarios/${id}/versions/${versionID}/approve`,
    confirmedSurplusHours === undefined
      ? undefined
      : { confirm_surplus_hours: confirmedSurplusHours },
  )
}

export function compareScenarioVersions(
  id: number,
  left: number,
  right: number,
  signal?: AbortSignal,
): Promise<VersionComparison> {
  const query = new URLSearchParams({
    left_version_id: String(left),
    right_version_id: String(right),
  })
  return getJSON(`/api/scenarios/${id}/comparison?${query}`, signal)
}

export function createVUCDayVersion(
  id: number,
  input: VUCDayVersionInput,
): Promise<ScenarioVersion> {
  return postJSON(`/api/scenarios/${id}/vuc-day-versions`, input)
}

export function getScenarioLayers(id: number, signal?: AbortSignal): Promise<ScenarioLayerState> {
  return getJSON(`/api/scenarios/${id}/layers`, signal)
}

export function advanceScenarioLayer(
  id: number,
  input: AdvanceScenarioLayerInput,
): Promise<ScenarioLayerState> {
  return postJSON(`/api/scenarios/${id}/layers/advance`, input)
}

export function restoreScenarioVersion(
  id: number,
  versionID: number,
  revision: number,
): Promise<RestoreScenarioVersionResult> {
  return postJSON(`/api/scenarios/${id}/versions/${versionID}/restore`, { revision })
}
