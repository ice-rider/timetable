import { useMemo } from 'react'
import type { ReviewReport } from '@/entities/review-report'
import { TYPE_NAMES, refText, type EntityKind, type Week } from '../model/reportGrid.ts'

interface Props {
  lessons: ReviewReport['lessons']
  violations: ReviewReport['violations']
  onShow: (kind: EntityKind, name: string, week: Week, lessonId: number) => void
}

export function ReportViolations({ lessons, violations, onShow }: Props) {
  const byId = useMemo(() => new Map(lessons.map((lesson) => [lesson.id, lesson])), [lessons])
  return (
    <>
      <h2>Накладки ({violations.length})</h2>
      {violations.length === 0 ? (
        <p className="muted">Накладок не найдено.</p>
      ) : (
        <ul className="violations">
          {violations.map((v, i) => {
            const first = byId.get(v.lesson_ids[0] ?? 0)
            return (
              <li key={i}>
                <span className="rule">{v.rule}</span> {v.message}
                <div className="muted small">
                  {v.lesson_ids.map((id) => {
                    const l = byId.get(id)
                    if (!l) return null
                    return (
                      <div key={id}>
                        {l.discipline} ({TYPE_NAMES[l.lesson_type] ?? l.lesson_type}),{' '}
                        {l.audience.map((m) => m.group).join(', ')} — {refText(l.refs[0])}
                      </div>
                    )
                  })}
                </div>
                {first && v.resource && (
                  <button
                    className="link"
                    onClick={() =>
                      onShow(
                        v.resource!.kind,
                        v.resource!.name,
                        first.parity === 'even' ? 'even' : 'odd',
                        first.id,
                      )
                    }
                  >
                    показать в сетке
                  </button>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </>
  )
}
