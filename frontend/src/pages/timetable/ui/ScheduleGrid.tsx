import { useMemo } from 'react'
import type { Day, Lesson } from '@/entities/review-report'
import type { HalfWeek, ParityTab } from '../model/parity'
import { dayShort, pluralPairs } from '../model/labels'
import { findGaps, type EntityWeek } from '../model/schedule'
import type { ScheduleOrientation } from '../model/viewPreferences'
import type { LessonCardVariant } from './LessonCard.tsx'
import { GridTable, type GridProps } from './ScheduleGridTable.tsx'

interface Props {
  week: EntityWeek
  violated: Set<number>
  variant?: LessonCardVariant
  tab: ParityTab
  highlightFree?: Set<string>
  showGaps?: boolean
  dense?: boolean
  highlightedIds?: Set<number>
  layout?: ScheduleOrientation
}

function splitWeek(week: EntityWeek, half: HalfWeek): EntityWeek {
  const lessons = week.lessons.filter(
    (lesson) => lesson.parity === 'every' || lesson.parity === half,
  )
  const grid = new Map<string, Lesson[]>()
  for (const lesson of lessons) {
    const key = `${lesson.day}-${lesson.period}`
    const cell = grid.get(key)
    if (cell) cell.push(lesson)
    else grid.set(key, [lesson])
  }
  return { ...week, lessons, grid }
}

function GapSummary({ week }: { week: EntityWeek }) {
  const gaps = useMemo(() => findGaps(week), [week])
  if (gaps.length === 0) return null

  const max = Math.max(...gaps.map((gap) => gap.length))
  const byDay = new Map<Day, number[]>()
  for (const gap of gaps) {
    const lengths = byDay.get(gap.day) ?? []
    lengths.push(gap.length)
    byDay.set(gap.day, lengths)
  }

  return (
    <div className="mb-2 flex flex-wrap items-center gap-2 rounded border border-amber-200 bg-amber-50 px-3 py-1.5 text-sm">
      <span className="font-medium text-amber-900">Окна:</span>
      <span className="text-amber-900">
        {gaps.length} · самое длинное — {max} {pluralPairs(max)}
      </span>
      {[...byDay.entries()].map(([day, lengths]) => (
        <span
          key={day}
          className="rounded bg-white px-1.5 py-0.5 text-xs text-amber-900 ring-1 ring-amber-200"
        >
          {dayShort[day]}: {lengths.join(', ')}
        </span>
      ))}
    </div>
  )
}

function HalfBlock({
  title,
  week,
  violated,
  variant,
  highlightFree,
  dense,
  highlightedIds,
  layout,
  half,
  showGaps,
}: GridProps & { title: string }) {
  return (
    <section>
      <h3 className="schedule-half-label mb-1.5 inline-block rounded bg-slate-200 px-2 py-0.5 text-xs font-semibold uppercase tracking-wide text-slate-700">
        {title}
      </h3>
      {showGaps && <GapSummary week={week} />}
      <GridTable
        week={week}
        violated={violated}
        variant={variant}
        highlightFree={highlightFree}
        dense={dense}
        highlightedIds={highlightedIds}
        layout={layout}
        half={half}
        showGaps={showGaps}
        showWeek
      />
    </section>
  )
}

export function ScheduleGrid({
  week,
  violated,
  variant = 'teacher',
  tab,
  highlightFree,
  showGaps = variant === 'group',
  dense = false,
  highlightedIds,
  layout = 'horizontal',
}: Props) {
  if (tab === 'collapse') {
    return (
      <div className="space-y-4">
        <HalfBlock
          title="Над чертой"
          week={splitWeek(week, 'odd')}
          violated={violated}
          variant={variant}
          highlightFree={highlightFree}
          dense={dense}
          highlightedIds={highlightedIds}
          layout={layout}
          half="odd"
          showGaps={showGaps}
        />
        <HalfBlock
          title="Под чертой"
          week={splitWeek(week, 'even')}
          violated={violated}
          variant={variant}
          highlightFree={highlightFree}
          dense={dense}
          highlightedIds={highlightedIds}
          layout={layout}
          half="even"
          showGaps={showGaps}
        />
      </div>
    )
  }

  if (tab === 'combine') {
    return (
      <div>
        {showGaps && (
          <p className="mb-2 rounded border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs text-slate-600">
            Окна считаются отдельно для каждой недели — переключитесь в «Раздельно», «Над чертой»
            или «Под чертой», чтобы их увидеть.
          </p>
        )}
        <GridTable
          week={week}
          violated={violated}
          variant={variant}
          highlightFree={highlightFree}
          dense={dense}
          highlightedIds={highlightedIds}
          layout={layout}
          showGaps={false}
        />
      </div>
    )
  }

  const half: HalfWeek | undefined = tab === 'odd' ? 'odd' : tab === 'even' ? 'even' : undefined

  return (
    <div>
      {showGaps && <GapSummary week={week} />}
      <GridTable
        week={week}
        violated={violated}
        variant={variant}
        highlightFree={highlightFree}
        dense={dense}
        highlightedIds={highlightedIds}
        layout={layout}
        half={half}
        showGaps={showGaps}
      />
    </div>
  )
}
