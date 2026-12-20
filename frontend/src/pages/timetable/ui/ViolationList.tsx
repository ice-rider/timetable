import { useMemo } from 'react'
import { groupViolations } from '../model/scheduleIssues.ts'
import type { MergedModel } from '../model/types.ts'
import { ViolationItem } from './ViolationItem.tsx'

interface Props {
  model: MergedModel
  onOpenTeacher: (name: string) => void
  onOpenGroup: (name: string) => void
  onOpenRoom: (key: string) => void
}

export function ViolationList({ model, onOpenTeacher, onOpenGroup, onOpenRoom }: Props) {
  const byId = useMemo(
    () => new Map(model.lessons.map((lesson) => [lesson.id, lesson])),
    [model.lessons],
  )
  const groupedViolations = useMemo(() => groupViolations(model.violations), [model.violations])

  return groupedViolations.length === 0 ? (
    <p className="rounded border border-green-200 bg-green-50 p-4 text-sm text-green-800">
      Накладок нет.
    </p>
  ) : (
    <div className="space-y-4">
      {groupedViolations.map((group) => (
        <section className="violation-group" key={group.rule + group.title}>
          <h3 className="mb-1.5 flex items-baseline gap-2 text-sm font-semibold text-slate-800">
            <span className="rounded bg-slate-200 px-1.5 py-0.5 text-xs font-bold">
              {group.rule}
            </span>
            {group.title}
            <span className="text-xs text-slate-500">({group.items.length})</span>
          </h3>
          <ul className="violation-list rounded border border-slate-200 bg-white">
            {group.items.map((violation, index) => (
              <ViolationItem
                key={`${violation.rule}-${violation.lesson_ids.join('-')}-${index}`}
                violation={violation}
                byId={byId}
                onOpenTeacher={onOpenTeacher}
                onOpenGroup={onOpenGroup}
                onOpenRoom={onOpenRoom}
              />
            ))}
          </ul>
        </section>
      ))}
    </div>
  )
}
