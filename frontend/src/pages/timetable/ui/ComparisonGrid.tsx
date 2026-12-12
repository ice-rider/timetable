import { useState } from 'react'
import type { Day, Period } from '@/entities/review-report'
import { dayLong } from '../model/labels.ts'
import { matchesParity, type ParityTab } from '../model/parity.ts'
import type { EntityWeek } from '../model/schedule.ts'
import { alternatingCards } from '@/shared/ui/lesson-card/alternating'
import { LessonCard, type LessonCardVariant } from './LessonCard.tsx'

export interface ComparisonSide {
  name: string
  variant: LessonCardVariant
  week: EntityWeek
}

interface Props {
  days: Day[]
  periods: Period[]
  sides: [ComparisonSide, ComparisonSide]
  violated: Set<number>
  sharedFree: Set<string>
  tab: ParityTab
  dense: boolean
}

export function ComparisonGrid(props: Props) {
  const [selectedDay, setSelectedDay] = useState<Day | undefined>(props.days[0])
  const [wholeWeek, setWholeWeek] = useState(false)
  const day = selectedDay && props.days.includes(selectedDay) ? selectedDay : props.days[0]

  if (!day || props.periods.length === 0) {
    return <p className="comparison-empty">Занятий нет.</p>
  }

  const days = wholeWeek ? props.days : [day]
  const shared = { ...props, days, wholeWeek }
  return (
    <div className="comparison-weeks">
      <div className="comparison-controls no-print">
        <div className="comparison-range" role="group" aria-label="Период сравнения">
          <button type="button" aria-pressed={!wholeWeek} onClick={() => setWholeWeek(false)}>
            По дням
          </button>
          <button type="button" aria-pressed={wholeWeek} onClick={() => setWholeWeek(true)}>
            Вся неделя
          </button>
        </div>
        {!wholeWeek && (
          <div className="comparison-days" role="group" aria-label="День сравнения">
            {props.days.map((option) => (
              <button
                type="button"
                key={option}
                aria-pressed={day === option}
                onClick={() => setSelectedDay(option)}
              >
                {dayLong[option]}
              </button>
            ))}
          </div>
        )}
      </div>
      {props.tab === 'collapse' ? (
        <>
          <ComparisonWeek {...shared} tab="odd" caption="Над чертой" />
          <ComparisonWeek {...shared} tab="even" caption="Под чертой" />
        </>
      ) : (
        <ComparisonWeek {...shared} />
      )}
    </div>
  )
}

function ComparisonWeek({
  days,
  periods,
  sides,
  violated,
  sharedFree,
  tab,
  dense,
  wholeWeek,
  caption,
}: Props & { wholeWeek: boolean; caption?: string }) {
  return (
    <section>
      {caption && <h3 className="schedule-half-label comparison-week-label">{caption}</h3>}
      <div
        className="schedule-table-wrap comparison-scroll"
        role="region"
        aria-label={
          caption ? `Сравнение расписаний — ${caption.toLowerCase()}` : 'Сравнение расписаний'
        }
      >
        <table className="schedule-table schedule-table-fixed comparison-table">
          <colgroup>
            <col className="schedule-axis-col" />
            <col span={2} />
          </colgroup>
          <thead>
            <tr>
              <th scope="col" className="schedule-axis">
                Пара
              </th>
              {sides.map(({ name }, index) => (
                <th scope="col" key={index}>
                  <span className="comparison-column-label">
                    {index === 0 ? 'Слева' : 'Справа'}
                  </span>{' '}
                  {name}
                </th>
              ))}
            </tr>
          </thead>
          {days.map((day) => (
            <tbody key={day}>
              {wholeWeek && (
                <tr>
                  <th scope="rowgroup" colSpan={3} className="comparison-day-heading">
                    {dayLong[day]}
                  </th>
                </tr>
              )}
              {periods.map((period) => {
                const key = `${day}-${period.n}`
                const lessons = sides.map((side) =>
                  (side.week.grid.get(key) ?? []).filter((lesson) => matchesParity(lesson, tab)),
                )
                const free =
                  tab === 'combine'
                    ? sharedFree.has(`${key}-odd`) || sharedFree.has(`${key}-even`)
                    : sharedFree.has(`${key}-${tab}`)

                return (
                  <tr key={period.n}>
                    <th scope="row" className="schedule-axis">
                      <span className="schedule-period-number">{period.n}</span>{' '}
                      {period.start && (
                        <span className="schedule-period-time">
                          {period.start}
                          {period.end && `–${period.end}`}
                        </span>
                      )}
                    </th>
                    {free && lessons.every((cell) => cell.length === 0) ? (
                      <td colSpan={2} className="comparison-common-free">
                        Общее окно
                      </td>
                    ) : (
                      sides.map((side, index) => (
                        <td key={index} className="comparison-side">
                          {lessons[index]?.some((lesson) => lesson.period < period.n) && (
                            <span className="slot-lesson-meta">Продолжение блока</span>
                          )}
                          {lessons[index]?.length ? (
                            alternatingCards(
                              lessons[index].filter((lesson) => lesson.period === period.n),
                            ).map((rows) => (
                              <LessonCard
                                key={rows[0]!.id}
                                lesson={rows[0]!}
                                rows={rows}
                                variant={side.variant}
                                group={side.week.group}
                                showWeek={Boolean(caption)}
                                violated={rows.some((lesson) => violated.has(lesson.id))}
                                dense={dense}
                              />
                            ))
                          ) : (
                            <span className="comparison-empty-slot" aria-label="Нет занятий">
                              —
                            </span>
                          )}
                        </td>
                      ))
                    )}
                  </tr>
                )
              })}
            </tbody>
          ))}
        </table>
      </div>
    </section>
  )
}
