import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getScenarioLayers } from '@/entities/scenario'
import { getSchedule } from '@/entities/schedule'
import { NativeScheduleEditor } from '@/pages/scheduler/ui/NativeScheduleEditor.tsx'
import { useScheduleFilters } from '@/pages/scheduler/model/useScheduleFilters.ts'
import type { NativeDraftHandoff } from '../model/useGeneratedTimetable.ts'
import '@/pages/scheduler/styles.css'

export function VisualizerDraft({
  handoff,
  onExit,
}: {
  handoff: NativeDraftHandoff
  onExit: () => void
}) {
  const { scenarioID } = handoff
  const [scheduleID, setScheduleID] = useState(handoff.scheduleID)
  const filters = useScheduleFilters()
  const layers = useQuery({
    queryKey: ['scenario-layers', scenarioID],
    queryFn: ({ signal }) => getScenarioLayers(scenarioID, signal),
    retry: false,
  })
  const schedule = useQuery({
    queryKey: ['schedule', scheduleID],
    queryFn: ({ signal }) => getSchedule(scheduleID, signal),
    retry: false,
  })
  const ready = layers.data?.parent_schedule_id === scheduleID && !layers.data?.active_job_id
  return (
    <section className="timetable-workspace scheduler-page" aria-label="Черновик визуализатора">
      <div className="section-heading">
        <div>
          <span className="eyebrow">СЦЕНАРИЙ №{scenarioID}</span>
          <h2>Перенос занятий</h2>
          <p className="muted">
            Исходный вариант сохранится. Проверьте перенос перед добавлением в черновик.
          </p>
        </div>
        <button type="button" className="quiet-button" onClick={onExit}>
          Вернуться к визуализации
        </button>
      </div>
      {layers.isError || schedule.isError ? (
        <p role="alert">
          Не удалось открыть актуальный черновик. Вернитесь в планировщик и обновите сценарий.
        </p>
      ) : layers.isPending || schedule.isPending ? (
        <p role="status">Открываем черновик…</p>
      ) : !ready ? (
        <p role="status">
          Этот вариант больше не является текущим черновиком или уже идёт новый расчёт.
        </p>
      ) : (
        <NativeScheduleEditor
          key={scheduleID}
          schedule={schedule.data}
          filters={filters}
          canEdit
          draftEnabled
          scenarioID={scenarioID}
          layerRevision={layers.data.revision}
          onSaved={async (id) => {
            if (id) setScheduleID(id)
            await layers.refetch()
          }}
        />
      )}
    </section>
  )
}
