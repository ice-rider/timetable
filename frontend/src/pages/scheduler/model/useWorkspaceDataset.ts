import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { getJSON } from '@/shared/api'
import {
  fetchDatasetSummary,
  getDemoDatasetStatus,
  loadDemoDataset,
  type DatasetImportCounts,
} from '@/entities/dataset'
import { generationJobQueryKey } from './useGeneration.ts'
import { schedulesQueryKey } from './useSavedSchedule.ts'

const summaryQueryKey = ['dataset-summary']
const DATASET_VERSION_KEY = 'timetable-active-dataset-version'

type ReplacementImpact = {
  active_dataset_version_id?: number | null
  schedules_to_archive: number
  description: string
}

export function useWorkspaceDataset(onReplace: (message: string) => void) {
  const queryClient = useQueryClient()
  const [importedVersionID, setImportedVersionID] = useState<number | null>(() => {
    try {
      const value = Number(localStorage.getItem(DATASET_VERSION_KEY))
      return Number.isSafeInteger(value) && value > 0 ? value : null
    } catch {
      return null
    }
  })
  const dataset = useQuery({
    queryKey: summaryQueryKey,
    queryFn: ({ signal }) => fetchDatasetSummary(signal),
  })
  const demoStatus = useQuery({
    queryKey: ['demo-dataset-status'],
    queryFn: ({ signal }) => getDemoDatasetStatus(signal),
  })
  const replacementImpact = useQuery({
    queryKey: ['dataset-replacement-impact'],
    queryFn: ({ signal }) => getJSON<ReplacementImpact>('/api/dataset/replacement-impact', signal),
  })

  function datasetReplaced(
    heading: string,
    counts: Pick<DatasetImportCounts, 'dataset_version_id' | 'groups' | 'teachers' | 'lessons'>,
  ) {
    setImportedVersionID(counts.dataset_version_id)
    try {
      localStorage.setItem(DATASET_VERSION_KEY, String(counts.dataset_version_id))
    } catch {
      // The server remains the source of truth when browser storage is blocked.
    }
    onReplace(
      `${heading}: ${counts.groups} групп, ${counts.teachers} преподавателей, ${counts.lessons} занятий.`,
    )
    void queryClient.invalidateQueries({ queryKey: summaryQueryKey })
    void queryClient.invalidateQueries({ queryKey: ['dataset-replacement-impact'] })
    void queryClient.invalidateQueries({ queryKey: schedulesQueryKey })
    void queryClient.invalidateQueries({ queryKey: ['schedule'] })
    void queryClient.invalidateQueries({ queryKey: ['room-departments'] })
    for (const key of ['availability-teachers', 'availability-periods', 'teacher-availability']) {
      void queryClient.invalidateQueries({ queryKey: [key] })
    }
    void queryClient.invalidateQueries({ queryKey: generationJobQueryKey })
  }

  const loadDemo = useMutation({
    mutationFn: loadDemoDataset,
    onSuccess: (counts) => datasetReplaced('Демо-данные загружены', counts),
  })

  return {
    dataset,
    activeDatasetVersionID: replacementImpact.data
      ? (replacementImpact.data.active_dataset_version_id ?? null)
      : importedVersionID,
    activeDatasetVersionPending: replacementImpact.isPending || replacementImpact.isFetching,
    retryActiveDatasetVersion: replacementImpact.refetch,
    activeDatasetVersionError: replacementImpact.isError
      ? replacementImpact.error.message
      : undefined,
    hasImportedDataset: importedVersionID !== null,
    demoStatus,
    loadDemo,
    onImported: (counts: DatasetImportCounts) => datasetReplaced('Набор загружен', counts),
  }
}
