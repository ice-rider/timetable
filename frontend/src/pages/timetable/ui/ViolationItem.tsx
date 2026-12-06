import { useState } from 'react'
import type { Lesson, Violation } from '@/entities/review-report'
import { dayLong, lessonTypeLabel, parityBadge, typeStyle } from '../model/labels.ts'

function ViolationLessonCard({ lesson }: { lesson: Lesson }) {
  const style = typeStyle(lesson.lesson_type)
  const groups = lesson.audience
    .map((audience) =>
      audience.subgroup ? `${audience.group} п/г ${audience.subgroup}` : audience.group,
    )
    .join(', ')
  const location = lesson.room
    ? `ауд. ${lesson.room}`
    : lesson.place === 'online'
      ? 'онлайн'
      : (lesson.place ?? '—')

  return (
    <div
      className={`rounded border-l-4 border-y border-r border-slate-200 p-2 text-xs ${style.border} ${style.bg}`}
    >
      <div className="flex items-baseline justify-between gap-1">
        <span className="text-[10px] font-semibold uppercase tracking-wide text-slate-600">
          {lessonTypeLabel(lesson.lesson_type)}
        </span>
        {lesson.parity !== 'every' && (
          <span className="rounded bg-white/70 px-1 text-[9px] text-slate-700">
            {parityBadge(lesson.parity)} чертой
          </span>
        )}
      </div>
      <div className="mt-0.5 font-medium text-slate-900">{lesson.discipline}</div>
      <dl className="mt-1 space-y-0.5 text-[10px]">
        <div className="flex gap-1">
          <dt className="text-slate-500">Препод.:</dt>
          <dd className="flex-1 text-slate-800">{lesson.teachers.join(', ') || '—'}</dd>
        </div>
        <div className="flex gap-1">
          <dt className="text-slate-500">Группы:</dt>
          <dd className="flex-1 text-slate-800">{groups || '—'}</dd>
        </div>
        <div className="flex gap-1">
          <dt className="text-slate-500">Место:</dt>
          <dd className="flex-1 text-slate-800">{location}</dd>
        </div>
      </dl>
    </div>
  )
}

interface ViolationItemProps {
  violation: Violation
  byId: Map<number, Lesson>
  onOpenTeacher: (name: string) => void
  onOpenGroup: (name: string) => void
  onOpenRoom: (key: string) => void
}

export function ViolationItem({
  violation,
  byId,
  onOpenTeacher,
  onOpenGroup,
  onOpenRoom,
}: ViolationItemProps) {
  const [open, setOpen] = useState(false)
  const lessons = violation.lesson_ids
    .map((id) => byId.get(id))
    .filter((lesson): lesson is Lesson => lesson !== undefined)

  const slot = violation.day
    ? `${dayLong[violation.day]}${violation.period ? `, ${violation.period} пара` : ''}`
    : ''

  function openResource() {
    if (!violation.resource) return
    if (violation.resource.kind === 'teacher') onOpenTeacher(violation.resource.name)
    else if (violation.resource.kind === 'group') onOpenGroup(violation.resource.name)
    else onOpenRoom(violation.resource.name)
  }

  return (
    <li className="violation-item border-b border-slate-100 last:border-b-0">
      <button
        type="button"
        onClick={() => setOpen((value) => !value)}
        className="violation-item-trigger flex w-full items-baseline gap-2 px-3 py-2 text-left text-sm hover:bg-slate-50"
      >
        <span className="w-3 shrink-0 text-slate-400">{open ? '▼' : '▶'}</span>
        {violation.resource && (
          <span className="shrink-0 font-medium text-slate-800">{violation.resource.name}</span>
        )}
        <span className="flex-1 truncate text-slate-600">{violation.message}</span>
        {slot && <span className="ml-auto shrink-0 text-xs text-slate-500">{slot}</span>}
      </button>

      {open && (
        <div className="border-t border-slate-100 bg-slate-50 px-3 py-3">
          <div className="mb-2 flex flex-wrap items-baseline gap-3 text-xs text-slate-600">
            {violation.resource && (
              <span>
                Ресурс:{' '}
                <button
                  type="button"
                  onClick={openResource}
                  className="text-blue-600 hover:underline"
                >
                  {violation.resource.name}
                </button>
              </span>
            )}
            {slot && (
              <span>
                Слот: <b className="text-slate-800">{slot}</b>
              </span>
            )}
            <span>Участников: {lessons.length}</span>
          </div>
          <div className="grid gap-2 md:grid-cols-2 lg:grid-cols-3">
            {lessons.map((lesson) => (
              <ViolationLessonCard key={lesson.id} lesson={lesson} />
            ))}
          </div>
        </div>
      )}
    </li>
  )
}
