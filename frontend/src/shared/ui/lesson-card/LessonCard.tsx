const TYPE_LABELS: Record<string, string> = {
  lecture: 'Лекция',
  practice: 'Практика',
  seminar: 'Семинар',
  lab: 'Лабораторная',
  pe: 'ОФП',
  curator: 'Кураторский час',
  internship: 'Практика',
  credit: 'Зачёт',
  graded_credit: 'Дифф. зачёт',
  exam: 'Экзамен',
  consultation: 'Консультация',
}

interface Props {
  subject: string
  kind: string
  room?: string
  people?: string
  peopleDetails?: string[]
  peopleDetailsLabel?: string
  peopleCaption?: string
  subgroups?: string[]
  subgroupAccent?: 'first' | 'second' | 'mixed'
  parity?: 'every' | 'odd' | 'even'
  note?: string
  periodRange?: string
  calendarRows?: string[]
  alternating?: boolean
  violated?: boolean
  highlighted?: boolean
  dense?: boolean
  compact?: boolean
}

export function LessonCard({
  subject,
  kind,
  room,
  people,
  peopleDetails,
  peopleDetailsLabel,
  peopleCaption,
  subgroups = [],
  subgroupAccent,
  parity,
  note,
  periodRange,
  calendarRows = [],
  alternating,
  violated,
  highlighted,
  dense,
  compact,
}: Props) {
  const type = TYPE_LABELS[kind] ?? 'Занятие'
  const week = parity === 'odd' ? 'Над чертой' : parity === 'even' ? 'Под чертой' : null
  const header = (
    <>
      <span className="slot-lesson-label">
        <span>
          {type}
          {periodRange && ` · ${periodRange}`}
        </span>
        {room && <strong className="slot-lesson-room">{room}</strong>}
      </span>
      <span className="slot-lesson-subject">{subject}</span>
      {(subgroups.length > 0 || week) && (
        <span className="slot-lesson-markers">
          {subgroups.map((subgroup) => (
            <span key={subgroup} className="slot-lesson-subgroup">
              {subgroup}
            </span>
          ))}
          {week && <span className="slot-lesson-week">{week}</span>}
        </span>
      )}
      {alternating && <span className="slot-lesson-meta">Подгруппы чередуются</span>}
      {calendarRows.map((row) => (
        <span key={row} className="slot-lesson-meta">
          {row}
        </span>
      ))}
      {violated && <span className="slot-lesson-conflict">Накладка</span>}
    </>
  )
  const metadata = (
    <div className="slot-lesson-meta">
      {people && <span>{people}</span>}
      {peopleDetails && peopleDetailsLabel && (
        <details>
          <summary>{peopleDetailsLabel}</summary>
          <span>{peopleDetails.join(', ')}</span>
        </details>
      )}
      {peopleCaption && <span>{peopleCaption}</span>}
    </div>
  )
  const className = [
    'slot-lesson',
    dense && 'slot-lesson-dense',
    violated && 'slot-lesson-violated',
    highlighted && 'slot-lesson-highlighted',
  ]
    .filter(Boolean)
    .join(' ')

  if (compact && (people || peopleDetails || peopleCaption || note)) {
    return (
      <details className={className} data-kind={kind} data-subgroup={subgroupAccent}>
        <summary>{header}</summary>
        {metadata}
        {note && <p className="slot-lesson-note">{note}</p>}
      </details>
    )
  }

  return (
    <article className={className} data-kind={kind} data-subgroup={subgroupAccent}>
      {header}
      {metadata}
      {note && (
        <details className="slot-lesson-note">
          <summary>Примечание</summary>
          <p>{note}</p>
        </details>
      )}
    </article>
  )
}
