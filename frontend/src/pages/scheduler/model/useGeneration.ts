import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import {
  getGenerationJob,
  startGeneration,
  stopGeneration,
  continueGeneration,
  type GenerationJob,
} from '@/entities/generation-job'
import type { Weights } from '@/entities/weight-profile'

const JOB_ID_KEY = 'timetable-generation-job'

export type GenerationSettings = {
  name: string
  timeMode: 'duration' | 'until_stopped'
  durationSeconds?: number
  profileId: number | null
  weights: Weights
  scenarioId?: number
  requestedLayer?: 'full_time' | 'full_time_part_time' | 'all_forms'
}

export const generationJobQueryKey = ['generation-job']

function isActiveJob(job?: GenerationJob): boolean {
  return job?.status === 'queued' || job?.status === 'running'
}

export function useGeneration(onNewJob: () => void) {
  const queryClient = useQueryClient()
  const [jobID, setJobID] = useState(() => localStorage.getItem(JOB_ID_KEY) ?? '')
  const job = useQuery({
    queryKey: [...generationJobQueryKey, jobID],
    queryFn: ({ signal }) => getGenerationJob(jobID, signal),
    enabled: Boolean(jobID),
    refetchInterval: (query) => {
      const state = query.state.data
      return !state || isActiveJob(state) ? 1000 : false
    },
  })

  function rememberJob(created: GenerationJob) {
    queryClient.setQueryData([...generationJobQueryKey, created.id], created)
    setJobID(created.id)
    onNewJob()
    localStorage.setItem(JOB_ID_KEY, created.id)
    if (created.scenario_id) {
      void queryClient.invalidateQueries({ queryKey: ['scenario-layers', created.scenario_id] })
    }
  }

  function resetJob() {
    setJobID('')
    localStorage.removeItem(JOB_ID_KEY)
  }

  const start = useMutation({
    mutationFn: ({ name, timeMode, durationSeconds, profileId, weights, scenarioId, requestedLayer }: GenerationSettings) => {
      const common = {
        name,
        weight_profile_id: profileId,
        weights,
        ...(scenarioId ? { scenario_id: scenarioId } : {}),
        ...(requestedLayer ? { layer: requestedLayer } : {}),
      }
      return timeMode === 'duration'
        ? startGeneration({
            ...common,
            time_mode: 'duration',
            duration_seconds: durationSeconds ?? 30,
          })
        : startGeneration({ ...common, time_mode: 'until_stopped' })
    },
    onSuccess: rememberJob,
  })

  const stop = useMutation({
    mutationFn: () => stopGeneration(jobID),
    onSuccess: (updated) => queryClient.setQueryData([...generationJobQueryKey, jobID], updated),
  })

  const continueCurrent = useMutation({
    mutationFn: () => continueGeneration(jobID, { time_mode: 'duration', duration_seconds: 30 }),
    onSuccess: rememberJob,
  })

  function stopAndSave() {
    stop.mutate()
  }

  return {
    job,
    busy: isActiveJob(job.data) || (Boolean(jobID) && job.isPending),
    resetJob,
    start,
    stop,
    stopAndSave,
    continueCurrent,
  }
}
