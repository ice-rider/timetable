import { useState } from 'react'

export type ExternalFact = {
  group: string
  label: string
  date?: string
  weekday?: string
  start?: string
  end?: string
  place?: string
  weekly?: boolean
  offGrid?: boolean
  reason?: string
}
const weekdays: Record<string, string> = {
  MO: 'Понедельник',
  TU: 'Вторник',
  WE: 'Среда',
  TH: 'Четверг',
  FR: 'Пятница',
  SA: 'Суббота',
  SU: 'Воскресенье',
}

export function ExternalFacts({
  facts,
  title = 'Внешние занятия и ограничения',
}: {
  facts: ExternalFact[]
  title?: string
}) {
  const [limit, setLimit] = useState(25)
  if (!facts.length) return null
  return (
    <details className="panel">
      <summary>
        {title} ({facts.length})
      </summary>
      <p>Данные из источника. Эти записи не занимают аудитории и не превращаются в пары сетки.</p>
      <ul>
        {facts.slice(0, limit).map((fact, index) => {
          const weekday = fact.weekday ? (weekdays[fact.weekday] ?? fact.weekday) : undefined
          const timing = [
            fact.date,
            weekday,
            fact.start && fact.end ? `${fact.start}–${fact.end}` : undefined,
          ]
            .filter(Boolean)
            .join(' · ')
          return (
            <li key={index}>
              <strong>{fact.label}</strong> · {fact.group}
              {timing && <> · {timing}</>}
              {fact.place && <> · {fact.place} (внешнее место)</>}
              {fact.weekly && <> · еженедельная отметка источника</>}
              {fact.offGrid && <> · время вне сетки пар</>}
              {fact.reason && <> · {fact.reason}</>}
            </li>
          )
        })}
      </ul>
      {facts.length > limit && (
        <button type="button" className="quiet-button" onClick={() => setLimit((n) => n + 25)}>
          Показать ещё ({facts.length - limit})
        </button>
      )}
    </details>
  )
}
