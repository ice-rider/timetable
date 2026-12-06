import type { ReactNode } from 'react'
import type { Day, Lesson } from '@/entities/review-report'
import { dayLong, dayShort } from '../model/labels.ts'
import type { EntityWeek } from '../model/schedule.ts'

interface Props {
  week: EntityWeek
  activeDay: Day | undefined
  onSelectDay: (day: Day) => void
  getCell: (
    day: Day,
    period: number,
  ) => { cell: Lesson[]; gap?: { length: number; isStart: boolean }; free: boolean }
  cellContent: (day: Day, period: number) => ReactNode
}

export function ScheduleGridMobile({ week, activeDay, onSelectDay, getCell, cellContent }: Props) {
  return (
    <>
      <div className="schedule-mobile-agenda">
        {week.days.map((day) => (
          <section className="schedule-day-card" key={day}>
            <header className="schedule-day-card-header">
              <span>{dayLong[day]}</span>
              <span className="schedule-day-card-caption">{dayShort[day]}</span>
            </header>
            <div className="schedule-pair-list">
              {week.periods.map((period) => {
                const { cell, gap, free } = getCell(day, period.n)
                const rowClass = [
                  'schedule-pair-row',
                  cell.length === 0 ? 'is-empty' : '',
                  free ? 'is-common-free' : '',
                  gap ? 'is-gap' : '',
                ]
                  .filter(Boolean)
                  .join(' ')
                return (
                  <div className={rowClass} key={period.n}>
                    <div className="schedule-pair-side">
                      <span className="schedule-pair-number">{period.n}</span>
                      {period.start && (
                        <span className="schedule-pair-time">
                          {period.start}
                          {period.end ? `–${period.end}` : ''}
                        </span>
                      )}
                    </div>
                    <div className="schedule-pair-content">{cellContent(day, period.n)}</div>
                  </div>
                )
              })}
            </div>
          </section>
        ))}
      </div>

      <div className="schedule-mobile-horizontal">
        <div className="schedule-day-strip" role="group" aria-label="День недели">
          {week.days.map((day) => (
            <button
              key={day}
              type="button"
              onClick={() => onSelectDay(day)}
              aria-pressed={activeDay === day}
              aria-label={dayLong[day]}
              className="schedule-day-pill"
            >
              <span>{dayShort[day]}</span>
            </button>
          ))}
        </div>
        {activeDay && (
          <>
            <div className="schedule-day-context">{dayLong[activeDay]}</div>
            <div className="schedule-mobile-pair-list">
              {week.periods.map((period) => {
                const { cell, gap } = getCell(activeDay, period.n)
                return (
                  <article
                    className={`schedule-mobile-pair-card ${cell.length === 0 ? 'is-empty' : ''} ${
                      gap ? 'is-gap' : ''
                    }`}
                    key={period.n}
                  >
                    <header className="schedule-mobile-pair-header">
                      <span className="schedule-mobile-pair-number">{period.n}</span>
                      {period.start && (
                        <span className="schedule-mobile-pair-time">
                          {period.start}
                          {period.end ? ` – ${period.end}` : ''}
                        </span>
                      )}
                    </header>
                    <div className="schedule-mobile-pair-content">
                      {cellContent(activeDay, period.n)}
                    </div>
                  </article>
                )
              })}
            </div>
          </>
        )}
      </div>
    </>
  )
}
