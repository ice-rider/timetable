import { getJSON } from '@/shared/api'
import type { Schedule, ScheduleSummary } from '../model/types.ts'

export function listSchedules(signal?: AbortSignal): Promise<ScheduleSummary[]> {
  return getJSON('/api/schedules', signal)
}

export function getSchedule(id: number, signal?: AbortSignal): Promise<Schedule> {
  return getJSON(`/api/schedules/${id}`, signal)
}
