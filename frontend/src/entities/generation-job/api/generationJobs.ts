import { getJSON, postJSON } from '@/shared/api'
import type { GenerationJob, PinnedGenerationPreview } from '../model/types.ts'

export function getGenerationJob(id: string, signal?: AbortSignal): Promise<GenerationJob> {
  return getJSON(`/api/schedule-jobs/${id}`, signal)
}

type GenerationTime =
  | { time_mode: 'duration'; duration_seconds: number; budget_seconds?: never }
  | { time_mode: 'until_stopped'; duration_seconds?: never; budget_seconds?: never }
  | { time_mode?: never; duration_seconds?: never; budget_seconds: number }

export async function startGeneration(
  input: GenerationTime & {
    name: string
    scenario_id?: number
    layer?: 'full_time' | 'full_time_part_time' | 'all_forms'
    seed?: number
    weight_profile_id?: number | null
    weights?: Record<string, number>
    stop_when_zero?: boolean
    total_budget_seconds?: number
  },
): Promise<GenerationJob> {
  return postJSON('/api/schedule-jobs', input)
}

export async function stopGeneration(id: string): Promise<GenerationJob> {
  return postJSON(`/api/schedule-jobs/${id}/stop`)
}

export async function continueGeneration(
  id: string,
  input: GenerationTime & { stop_when_zero?: boolean },
): Promise<GenerationJob> {
  return postJSON(`/api/schedule-jobs/${id}/continue`, input)
}

export function pinGenerationPreview(
  id: string,
  revision: string,
): Promise<PinnedGenerationPreview> {
  return postJSON(`/api/schedule-jobs/${id}/previews`, { best_revision: revision })
}

export function getPinnedGenerationPreview(
  id: string,
  revision: string,
  signal?: AbortSignal,
): Promise<PinnedGenerationPreview> {
  return getJSON(`/api/schedule-jobs/${id}/previews/${revision}`, signal)
}
