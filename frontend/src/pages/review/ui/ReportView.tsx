import { useMemo, useState } from 'react'
import type { ReviewReport } from '@/entities/review-report'
import type { EntityKind, Week } from '../model/reportGrid.ts'
import { EntityScores } from './EntityScores.tsx'
import { ReportGrid } from './ReportGrid.tsx'
import { ReportNotes, SoftCriteria } from './ReportQuality.tsx'
import { ReportSummary } from './ReportSummary.tsx'
import { ReportViolations } from './ReportViolations.tsx'
import { RoomAnalytics } from '@/features/room-analytics/RoomAnalytics.tsx'

export function ReportView({ report }: { report: ReviewReport }) {
  const [kind, setKind] = useState<EntityKind>('group')
  const [name, setName] = useState(report.groups[0]?.name ?? '')
  const [week, setWeek] = useState<Week>('odd')
  const [selected, setSelected] = useState<number | null>(null)

  const conflicted = useMemo(() => {
    const m = new Map<number, string[]>()
    for (const v of report.violations)
      for (const id of v.lesson_ids) m.set(id, [...(m.get(id) ?? []), v.message])
    return m
  }, [report])
  const names = useMemo(() => {
    if (kind === 'group') return report.groups.map((g) => g.name)
    if (kind === 'teacher') return report.teachers.map((t) => t.name)
    return report.rooms.map((r) => r.key)
  }, [report, kind])

  const show = (k: EntityKind, n: string, w?: Week, lessonId?: number) => {
    setKind(k)
    setName(n)
    if (w) setWeek(w)
    setSelected(lessonId ?? null)
  }

  return (
    <>
      <ReportSummary report={report} />

      <RoomAnalytics analytics={report.room_analytics} />

      <h2>Сетка</h2>
      <div className="controls">
        <select
          value={kind}
          onChange={(e) => {
            const k = e.target.value as EntityKind
            const first =
              k === 'group'
                ? report.groups[0]?.name
                : k === 'teacher'
                  ? report.teachers[0]?.name
                  : report.rooms[0]?.key
            show(k, first ?? '')
          }}
        >
          <option value="group">Группа</option>
          <option value="teacher">Преподаватель</option>
          <option value="room">Аудитория</option>
        </select>
        <select value={name} onChange={(e) => show(kind, e.target.value)}>
          {names.map((n) => (
            <option key={n} value={n}>
              {n}
            </option>
          ))}
        </select>
        <div className="toggle">
          <button className={week === 'odd' ? 'on' : ''} onClick={() => setWeek('odd')}>
            Над чертой
          </button>
          <button className={week === 'even' ? 'on' : ''} onClick={() => setWeek('even')}>
            Под чертой
          </button>
        </div>
      </div>
      <ReportGrid
        report={report}
        kind={kind}
        name={name}
        week={week}
        conflicted={conflicted}
        selected={selected}
      />

      <ReportViolations lessons={report.lessons} violations={report.violations} onShow={show} />

      <SoftCriteria criteria={report.soft} />

      <div className="two-col">
        <EntityScores title="Группы" rows={report.groups} onPick={(n) => show('group', n)} />
        <EntityScores
          title="Преподаватели"
          rows={report.teachers}
          onPick={(n) => show('teacher', n)}
        />
      </div>

      <ReportNotes report={report} />
    </>
  )
}
