import { useState } from 'react'
import type { EntityScore } from '@/entities/review-report'

export function EntityScores(props: {
  title: string
  rows: EntityScore[]
  onPick: (name: string) => void
}) {
  const [sort, setSort] = useState<keyof EntityScore>('transitions')
  const rows = [...props.rows].sort((a, b) =>
    sort === 'name' ? a.name.localeCompare(b.name) : (b[sort] as number) - (a[sort] as number),
  )
  const head = (key: keyof EntityScore, label: string) => (
    <th className="sortable" onClick={() => setSort(key)}>
      {label}
      {sort === key ? ' ▾' : ''}
    </th>
  )
  return (
    <div>
      <h2>{props.title}</h2>
      <div className="scroll">
        <table className="table">
          <thead>
            <tr>
              {head('name', 'Имя')}
              {head('lessons', 'Пар за 2 нед.')}
              {head('gaps', 'Окна')}
              {head('transitions', 'Переходы')}
              {head('max_per_day', 'Макс. в день')}
              {head('conflicts', 'Накладки')}
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.name}>
                <td>
                  <button className="link" onClick={() => props.onPick(r.name)}>
                    {r.name}
                  </button>
                </td>
                <td>{r.lessons}</td>
                <td>{r.gaps}</td>
                <td>{r.transitions}</td>
                <td>{r.max_per_day}</td>
                <td className={r.conflicts > 0 ? 'error' : ''}>{r.conflicts}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}
