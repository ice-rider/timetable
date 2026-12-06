import { getJSON, postJSON } from '@/shared/api'
import type { GenerationJob } from '../model/types.ts'

export function getGenerationJob(id: string, signal?: AbortSignal): Promise<GenerationJob> {
  return getJSON(`/api/schedule-jobs/${id}`, signal)
}

export async function startGeneration(input: {
  name: string
  budget_seconds: number
  seed?: number
  weight_profile_id?: number | null
  weights?: Record<string, number>
  stop_when_zero?: boolean
  total_budget_seconds?: number
}): Promise<GenerationJob> {
  return postJSON('/api/schedule-jobs', input)
}

export async function stopGeneration(id: string): Promise<GenerationJob> {
  return postJSON(`/api/schedule-jobs/${id}/stop`)
}

export async function continueGeneration(
  id: string,
  input: { budget_seconds: number; stop_when_zero: boolean },
): Promise<GenerationJob> {
  return postJSON(`/api/schedule-jobs/${id}/continue`, input)
}
