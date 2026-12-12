import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  fetchDatasetSummary,
  getDemoDatasetStatus,
  loadDemoDataset,
  type DatasetImportCounts,
} from '@/entities/dataset'
import { generationJobQueryKey } from './useGeneration.ts'
import { schedulesQueryKey } from './useSavedSchedule.ts'

const summaryQueryKey = ['dataset-summary']

export function useWorkspaceDataset(onReplace: (message: string) => void) {
  const queryClient = useQueryClient()
  const dataset = useQuery({
    queryKey: summaryQueryKey,
    queryFn: ({ signal }) => fetchDatasetSummary(signal),
  })
  const demoStatus = useQuery({
    queryKey: ['demo-dataset-status'],
    queryFn: ({ signal }) => getDemoDatasetStatus(signal),
  })

  function datasetReplaced(
    heading: string,
    counts: Pick<DatasetImportCounts, 'groups' | 'teachers' | 'lessons'>,
  ) {
    onReplace(
      `${heading}: ${counts.groups} групп, ${counts.teachers} преподавателей, ${counts.lessons} занятий.`,
    )
    void queryClient.invalidateQueries({ queryKey: summaryQueryKey })
    void queryClient.invalidateQueries({ queryKey: schedulesQueryKey })
    void queryClient.invalidateQueries({ queryKey: ['schedule'] })
    void queryClient.invalidateQueries({ queryKey: generationJobQueryKey })
  }

  const loadDemo = useMutation({
    mutationFn: loadDemoDataset,
    onSuccess: (counts) => datasetReplaced('Демо-данные загружены', counts),
  })

  return {
    dataset,
    demoStatus,
    loadDemo,
    onImported: (counts: DatasetImportCounts) => datasetReplaced('Набор загружен', counts),
  }
}
