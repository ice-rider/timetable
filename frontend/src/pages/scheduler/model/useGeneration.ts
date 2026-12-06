import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import {
  continueGeneration,
  getGenerationJob,
  startGeneration,
  stopGeneration,
  type GenerationJob,
} from '@/entities/generation-job'
import type { Weights } from '@/entities/weight-profile'

const JOB_ID_KEY = 'timetable-generation-job'
const UNLIMITED_KEY = 'timetable-generation-unlimited'
const CONTINUE_UNTIL_SOLVED = 999
const CHECKPOINT_BUDGET_SECONDS = 300

export type GenerationSettings = {
  name: string
  budget: number
  profileId: number | null
  weights: Weights
}

export const generationJobQueryKey = ['generation-job']

function isActiveJob(job?: GenerationJob): boolean {
  return job?.status === 'queued' || job?.status === 'running'
}

export function useGeneration(onNewJob: () => void) {
  const queryClient = useQueryClient()
  const [jobID, setJobID] = useState(() => localStorage.getItem(JOB_ID_KEY) ?? '')
  const [unlimited, setUnlimited] = useState(() => localStorage.getItem(UNLIMITED_KEY) === '1')
  const continuedFrom = useRef('')
  const job = useQuery({
    queryKey: [...generationJobQueryKey, jobID],
    queryFn: ({ signal }) => getGenerationJob(jobID, signal),
    enabled: Boolean(jobID),
    refetchInterval: (query) => {
      const state = query.state.data
      return !state || isActiveJob(state) ? 1000 : false
    },
  })

  function changeUnlimited(value: boolean) {
    setUnlimited(value)
    localStorage.setItem(UNLIMITED_KEY, value ? '1' : '0')
  }

  function rememberJob(created: GenerationJob) {
    setJobID(created.id)
    onNewJob()
    localStorage.setItem(JOB_ID_KEY, created.id)
  }

  function resetJob() {
    setJobID('')
    localStorage.removeItem(JOB_ID_KEY)
  }

  const start = useMutation({
    mutationFn: ({ name, budget, profileId, weights }: GenerationSettings) =>
      startGeneration({
        name,
        budget_seconds: budget === CONTINUE_UNTIL_SOLVED ? CHECKPOINT_BUDGET_SECONDS : budget,
        stop_when_zero: budget === CONTINUE_UNTIL_SOLVED,
        weight_profile_id: profileId,
        weights,
      }),
    onSuccess: (created, { budget }) => {
      changeUnlimited(budget === CONTINUE_UNTIL_SOLVED)
      rememberJob(created)
    },
  })
  const proceed = useMutation({
    mutationFn: (id: string) =>
      continueGeneration(id, { budget_seconds: CHECKPOINT_BUDGET_SECONDS, stop_when_zero: true }),
    onSuccess: rememberJob,
    onError: () => changeUnlimited(false),
  })
  const { mutate: continueJob } = proceed

  useEffect(() => {
    const done = job.data
    if (!unlimited || !done || done.id !== jobID || isActiveJob(done)) return
    const solved = done.hard_violations === 0 && done.soft_penalty === 0
    if (done.status !== 'completed' || solved) {
      queueMicrotask(() => changeUnlimited(false))
      return
    }
    if (continuedFrom.current === done.id) return
    continuedFrom.current = done.id
    continueJob(done.id)
  }, [unlimited, job.data, jobID, continueJob])

  const stop = useMutation({
    mutationFn: () => stopGeneration(jobID),
    onSuccess: (updated) => queryClient.setQueryData([...generationJobQueryKey, jobID], updated),
  })

  function stopAndSave() {
    changeUnlimited(false)
    stop.mutate()
  }

  return {
    job,
    busy: isActiveJob(job.data),
    resetJob,
    start,
    proceed,
    stop,
    stopAndSave,
  }
}
