import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import type { GenerationJob } from '@/entities/generation-job'
import { getSchedule, listSchedules } from '@/entities/schedule'

export const schedulesQueryKey = ['schedules']

export function useSavedSchedule(
  job: GenerationJob | undefined,
  selectedScheduleID: number | null,
) {
  const queryClient = useQueryClient()
  const schedules = useQuery({
    queryKey: schedulesQueryKey,
    queryFn: ({ signal }) => listSchedules(signal),
  })
  const scheduleID = selectedScheduleID ?? job?.schedule_id ?? schedules.data?.[0]?.id ?? null
  const schedule = useQuery({
    queryKey: ['schedule', scheduleID],
    queryFn: ({ signal }) => {
      if (scheduleID === null) throw new Error('Не выбрано расписание')
      return getSchedule(scheduleID, signal)
    },
    enabled: scheduleID !== null,
  })
  useEffect(() => {
    if (job?.schedule_id && job.status !== 'failed') {
      void queryClient.invalidateQueries({ queryKey: schedulesQueryKey })
    }
  }, [job?.schedule_id, job?.status, queryClient])

  return { schedules, scheduleID, schedule }
}
