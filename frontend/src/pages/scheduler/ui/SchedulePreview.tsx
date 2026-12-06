import type { GenerationPreview } from '@/entities/generation-job'
import type { useScheduleFilters } from '../model/useScheduleFilters.ts'
import { Timetable } from './Timetable.tsx'

export function SchedulePreview({
  preview,
  filters,
}: {
  preview: GenerationPreview
  filters: ReturnType<typeof useScheduleFilters>
}) {
  return (
    <section className="schedule-section live-schedule-section">
      <div className="section-heading">
        <div>
          <span className="eyebrow">ЛУЧШИЙ НАЙДЕННЫЙ ВАРИАНТ · ЧЕРНОВИК</span>
          <h2>Промежуточное расписание</h2>
        </div>
      </div>

      <Timetable schedule={{ ...preview, name: 'Текущий лучший вариант' }} filters={filters} />
    </section>
  )
}
