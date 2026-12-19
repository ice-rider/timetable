import { projectHours, type LessonKind, type PortableDataset } from '@/entities/dataset'

export function CurriculumList({
  dataset,
  onRemove,
}: {
  dataset: PortableDataset
  onRemove: (index: number) => void
}) {
  return (
    <div className="dataset-load-list">
      <div className="load-list-heading">
        <div>
          <span className="eyebrow">ВВЕДЁННАЯ НАГРУЗКА</span>
          <strong>{dataset.curriculum_items.length} строк</strong>
        </div>
      </div>
      <div className="load-list-scroll">
        {dataset.curriculum_items.map((entry, index) => {
          const subject =
            dataset.disciplines.find((value) => value.key === entry.discipline)?.name ??
            entry.discipline
          const instructor =
            dataset.teachers.find((value) => value.key === entry.teacher)?.full_name ??
            entry.teacher
          const audience = entry.audience.map((member) => member.group).join(', ')
          const projected = projectHours(entry.semester_hours, dataset.semester_weeks)
          return (
            <div className="load-row" key={`${entry.discipline}-${entry.kind}-${index}`}>
              <div className="load-subject">
                <strong>{subject}</strong>
                <span>
                  {audience} · {instructor}
                  {entry.draft_reserve_occurrences
                    ? ` · резерв для черновика: ${entry.draft_reserve_occurrences}`
                    : ''}
                </span>
              </div>
              <span className={`kind-pill kind-${entry.kind}`}>{kindLabel(entry.kind)}</span>
              <strong className="load-hours">{entry.semester_hours} ч.</strong>
              <span className="load-frequency">
                {projected.weeklyCount
                  ? `${projected.weeklyCount} / нед.`
                  : `${projected.biweeklyCount} через неделю`}
              </span>
              <button
                className="remove-load"
                aria-label={`Удалить нагрузку ${subject}`}
                onClick={() => onRemove(index)}
              >
                ×
              </button>
            </div>
          )
        })}
      </div>
    </div>
  )
}

function kindLabel(kind: LessonKind): string {
  switch (kind) {
    case 'lecture':
      return 'Лекции'
    case 'seminar':
      return 'Практика'
    case 'lab':
      return 'Лабораторные'
  }
}
