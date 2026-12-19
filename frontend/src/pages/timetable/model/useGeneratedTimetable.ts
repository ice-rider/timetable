import { useEffect, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { getSchedule } from '@/entities/schedule'
import { serializeSchedule } from '@/features/export-schedule'
import { PENDING_TTX_STORAGE_KEY } from '@/shared/lib/timetable-handoff'

export function useGeneratedTimetable(uploadFiles: (files: File[]) => Promise<void>) {
  const { pathname, search } = useLocation()
  const navigate = useNavigate()
  const consumed = useRef(false)
  const params = new URLSearchParams(search)
  const scheduleParam = params.get('schedule_id')
  const numericID = Number(scheduleParam)
  const scheduleID =
    scheduleParam && /^[1-9]\d*$/.test(scheduleParam) && Number.isSafeInteger(numericID)
      ? numericID
      : null
  const requested = params.get('generated') === '1' && scheduleParam === null
  const [attempt, setAttempt] = useState(0)
  const [settled, setSettled] = useState<{ id: number; attempt: number; error?: string }>()
  const settledCurrent = settled?.id === scheduleID && settled?.attempt === attempt

  useEffect(() => {
    if (!scheduleID || settledCurrent) return
    const controller = new AbortController()
    void getSchedule(scheduleID, controller.signal)
      .then(async (schedule) => {
        if (controller.signal.aborted) return
        const text = serializeSchedule(schedule, true)
        await uploadFiles([
          new File([text], `schedule-${scheduleID}.ttx`, { type: 'application/x-ndjson' }),
        ])
        if (!controller.signal.aborted) setSettled({ id: scheduleID, attempt })
      })
      .catch((error: unknown) => {
        if (!controller.signal.aborted)
          setSettled({
            id: scheduleID,
            attempt,
            error: error instanceof Error ? error.message : String(error),
          })
      })
    return () => controller.abort()
  }, [attempt, scheduleID, settledCurrent, uploadFiles])

  // Backward compatibility for already-open tabs with the old one-time handoff.
  useEffect(() => {
    if (consumed.current || !requested) return
    consumed.current = true
    try {
      const ttx = window.sessionStorage.getItem(PENDING_TTX_STORAGE_KEY)
      if (!ttx) return
      window.sessionStorage.removeItem(PENDING_TTX_STORAGE_KEY)
      window.setTimeout(() => {
        void uploadFiles([
          new File([ttx], 'generated-schedule.ttx', { type: 'application/x-ndjson' }),
        ])
      }, 0)
      navigate(pathname, { replace: true })
    } catch {
      /* The legacy handoff needs tab storage; manual upload still works. */
    }
  }, [navigate, pathname, requested, uploadFiles])

  let generatedFileMissing = false
  if (requested) {
    try {
      generatedFileMissing = !window.sessionStorage.getItem(PENDING_TTX_STORAGE_KEY)
    } catch {
      generatedFileMissing = true
    }
  }
  return {
    generatedFileMissing,
    loading: scheduleID !== null && !settledCurrent,
    error:
      scheduleParam !== null && scheduleID === null
        ? 'Некорректный номер сохранённого расписания.'
        : settledCurrent
          ? settled?.error
          : undefined,
    retry: scheduleID === null ? undefined : () => setAttempt((number) => number + 1),
    close: scheduleParam === null ? undefined : () => navigate(pathname, { replace: true }),
  }
}
