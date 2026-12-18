import { getJSON, postJSON } from '@/shared/api'
import type { DatasetImportCounts, DatasetSummary, PortableDataset } from '../model/types.ts'

export function importDataset(
  dataset: PortableDataset,
  academicPeriod?: string,
  expectedVersion?: number,
): Promise<DatasetImportCounts> {
  const normalizedPeriod = academicPeriod?.trim()
  return postJSON('/api/dataset', {
    confirm_replace: true,
    ...(normalizedPeriod ? { academic_period: normalizedPeriod } : {}),
    ...(expectedVersion !== undefined ? { expected_dataset_version_id: expectedVersion } : {}),
    dataset,
  })
}

export function getDemoDatasetStatus(signal?: AbortSignal): Promise<{ enabled: boolean }> {
  return getJSON('/api/demo/dataset', signal)
}

export function loadDemoDataset(): Promise<DatasetImportCounts> {
  return postJSON('/api/demo/dataset', { confirm_replace: true })
}

export async function fetchDatasetSummary(signal?: AbortSignal): Promise<DatasetSummary> {
  const [groups, teachers, rooms, items] = await Promise.all([
    getJSON<unknown[]>('/api/groups', signal),
    getJSON<unknown[]>('/api/teachers', signal),
    getJSON<unknown[]>('/api/rooms', signal),
    getJSON<{ lessons: { id: number }[] }[]>('/api/curriculum-items', signal),
  ])
  return {
    groups: groups.length,
    teachers: teachers.length,
    rooms: rooms.length,
    items: items.length,
    lessons: items.reduce((total, item) => total + item.lessons.length, 0),
  }
}
