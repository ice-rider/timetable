import type { ScheduleExternalFact } from '@/features/external-facts/model'
import { useEffect, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { getSchedule, getScenarioDraft } from '@/entities/schedule'
import { getScenarioLayers } from '@/entities/scenario'
import { serializeSchedule } from '@/features/export-schedule'
import { PENDING_TTX_STORAGE_KEY } from '@/shared/lib/timetable-handoff'

export function useGeneratedTimetable(uploadFiles: (files: File[]) => Promise<void>) {
  const { pathname, search, state } = useLocation()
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
  const [settled, setSettled] = useState<{
    id: number
    attempt: number
    error?: string
    externalFacts?: ScheduleExternalFact[]
  }>()
  const settledCurrent = settled?.id === scheduleID && settled?.attempt === attempt

  const native = readNativeDraftHandoff(state, scheduleID)
  const scenarioID = native?.scenarioID
  const layerRevision = native?.layerRevision
  const [nativeChecked, setNativeChecked] = useState<{ key: string; allowed: boolean }>()
  const nativeKey = `${scenarioID ?? ''}/${scheduleID ?? ''}/${layerRevision ?? ''}`
  useEffect(() => {
    if (
      !scenarioID ||
      !scheduleID ||
      layerRevision === undefined ||
      !settledCurrent ||
      settled?.error
    )
      return
    const controller = new AbortController()
    void Promise.all([
      getScenarioLayers(scenarioID, controller.signal),
      getScenarioDraft(scenarioID, controller.signal),
    ])
      .then(([layers, draft]) => {
        if (controller.signal.aborted) return
        setNativeChecked({
          key: nativeKey,
          allowed:
            layers.scenario_id === scenarioID &&
            layers.parent_schedule_id === scheduleID &&
            layers.revision === layerRevision &&
            !layers.active_job_id &&
            draft.scenario_id === scenarioID &&
            draft.base_schedule_id === scheduleID &&
            !draft.stale,
        })
      })
      .catch(() => {
        if (!controller.signal.aborted) setNativeChecked({ key: nativeKey, allowed: false })
      })
    return () => controller.abort()
  }, [scenarioID, scheduleID, layerRevision, settledCurrent, settled?.error, nativeKey])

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
        if (!controller.signal.aborted)
          setSettled({ id: scheduleID, attempt, externalFacts: schedule.external_facts })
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
    externalFacts: settledCurrent ? settled?.externalFacts : undefined,
    nativeDraft:
      native && nativeChecked?.key === nativeKey && nativeChecked.allowed ? native : undefined,
    draftEditorHref:
      native && nativeChecked?.key === nativeKey && nativeChecked.allowed
        ? nativeEditorPath(native)
        : undefined,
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

export type NativeDraftHandoff = {
  scenarioID: number
  scheduleID: number
  layerRevision: number
  step?: string
  profileID?: number
}
function readNativeDraftHandoff(
  state: unknown,
  scheduleID: number | null,
): NativeDraftHandoff | undefined {
  if (!state || typeof state !== 'object' || !('nativeDraft' in state)) return undefined
  const value = state.nativeDraft as Partial<NativeDraftHandoff> | undefined
  if (
    !value ||
    scheduleID === null ||
    value.scheduleID !== scheduleID ||
    !Number.isSafeInteger(value.scenarioID) ||
    (value.scenarioID ?? 0) < 1 ||
    !Number.isSafeInteger(value.layerRevision) ||
    (value.layerRevision ?? -1) < 0
  )
    return undefined
  return value as NativeDraftHandoff
}

function nativeEditorPath(value: NativeDraftHandoff) {
  const query = new URLSearchParams({
    scenario_id: String(value.scenarioID),
    schedule_id: String(value.scheduleID),
  })
  if (value.profileID && Number.isSafeInteger(value.profileID) && value.profileID > 0) {
    query.set('profile_id', String(value.profileID))
  }
  return `/make-timetable/review?${query}#saved-schedules`
}
