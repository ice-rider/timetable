import type { GenerationPreview } from '@/entities/generation-job'
import type { useScheduleFilters } from '../model/useScheduleFilters.ts'
import { Timetable } from './Timetable.tsx'
import { MissingHoursPanel } from './MissingHoursPanel.tsx'

export function SchedulePreview({
  preview,
  filters,
  versionID,
  actions,
}: {
  preview: GenerationPreview
  filters: ReturnType<typeof useScheduleFilters>
  versionID?: number
  actions?: React.ReactNode
}) {
  return (
    <section className="schedule-section live-schedule-section">
      <div className="section-heading">
        <div>
          <span className="eyebrow">
            {versionID
              ? `СНИМОК #${versionID} · ТОЛЬКО ЧТЕНИЕ`
              : 'ЛУЧШИЙ НАЙДЕННЫЙ ВАРИАНТ · ЧЕРНОВИК'}
          </span>
          <h2>
            {versionID ? `Закреплённый предпросмотр #${versionID}` : 'Промежуточное расписание'}
          </h2>
        </div>
        {actions}
      </div>

      <MissingHoursPanel
        breakdown={preview.missing_diagnostics}
        missingHours={preview.missing_hours}
        preview
      />

      <Timetable
        schedule={{
          ...preview,
          name: versionID ? 'Закреплённый вариант' : 'Текущий лучший вариант',
        }}
        filters={filters}
      />
    </section>
  )
}
