import type { ReviewReport } from '@/entities/review-report'
import { refText } from '../model/reportGrid.ts'

export function SoftCriteria({ criteria }: { criteria: ReviewReport['soft'] }) {
  return (
    <>
      <h2>Мягкие критерии</h2>
      <table className="table">
        <thead>
          <tr>
            <th>Критерий</th>
            <th>Значение</th>
            <th>Вес</th>
            <th>Штраф</th>
          </tr>
        </thead>
        <tbody>
          {criteria.map((c) => (
            <tr key={c.key} className={c.available ? '' : 'muted'}>
              <td>{c.title}</td>
              <td>{c.available ? c.value : 'нет данных'}</td>
              <td>{c.weight}</td>
              <td>{c.available ? c.weighted : '—'}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </>
  )
}

export function ReportNotes({ report }: { report: ReviewReport }) {
  return (
    <>
      {report.issues.length > 0 && (
        <>
          <h2>Качество данных ({report.issues.length})</h2>
          <ul>
            {report.issues.map((is, i) => (
              <li key={i}>
                <code>{is.code}</code> {is.message}
                {is.ref && <span className="muted"> — {refText(is.ref)}</span>}
              </li>
            ))}
          </ul>
        </>
      )}

      <h2>Ограничения проверки</h2>
      <ul className="muted">
        {report.notes.map((n, i) => (
          <li key={i}>{n}</li>
        ))}
      </ul>
    </>
  )
}
