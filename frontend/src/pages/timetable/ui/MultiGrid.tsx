import type { Lesson } from '@/entities/review-report'
import type { HalfWeek, ParityTab } from '../model/parity'
import type { MultiWeek } from '../model/schedule'
import type { ScheduleOrientation } from '../model/viewPreferences'
import type { LessonCardVariant } from './LessonCard.tsx'
import { MultiGridTable, type MultiGridTableProps } from './MultiGridTable.tsx'

interface Props {
  week: MultiWeek
  violated: Set<number>
  variant: LessonCardVariant
  compact?: boolean
  highlightFree?: boolean
  highlightCommonFree?: boolean
  tab: ParityTab
  dense?: boolean
  layout?: ScheduleOrientation
}

function filterMultiWeek(week: MultiWeek, half: HalfWeek): MultiWeek {
  const cells = new Map<string, Lesson[]>()
  for (const [key, lessons] of week.cells) {
    const filtered = lessons.filter((lesson) => lesson.parity === 'every' || lesson.parity === half)
    if (filtered.length > 0) cells.set(key, filtered)
  }
  const ids = new Set<number>()
  for (const lessons of cells.values()) {
    for (const lesson of lessons) ids.add(lesson.id)
  }
  return {
    ...week,
    cells,
    lessons: week.lessons.filter((lesson) => ids.has(lesson.id)),
    violations: week.violations.filter((violation) =>
      violation.lesson_ids.some((id) => ids.has(id)),
    ),
  }
}

function HalfSection({
  title,
  week,
  violated,
  variant,
  compact,
  highlightFree,
  highlightCommonFree,
  dense,
  layout,
}: MultiGridTableProps & { title: string }) {
  return (
    <section>
      <h3 className="mb-1.5 inline-block rounded bg-slate-200 px-2 py-0.5 text-xs font-semibold uppercase tracking-wide text-slate-700">
        {title}
      </h3>
      <MultiGridTable
        week={week}
        violated={violated}
        variant={variant}
        compact={compact}
        highlightFree={highlightFree}
        highlightCommonFree={highlightCommonFree}
        dense={dense}
        layout={layout}
        showWeek
      />
    </section>
  )
}

export function MultiGrid({
  week,
  violated,
  variant,
  compact = false,
  highlightFree = false,
  highlightCommonFree = false,
  dense = false,
  layout = 'horizontal',
  tab,
}: Props) {
  if (tab === 'collapse') {
    return (
      <div className="space-y-4">
        <HalfSection
          title="Над чертой"
          week={filterMultiWeek(week, 'odd')}
          violated={violated}
          variant={variant}
          compact={compact}
          highlightFree={highlightFree}
          highlightCommonFree={highlightCommonFree}
          dense={dense}
          layout={layout}
        />
        <HalfSection
          title="Под чертой"
          week={filterMultiWeek(week, 'even')}
          violated={violated}
          variant={variant}
          compact={compact}
          highlightFree={highlightFree}
          highlightCommonFree={highlightCommonFree}
          dense={dense}
          layout={layout}
        />
      </div>
    )
  }

  return (
    <MultiGridTable
      week={week}
      violated={violated}
      variant={variant}
      compact={compact}
      highlightFree={highlightFree}
      highlightCommonFree={highlightCommonFree}
      dense={dense}
      layout={layout}
    />
  )
}
