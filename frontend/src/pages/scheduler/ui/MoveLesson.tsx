import { useState, type FormEvent } from 'react'
import { moveScheduleLesson, type Schedule } from '@/entities/schedule'

const days = [
  ['MO', 'Понедельник'],
  ['TU', 'Вторник'],
  ['WE', 'Среда'],
  ['TH', 'Четверг'],
  ['FR', 'Пятница'],
  ['SA', 'Суббота'],
  ['SU', 'Воскресенье'],
] as const

export function MoveLesson({
  schedule,
  lesson,
  onClose,
  onSaved,
}: {
  schedule: Schedule
  lesson: Schedule['lessons'][number]
  onClose: () => void
  onSaved: () => Promise<unknown>
}) {
  const [day, setDay] = useState(lesson.day ?? 'MO')
  const [period, setPeriod] = useState(lesson.period ?? 1)
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setPending(true)
    setError('')
    try {
      await moveScheduleLesson(schedule.id, lesson.id, day, period)
      await onSaved()
      onClose()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause))
      setPending(false)
    }
  }

  return (
    <form className="panel timetable-toolbar" onSubmit={(event) => void submit(event)}>
      <strong>
        {lesson.alternating_with ? 'Перенос обеих подгрупп' : 'Перенос занятия'} ·{' '}
        {lesson.discipline}
      </strong>
      <div className="filter-control">
        <label>
          День
          <select value={day} onChange={(event) => setDay(event.target.value)}>
            {days.slice(0, schedule.days).map(([code, label]) => (
              <option key={code} value={code}>
                {label}
              </option>
            ))}
          </select>
        </label>
        <label>
          Первая пара
          <select value={period} onChange={(event) => setPeriod(Number(event.target.value))}>
            {schedule.periods
              .filter((p) => p.number + (lesson.duration ?? 1) - 1 <= schedule.periods_per_day)
              .map((p) => (
                <option key={p.number} value={p.number}>
                  {p.number} · {p.starts_at}
                </option>
              ))}
          </select>
        </label>
      </div>
      <button type="submit" className="quiet-button" disabled={pending}>
        Сохранить перенос
      </button>
      <button type="button" className="quiet-button" onClick={onClose} disabled={pending}>
        Отмена
      </button>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </form>
  )
}
