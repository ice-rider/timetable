import { useMemo } from 'react'
import type { Day, Lesson } from '@/entities/review-report'
import { dayLong } from '../model/labels.ts'
import { cellOf, type MultiWeek } from '../model/schedule.ts'
import type { ScheduleOrientation } from '../model/viewPreferences.ts'
import { alternatingCards } from '@/shared/ui/lesson-card/alternating'
import { LessonCard, type LessonCardVariant } from './LessonCard.tsx'

export interface MultiGridTableProps {
  week: MultiWeek
  violated: Set<number>
  variant: LessonCardVariant
  compact: boolean
  highlightFree: boolean
  highlightCommonFree: boolean
  dense: boolean
  layout: ScheduleOrientation
  showWeek?: boolean
}

function computeGaps(cells: Lesson[][]): boolean[] {
  const busy = cells.map((cell) => cell.length > 0)
  return busy.map((isBusy, index) => {
    if (isBusy) return false
    const hasLessonBefore = busy.slice(0, index).some(Boolean)
    const hasLessonAfter = busy.slice(index + 1).some(Boolean)
    return hasLessonBefore && hasLessonAfter
  })
}

export function MultiGridTable({
  week,
  violated,
  variant,
  compact,
  highlightFree,
  highlightCommonFree,
  dense,
  layout,
  showWeek,
}: MultiGridTableProps) {
  const gaps = useMemo(() => {
    const result = new Map<string, boolean[]>()
    week.entities.forEach((_, entityIndex) => {
      for (const day of week.days) {
        const cells = week.periods.map((period) => cellOf(week, entityIndex, day, period.n))
        result.set(`${entityIndex}|${day}`, computeGaps(cells))
      }
    })
    return result
  }, [week])

  if (week.entities.length === 0) {
    return (
      <p className="rounded border border-slate-200 bg-white p-6 text-slate-600">
        Выберите хотя бы одну сущность.
      </p>
    )
  }

  const commonFree = (day: Day, period: number): boolean =>
    week.entities.every((_, entityIndex) => cellOf(week, entityIndex, day, period).length === 0)

  if (layout === 'vertical') {
    return (
      <div className={`schedule-responsive layout-vertical density-${dense ? 'compact' : 'wide'}`}>
        <div className="multi-grid-vertical schedule-table-wrap overflow-auto rounded border border-slate-200 bg-white">
          <table
            className="schedule-table schedule-table-fixed w-full border-collapse text-sm"
            style={{ minWidth: 124 + week.periods.length * (dense ? 106 : 132) }}
          >
            <colgroup>
              <col className="schedule-axis-col schedule-axis-col-wide" />
              <col span={week.periods.length} />
            </colgroup>
            <thead>
              <tr>
                <th className="schedule-corner sticky left-0 top-0 z-30 border border-slate-200 bg-slate-100 p-2 text-left text-xs font-medium text-slate-600">
                  День
                </th>
                {week.periods.map((period) => (
                  <th
                    key={period.n}
                    className="schedule-period-column sticky top-0 z-20 border border-slate-200 bg-slate-100 p-2 text-center font-medium"
                  >
                    <span className="schedule-period-number">{period.n}</span>
                    {period.start && (
                      <span className="schedule-period-time">
                        {period.start}
                        {period.end ? `–${period.end}` : ''}
                      </span>
                    )}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {week.days.map((day) => (
                <tr key={day}>
                  <th className="schedule-vertical-day sticky left-0 z-10 border border-slate-200 bg-slate-50 p-2 text-left text-xs">
                    {dayLong[day]}
                  </th>
                  {week.periods.map((period, periodIndex) => {
                    const cells = week.entities.map((_, entityIndex) =>
                      cellOf(week, entityIndex, day, period.n),
                    )
                    const allFree = cells.every((cell) => cell.length === 0)
                    const hasGap = cells.some(
                      (_, entityIndex) => gaps.get(`${entityIndex}|${day}`)?.[periodIndex] ?? false,
                    )
                    let cellClass = 'multi-grid-vertical-cell align-top border border-slate-200 p-1'
                    if (allFree && highlightFree) cellClass += ' schedule-cell-empty'
                    if (allFree && highlightCommonFree) cellClass += ' cell-free'
                    if (allFree && highlightCommonFree) cellClass += ' is-common-free'
                    else if (hasGap) cellClass += ' is-gap'

                    return (
                      <td key={period.n} className={cellClass}>
                        {week.entities.map((entity, entityIndex) => {
                          const lessons = cells[entityIndex]!
                          if (lessons.length === 0) return null

                          return (
                            <div
                              className="multi-grid-vertical-entity"
                              key={`${entity}-${entityIndex}`}
                            >
                              <span className="multi-grid-vertical-entity-name">{entity}</span>
                              {lessons.some((lesson) => lesson.period < period.n) && (
                                <span className="slot-lesson-meta">Продолжение блока</span>
                              )}
                              {alternatingCards(
                                lessons.filter((lesson) => lesson.period === period.n),
                              ).map((rows) => (
                                <LessonCard
                                  key={rows[0]!.id}
                                  lesson={rows[0]!}
                                  rows={rows}
                                  violated={rows.some((lesson) => violated.has(lesson.id))}
                                  variant={variant}
                                  group={variant === 'group' ? entity : undefined}
                                  showWeek={showWeek}
                                  compact={compact}
                                  dense={dense}
                                />
                              ))}
                            </div>
                          )
                        })}
                      </td>
                    )
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    )
  }

  return (
    <div className={`schedule-responsive layout-${layout} density-${dense ? 'compact' : 'wide'}`}>
      <div className="schedule-table-wrap overflow-auto rounded border border-slate-200 bg-white">
        <table
          className="schedule-table schedule-table-fixed w-full border-collapse text-sm"
          style={{ minWidth: 94 + week.entities.length * (dense ? 120 : 150) }}
        >
          <colgroup>
            <col className="schedule-axis-col" />
            <col span={week.entities.length} />
          </colgroup>
          <thead>
            <tr>
              <th className="sticky left-0 top-0 z-30 w-24 border border-slate-200 bg-slate-100 p-2 text-left text-xs font-medium text-slate-600">
                День / Пара
              </th>
              {week.entities.map((entity, index) => (
                <th
                  key={`${entity}-${index}`}
                  className="sticky top-0 z-20 min-w-[150px] border border-slate-200 bg-slate-100 p-2 text-left text-xs font-semibold"
                  title={entity}
                >
                  {entity}
                </th>
              ))}
            </tr>
          </thead>
          {week.days.map((day) => (
            <tbody key={day} className="day-group">
              <tr>
                <th
                  colSpan={week.entities.length + 1}
                  className="sticky left-0 z-10 border border-slate-300 bg-slate-200 p-1.5 text-left text-xs font-semibold uppercase tracking-wide text-slate-700"
                >
                  {dayLong[day]}
                </th>
              </tr>
              {week.periods.map((period, periodIndex) => (
                <tr key={period.n}>
                  <th className="sticky left-0 z-10 w-24 border border-slate-200 bg-slate-50 p-1 text-right text-xs">
                    <div className="font-medium">{period.n}</div>
                    {period.start && (
                      <div className="text-[10px] text-slate-500">{period.start}</div>
                    )}
                  </th>
                  {week.entities.map((entity, entityIndex) => {
                    const cell = cellOf(week, entityIndex, day, period.n)
                    const isGap = gaps.get(`${entityIndex}|${day}`)?.[periodIndex] ?? false
                    const free = cell.length === 0
                    const allFree = highlightCommonFree && commonFree(day, period.n)

                    let className = 'align-top border border-slate-200 p-1'
                    if (free && highlightFree) className += ' cell-free'
                    if (isGap) className += ' bg-slate-100'
                    if (allFree) className += ' bg-emerald-200'

                    return (
                      <td key={entityIndex} className={className}>
                        {cell.some((lesson) => lesson.period < period.n) && (
                          <span className="slot-lesson-meta">Продолжение блока</span>
                        )}
                        {alternatingCards(cell.filter((lesson) => lesson.period === period.n)).map(
                          (rows) => (
                            <LessonCard
                              key={rows[0]!.id}
                              lesson={rows[0]!}
                              rows={rows}
                              violated={rows.some((lesson) => violated.has(lesson.id))}
                              variant={variant}
                              group={variant === 'group' ? entity : undefined}
                              showWeek={showWeek}
                              compact={compact}
                              dense={dense}
                            />
                          ),
                        )}
                      </td>
                    )
                  })}
                </tr>
              ))}
            </tbody>
          ))}
        </table>
      </div>
    </div>
  )
}
