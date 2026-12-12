import { useMemo, useState } from 'react'
import type { Day, Lesson } from '@/entities/review-report'
import { pluralPairs } from '../model/labels.ts'
import type { HalfWeek } from '../model/parity.ts'
import { findGaps, type EntityWeek } from '../model/schedule.ts'
import type { ScheduleOrientation } from '../model/viewPreferences.ts'
import { alternatingCards } from '@/shared/ui/lesson-card/alternating'
import { LessonCard, type LessonCardVariant } from './LessonCard.tsx'
import { ScheduleGridDesktop } from './ScheduleGridDesktop.tsx'
import { ScheduleGridMobile } from './ScheduleGridMobile.tsx'

export interface GridProps {
  week: EntityWeek
  violated: Set<number>
  variant: LessonCardVariant
  highlightFree?: Set<string>
  dense: boolean
  highlightedIds?: Set<number>
  layout: ScheduleOrientation
  half?: HalfWeek
  showGaps: boolean
  showWeek?: boolean
}

function shouldHighlight(
  cell: Lesson[],
  day: Day,
  period: number,
  highlightFree?: Set<string>,
  half?: HalfWeek,
): boolean {
  if (cell.length > 0 || !highlightFree) return false
  if (half) return highlightFree.has(`${day}-${period}-${half}`)
  return highlightFree.has(`${day}-${period}-odd`) || highlightFree.has(`${day}-${period}-even`)
}

function gapMapOf(week: EntityWeek): Map<string, { length: number; isStart: boolean }> {
  const map = new Map<string, { length: number; isStart: boolean }>()
  for (const gap of findGaps(week)) {
    for (let period = gap.startPeriod; period <= gap.endPeriod; period++) {
      map.set(`${gap.day}-${period}`, {
        length: gap.length,
        isStart: period === gap.startPeriod,
      })
    }
  }
  return map
}

export function GridTable({
  week,
  violated,
  variant,
  highlightFree,
  dense,
  highlightedIds,
  layout,
  half,
  showGaps,
  showWeek,
}: GridProps) {
  const [selectedDay, setSelectedDay] = useState<Day | undefined>(week.days[0])
  const activeDay = selectedDay && week.days.includes(selectedDay) ? selectedDay : week.days[0]
  const gapByCell = useMemo(() => (showGaps ? gapMapOf(week) : null), [week, showGaps])

  if (week.lessons.length === 0) {
    return (
      <p className="rounded border border-slate-200 bg-white p-4 text-sm text-slate-600">
        Занятий нет.
      </p>
    )
  }

  function getCell(day: Day, period: number) {
    const key = `${day}-${period}`
    const cell = week.grid.get(key) ?? []
    return {
      cell,
      gap: gapByCell?.get(key),
      free: shouldHighlight(cell, day, period, highlightFree, half),
    }
  }

  const cellContent = (day: Day, period: number) => {
    const { cell, gap } = getCell(day, period)
    return (
      <>
        {alternatingCards(cell.filter((lesson) => lesson.period === period)).map((rows) => (
          <LessonCard
            key={rows[0]!.id}
            lesson={rows[0]!}
            rows={rows}
            violated={rows.some((lesson) => violated.has(lesson.id))}
            variant={variant}
            group={week.group}
            emphasizeSubgroups={week.emphasizeSubgroups}
            showWeek={showWeek}
            dense={dense}
            highlighted={rows.some((lesson) => highlightedIds?.has(lesson.id))}
          />
        ))}
        {cell.some((lesson) => lesson.period < period) && (
          <span className="slot-lesson-meta">Продолжение блока</span>
        )}
        {gap?.isStart && (
          <span className="gap-badge">
            {gap.length} {pluralPairs(gap.length)}
          </span>
        )}
      </>
    )
  }

  const cellClass = (day: Day, period: number) => {
    const { cell, free, gap } = getCell(day, period)
    let className = 'schedule-cell align-top border border-slate-200 p-1 '
    if (cell.length === 0) className += ' schedule-cell-empty'
    if (free) className += ' cell-free'
    if (gap) {
      className +=
        gap.length >= 3 ? ' gap-cell-lg' : gap.length === 2 ? ' gap-cell-md' : ' gap-cell-sm'
    }
    return className
  }

  return (
    <div className={`schedule-responsive layout-${layout} density-${dense ? 'compact' : 'wide'}`}>
      <ScheduleGridDesktop
        week={week}
        cellClass={cellClass}
        cellContent={cellContent}
        layout={layout}
        dense={dense}
      />
      <ScheduleGridMobile
        week={week}
        activeDay={activeDay}
        onSelectDay={setSelectedDay}
        getCell={getCell}
        cellContent={cellContent}
      />
    </div>
  )
}
