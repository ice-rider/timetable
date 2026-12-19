import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import {
  getGenerationJob,
  startGeneration,
  stopGeneration,
  continueGeneration,
  type GenerationJob,
} from '@/entities/generation-job'
import type { Weights } from '@/entities/weight-profile'
import type { ScenarioLayerState } from '@/entities/scenario'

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

type JobReference = { id: string; scenarioID: number | null }
const JOB_SCENARIO_KEY = `${JOB_ID_KEY}-scenario`

function writeJobReference(id: string, scenarioID: number | null) {
  try {
    localStorage.setItem(JOB_ID_KEY, id)
    if (scenarioID) localStorage.setItem(JOB_SCENARIO_KEY, String(scenarioID))
    else localStorage.removeItem(JOB_SCENARIO_KEY)
  } catch {
    // The scenario endpoint restores active jobs even when storage is disabled.
  }
}

export function useGeneration(
  scenarioID: number | null,
  activeScenarioJob?: string,
  resultJob?: string,
) {
  const queryClient = useQueryClient()
  const [storedJob] = useState<JobReference>(() => {
    try {
      return {
        id: localStorage.getItem(JOB_ID_KEY) ?? '',
        scenarioID: Number(localStorage.getItem(JOB_SCENARIO_KEY)) || null,
      }
    } catch {
      return { id: '', scenarioID: null }
    }
  })
  const [localJob, setLocalJob] = useState<JobReference | null | undefined>(undefined)
  const remembered = localJob === undefined ? storedJob : localJob
  const rememberedID = remembered?.scenarioID === scenarioID ? remembered.id : ''
  const jobID = activeScenarioJob || resultJob || rememberedID
  useEffect(() => {
    if (activeScenarioJob) writeJobReference(activeScenarioJob, scenarioID)
  }, [activeScenarioJob, scenarioID])
  const job = useQuery({
    queryKey: [...generationJobQueryKey, jobID],
    queryFn: ({ signal }) => getGenerationJob(jobID, signal),
    enabled: Boolean(jobID),
    refetchInterval: (query) => {
      const state = query.state.data
      return (!state && query.state.status !== 'error') || isActiveJob(state) ? 1000 : false
    },
  })

  function rememberJob(created: GenerationJob) {
    queryClient.setQueryData([...generationJobQueryKey, created.id], created)
    setLocalJob({ id: created.id, scenarioID: created.scenario_id ?? scenarioID })
    writeJobReference(created.id, created.scenario_id ?? scenarioID)
    if (created.scenario_id) {
      const key = ['scenario-layers', created.scenario_id]
      if (isActiveJob(created)) {
        queryClient.setQueryData<ScenarioLayerState>(key, (previous) =>
          previous ? { ...previous, active_job_id: created.id } : undefined,
        )
      }
      void queryClient.invalidateQueries({ queryKey: key })
    }
  }

  function resetJob() {
    setLocalJob(null)
    try {
      localStorage.removeItem(JOB_ID_KEY)
      localStorage.removeItem(JOB_SCENARIO_KEY)
    } catch {
      /* No persistent copy is needed to clear the in-memory job. */
    }
  }

  const start = useMutation({
    mutationFn: ({
      name,
      timeMode,
      durationSeconds,
      profileId,
      weights,
      scenarioId,
      requestedLayer,
    }: GenerationSettings) => {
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
    onSuccess: (updated) =>
      queryClient.setQueryData([...generationJobQueryKey, updated.id], updated),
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
