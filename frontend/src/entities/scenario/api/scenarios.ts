import { getJSON, postJSON } from '@/shared/api'
import type { CreateScenarioInput, Scenario, ScenarioVersion } from '../model/types.ts'

export function createScenario(input: CreateScenarioInput): Promise<Scenario> {
  return postJSON('/api/scenarios', input)
}

export function getScenario(id: number, signal?: AbortSignal): Promise<Scenario> {
  return getJSON(`/api/scenarios/${id}`, signal)
}

export function listScenarioVersions(id: number, signal?: AbortSignal): Promise<ScenarioVersion[]> {
  return getJSON(`/api/scenarios/${id}/versions`, signal)
}
