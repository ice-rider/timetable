import type { Lesson, ReviewReport } from '@/entities/review-report'
import {
  DAYS,
  DAY_NAMES,
  PLACE_NAMES,
  TYPE_NAMES,
  involves,
  refText,
  type EntityKind,
  type Week,
} from '../model/reportGrid.ts'

export function ReportGrid(props: {
  report: ReviewReport
  kind: EntityKind
  name: string
  week: Week
  conflicted: Map<number, string[]>
  selected: number | null
}) {
  const { report, kind, name, week, conflicted, selected } = props
  const lessons = report.lessons.filter(
    (l) => involves(l, kind, name) && (l.parity === 'every' || l.parity === week),
  )
  const days = DAYS.filter((d) => d !== 'sat' || lessons.some((l) => l.day === 'sat'))
  const cell = (day: string, period: number) =>
    lessons.filter((l) => l.day === day && l.period === period)

  return (
    <div className="grid-wrap">
      <table className="grid">
        <thead>
          <tr>
            <th />
            {days.map((d) => (
              <th key={d}>{DAY_NAMES[d]}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {report.periods.map((p) => (
            <tr key={p.n}>
              <th>
                {p.n}
                <div className="small muted">
                  {p.start}–{p.end}
                </div>
              </th>
              {days.map((d) => (
                <td key={d}>
                  {cell(d, p.n).map((l) => (
                    <LessonCard
                      key={l.id}
                      lesson={l}
                      kind={kind}
                      problems={conflicted.get(l.id)}
                      selected={selected === l.id}
                    />
                  ))}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function LessonCard(props: {
  lesson: Lesson
  kind: EntityKind
  problems?: string[]
  selected: boolean
}) {
  const { lesson: l, kind, problems, selected } = props
  const cls = ['lesson', `t-${l.lesson_type}`]
  if (problems) cls.push('conflict')
  if (selected) cls.push('selected')
  const subgroups = l.audience.filter((m) => m.subgroup !== null).map((m) => m.subgroup)
  const where = l.room ?? PLACE_NAMES[l.place ?? ''] ?? l.place ?? ''
  const tooltip = [refText(l.refs[0]), ...(problems ?? []), l.note ?? ''].filter(Boolean).join('\n')
  return (
    <div className={cls.join(' ')} title={tooltip}>
      <div className="lesson-head">
        <span className="badge">{TYPE_NAMES[l.lesson_type] ?? l.lesson_type}</span>
        {subgroups.length > 0 && <span className="badge">п/г {subgroups.join(',')}</span>}
        {l.parity === 'every' && <span className="badge ghost">каждую неделю</span>}
      </div>
      <div className="lesson-title">{l.discipline}</div>
      {kind !== 'teacher' && <div className="small">{teacherTeamLabel(l)}</div>}
      {kind !== 'group' && <div className="small">{l.audience.map((m) => m.group).join(', ')}</div>}
      {kind !== 'room' && <div className="small muted">{where}</div>}
    </div>
  )
}

function teacherTeamLabel(lesson: Lesson): string {
  if (lesson.teachers.length === 0) return '—'
  const names = lesson.teachers.join(', ')
  return lesson.lesson_type === 'lab' && lesson.teachers.length > 1
    ? `${names} (все резервируют пару)`
    : names
}
