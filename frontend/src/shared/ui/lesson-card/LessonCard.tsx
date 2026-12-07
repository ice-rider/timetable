const TYPE_LABELS: Record<string, string> = {
  lecture: 'Лекция',
  practice: 'Практика',
  seminar: 'Семинар',
  lab: 'Лабораторная',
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
  subgroups?: string[]
  subgroupAccent?: 'first' | 'second' | 'mixed'
  parity?: 'every' | 'odd' | 'even'
  note?: string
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
  subgroups = [],
  subgroupAccent,
  parity,
  note,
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
        <span>{type}</span>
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
      {violated && <span className="slot-lesson-conflict">Накладка</span>}
    </>
  )
  const metadata = <div className="slot-lesson-meta">{people && <span>{people}</span>}</div>
  const className = [
    'slot-lesson',
    dense && 'slot-lesson-dense',
    violated && 'slot-lesson-violated',
    highlighted && 'slot-lesson-highlighted',
  ]
    .filter(Boolean)
    .join(' ')

  if (compact && (people || note)) {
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
