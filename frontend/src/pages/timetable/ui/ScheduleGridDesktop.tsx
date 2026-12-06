import type { ReactNode } from 'react'
import type { Day } from '@/entities/review-report'
import { dayLong } from '../model/labels.ts'
import type { EntityWeek } from '../model/schedule.ts'
import type { ScheduleOrientation } from '../model/viewPreferences.ts'

interface Props {
  week: EntityWeek
  layout: ScheduleOrientation
  dense: boolean
  cellClass: (day: Day, period: number) => string
  cellContent: (day: Day, period: number) => ReactNode
}

export function ScheduleGridDesktop({ week, layout, dense, cellClass, cellContent }: Props) {
  if (layout === 'horizontal') {
    return (
      <div className="schedule-desktop-horizontal schedule-table-wrap overflow-x-auto">
        <table
          className="schedule-table schedule-table-fixed w-full border-collapse text-sm"
          style={{ minWidth: 94 + week.days.length * (dense ? 106 : 132) }}
        >
          <colgroup>
            <col className="schedule-axis-col" />
            <col span={week.days.length} />
          </colgroup>
          <thead>
            <tr>
              <th className="schedule-corner sticky left-0 top-0 z-20 w-20 border border-slate-200 bg-slate-100 p-2 text-left text-xs font-medium text-slate-600">
                Пара
              </th>
              {week.days.map((day) => (
                <th
                  key={day}
                  className="schedule-day-head sticky top-0 z-10 border border-slate-200 bg-slate-100 p-2 text-center font-medium"
                >
                  {dayLong[day]}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {week.periods.map((period) => (
              <tr key={period.n}>
                <th className="schedule-period-head sticky left-0 z-10 border border-slate-200 bg-slate-50 p-1 text-right text-xs">
                  <span className="schedule-period-number">{period.n}</span>
                  {period.start && (
                    <span className="schedule-period-time">
                      {period.start}
                      {period.end ? `–${period.end}` : ''}
                    </span>
                  )}
                </th>
                {week.days.map((day) => (
                  <td key={day} className={cellClass(day, period.n)}>
                    {cellContent(day, period.n)}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    )
  }

  return (
    <div className="schedule-desktop-vertical schedule-table-wrap overflow-x-auto">
      <table
        className="schedule-table schedule-table-fixed schedule-table-vertical w-full border-collapse text-sm"
        style={{ minWidth: 124 + week.periods.length * (dense ? 106 : 132) }}
      >
        <colgroup>
          <col className="schedule-axis-col schedule-axis-col-wide" />
          <col span={week.periods.length} />
        </colgroup>
        <thead>
          <tr>
            <th className="schedule-corner sticky left-0 top-0 z-20 border border-slate-200 bg-slate-100 p-2 text-left text-xs font-medium text-slate-600">
              День
            </th>
            {week.periods.map((period) => (
              <th
                key={period.n}
                className="schedule-period-column sticky top-0 z-10 border border-slate-200 bg-slate-100 p-2 text-center font-medium"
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
              {week.periods.map((period) => (
                <td key={period.n} className={cellClass(day, period.n)}>
                  {cellContent(day, period.n)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
