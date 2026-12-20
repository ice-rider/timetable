import { useMemo, useState } from 'react'
import { projectHours, type LessonKind, type PortableDataset } from '@/entities/dataset'

const ROWS_PER_PAGE = 24

function folded(text: string) {
  return text.toLocaleLowerCase('ru-RU').replaceAll('ё', 'е')
}

export function CurriculumList({
  dataset,
  onRemove,
}: {
  dataset: PortableDataset
  onRemove: (index: number) => void
}) {
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(1)
  const { curriculum_items: items, disciplines, teachers, semester_weeks: semesterWeeks } = dataset
  const subjectByKey = useMemo(
    () => new Map(disciplines.map((value) => [value.key, value.name])),
    [disciplines],
  )
  const teacherByKey = useMemo(
    () => new Map(teachers.map((value) => [value.key, value.full_name])),
    [teachers],
  )
  const terms = useMemo(() => folded(query).trim().split(/\s+/).filter(Boolean), [query])
  const matching = useMemo(() => {
    if (!terms.length) return undefined
    const result: number[] = []
    items.forEach((entry, index) => {
      const description = folded(
        [
          subjectByKey.get(entry.discipline) ?? entry.discipline,
          teacherByKey.get(entry.teacher) ?? entry.teacher,
          ...entry.audience.map((member) => member.group),
        ].join(' '),
      )
      if (terms.every((term) => description.includes(term))) result.push(index)
    })
    return result
  }, [items, terms, subjectByKey, teacherByKey])
  const count = matching?.length ?? items.length
  const pageCount = Math.max(1, Math.ceil(count / ROWS_PER_PAGE))
  const currentPage = Math.min(page, pageCount)
  const start = (currentPage - 1) * ROWS_PER_PAGE
  const end = Math.min(start + ROWS_PER_PAGE, count)
  const visible = matching
    ? matching.slice(start, end)
    : Array.from({ length: end - start }, (_, i) => start + i)
  const totalText = new Intl.NumberFormat('ru-RU').format(items.length)

  return (
    <section className="dataset-load-list" aria-label="Строки учебной нагрузки">
      <div className="load-list-heading">
        <div>
          <span className="eyebrow">ВВЕДЁННАЯ НАГРУЗКА</span>
          <strong>{totalText} строк</strong>
        </div>
        <label className="load-search">
          Найти строку нагрузки
          <input
            type="search"
            placeholder="Дисциплина, группа или преподаватель"
            value={query}
            onChange={(event) => {
              setQuery(event.target.value)
              setPage(1)
            }}
          />
        </label>
      </div>
      <div className="load-list-scroll">
        {count === 0 && <p className="load-empty">Совпадений нет. Попробуйте сократить запрос.</p>}
        {visible.map((index) => {
          const entry = items[index]!
          const subject = subjectByKey.get(entry.discipline) ?? entry.discipline
          const instructor = teacherByKey.get(entry.teacher) ?? entry.teacher
          const audience = entry.audience.map((member) => member.group)
          const shortAudience = audience.slice(0, 3).join(', ')
          const projected = projectHours(entry.semester_hours, semesterWeeks)
          return (
            <div className="load-row" key={index}>
              <div className="load-subject">
                <strong>{subject}</strong>
                <span>
                  {shortAudience} · {instructor}
                  {entry.draft_reserve_occurrences
                    ? ` · резерв для черновика: ${entry.draft_reserve_occurrences}`
                    : ''}
                </span>
                {audience.length > 3 && (
                  <details>
                    <summary>Все группы ({audience.length})</summary>
                    <span>{audience.join(', ')}</span>
                  </details>
                )}
              </div>
              <span className={`kind-pill kind-${entry.kind}`}>{kindLabel(entry.kind)}</span>
              <strong className="load-hours">{entry.semester_hours} ч.</strong>
              <span className="load-frequency">
                {projected.weeklyCount
                  ? `${projected.weeklyCount} / нед.`
                  : `${projected.biweeklyCount} через неделю`}
              </span>
              <button
                type="button"
                className="remove-load"
                aria-label={`Удалить нагрузку ${subject}`}
                onClick={() => {
                  // Exact source index, not the filtered/page-local position.
                  onRemove(index)
                }}
              >
                ×
              </button>
            </div>
          )
        })}
      </div>
      {count > 0 && (
        <nav className="load-pagination" aria-label="Страницы нагрузки">
          <span className="load-page-range" aria-live="polite">
            {start + 1}–{end} из {count}
          </span>
          {pageCount > 1 && (
            <>
              <button
                type="button"
                className="quiet-button"
                disabled={currentPage === 1}
                onClick={() => setPage(currentPage - 1)}
              >
                Предыдущая
              </button>
              <form
                className="load-page-jump"
                key={currentPage}
                onSubmit={(event) => {
                  event.preventDefault()
                  const number = Number(new FormData(event.currentTarget).get('page'))
                  if (Number.isSafeInteger(number))
                    setPage(Math.min(pageCount, Math.max(1, number)))
                }}
              >
                <label>
                  Страница
                  <input
                    name="page"
                    type="number"
                    required
                    min={1}
                    max={pageCount}
                    defaultValue={currentPage}
                  />
                </label>
                <span>из {pageCount}</span>
                <button type="submit" className="quiet-button">
                  Перейти
                </button>
              </form>
              <button
                type="button"
                className="quiet-button"
                disabled={currentPage === pageCount}
                onClick={() => setPage(currentPage + 1)}
              >
                Следующая
              </button>
            </>
          )}
        </nav>
      )}
    </section>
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
