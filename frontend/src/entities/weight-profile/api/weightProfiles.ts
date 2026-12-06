import { deleteJSON, getJSON, postJSON, putJSON } from '@/shared/api'
import type { WeightProfile } from '../model/types.ts'

export function listWeightProfiles(signal?: AbortSignal): Promise<WeightProfile[]> {
  return getJSON('/api/weight-profiles', signal)
}

export function getWeightProfile(id: number, signal?: AbortSignal): Promise<WeightProfile> {
  return getJSON(`/api/weight-profiles/${id}`, signal)
}

export function createWeightProfile(input: {
  name: string
  weights: Record<string, number>
}): Promise<WeightProfile> {
  return postJSON('/api/weight-profiles', input)
}

export function updateWeightProfile(
  id: number,
  input: { name: string; weights: Record<string, number> },
): Promise<WeightProfile> {
  return putJSON(`/api/weight-profiles/${id}`, input)
}

export async function deleteWeightProfile(id: number): Promise<void> {
  await deleteJSON(`/api/weight-profiles/${id}`)
}
