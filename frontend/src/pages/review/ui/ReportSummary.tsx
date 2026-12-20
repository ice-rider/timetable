import type { ReviewReport } from '@/entities/review-report'

export function ReportSummary({ report }: { report: ReviewReport }) {
  const s = report.stats
  return (
    <div className="stats">
      <Stat label="Занятий" value={s.lessons} />
      <Stat label="Групп" value={s.groups} />
      <Stat label="Преподавателей" value={s.teachers} />
      <Stat label="Аудиторий" value={s.rooms} />
      <Stat label="Накладок" value={s.hard} bad={s.hard > 0} />
      <Stat label="Штраф мягких критериев" value={Math.round(report.soft_total)} />
    </div>
  )
}

function Stat({ label, value, bad }: { label: string; value: number; bad?: boolean }) {
  return (
    <div className={bad ? 'stat bad' : 'stat'}>
      <div className="stat-value">{value}</div>
      <div className="stat-label">{label}</div>
    </div>
  )
}
