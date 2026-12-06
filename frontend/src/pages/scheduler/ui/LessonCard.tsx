import type { Schedule } from '@/entities/schedule'

export function LessonCard({ lesson }: { lesson: Schedule['lessons'][number] }) {
  return (
    <article className={`timetable-lesson type-${lesson.kind}`}>
      <div className="lesson-card-title">{lesson.discipline}</div>
      <div>{lesson.audience.join(', ')}</div>
      <div className="lesson-card-meta">
        {lesson.teacher}
        {lesson.room ? ` · ${lesson.room}` : ''}
      </div>
      <span className="lesson-parity">
        {lesson.parity === 'every'
          ? 'каждую неделю'
          : lesson.parity === 'odd'
            ? 'числитель'
            : 'знаменатель'}
      </span>
    </article>
  )
}
