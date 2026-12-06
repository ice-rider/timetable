import { downloadTimetable } from '../model/ttx.ts'
import type { MergedModel } from '../model/types.ts'
import { ViolationsBadge } from './ViolationsBadge.tsx'

interface Props {
  model: MergedModel
  selectedLessonIds: Set<number> | null
  onOpenViolations: () => void
  onSelectViolation: (lessonIds: number[]) => void
  onReset: () => void
}

export function TimetableSummary({
  model,
  selectedLessonIds,
  onOpenViolations,
  onSelectViolation,
  onReset,
}: Props) {
  return (
    <section className="visualizer-summary no-print mb-3 flex flex-wrap items-center gap-3">
      <div className="app-counts text-sm text-slate-600">
        {model.sources.length} файл(ов) · {model.lessons.length} занятий · {model.teachers.length}{' '}
        преподавателей · {model.groups.length} групп · {model.rooms.length} кабинетов
      </div>
      <div className="app-header-actions ml-auto flex items-center gap-2">
        <button
          onClick={() => downloadTimetable(model)}
          className="app-button rounded border border-slate-300 px-3 py-1 text-sm hover:bg-slate-100"
        >
          Скачать JSON (TTX/1)
        </button>
        <ViolationsBadge
          violations={model.violations}
          softTotal={model.softTotal}
          onOpen={onOpenViolations}
          activeLessonIds={selectedLessonIds}
          onSelect={onSelectViolation}
        />
        <button
          onClick={() => window.print()}
          className="app-button rounded border border-slate-300 px-3 py-1 text-sm hover:bg-slate-100"
        >
          Печать
        </button>
        <button
          onClick={onReset}
          className="app-button rounded border border-slate-300 px-3 py-1 text-sm hover:bg-slate-100"
        >
          Загрузить ещё
        </button>
      </div>
    </section>
  )
}
