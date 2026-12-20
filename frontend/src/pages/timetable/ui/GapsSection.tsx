import { useMemo, useState } from 'react'
import { dayLong, parityLabel, pluralPairs } from '../model/labels.ts'
import { collectGaps, type GapKind } from '../model/scheduleIssues.ts'
import type { MergedModel } from '../model/types.ts'

interface GapsSectionProps {
  model: MergedModel
  kind: GapKind
  onOpen: (name: string) => void
}

export function GapsSection({ model, kind, onOpen }: GapsSectionProps) {
  const [showAll, setShowAll] = useState(false)

  const entities = useMemo(() => collectGaps(model, kind), [model, kind])

  if (entities.length === 0) {
    return (
      <p className="rounded border border-slate-200 bg-white p-4 text-sm text-slate-600">
        Окон не найдено.
      </p>
    )
  }

  const visible = showAll ? entities : entities.slice(0, 15)

  return (
    <div className="space-y-2">
      {visible.map((entity) => (
        <div key={entity.name} className="rounded border border-slate-200 bg-white">
          <div className="flex flex-wrap items-baseline gap-2 border-b border-slate-100 px-3 py-2">
            <button
              type="button"
              onClick={() => onOpen(entity.openName)}
              className="text-sm font-medium text-blue-600 hover:underline"
            >
              {entity.name}
            </button>
            <span className="text-xs text-slate-500">
              {entity.gaps.length} окон · суммарно {entity.totalLength}{' '}
              {pluralPairs(entity.totalLength)} · макс {entity.maxLength}{' '}
              {pluralPairs(entity.maxLength)}
            </span>
          </div>
          <ul className="grid gap-1 px-3 py-2 text-xs text-slate-700 md:grid-cols-2 lg:grid-cols-3">
            {entity.gaps.map((gap, index) => (
              <li
                key={`${gap.day}-${gap.startPeriod}-${gap.parity}-${index}`}
                className="rounded bg-amber-50 px-1.5 py-0.5 ring-1 ring-amber-200"
              >
                {dayLong[gap.day]}, {gap.startPeriod}
                {gap.endPeriod !== gap.startPeriod ? `–${gap.endPeriod}` : ''} пара ·{' '}
                <b>
                  {gap.length} {pluralPairs(gap.length)}
                </b>{' '}
                ·{' '}
                {gap.teachingWeek !== undefined
                  ? `учебная неделя ${gap.teachingWeek}`
                  : parityLabel(gap.parity)}
              </li>
            ))}
          </ul>
        </div>
      ))}
      {entities.length > 15 && (
        <button
          type="button"
          onClick={() => setShowAll((show) => !show)}
          className="rounded border border-slate-300 bg-white px-3 py-1 text-sm hover:bg-slate-50"
        >
          {showAll ? 'Свернуть' : `Показать все (${entities.length})`}
        </button>
      )}
    </div>
  )
}
