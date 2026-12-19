import { useState, type FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  commitScheduleDraft,
  getScheduleDraft,
  moveScheduleDraft,
  moveScheduleLesson,
  updateScheduleDraft,
  type Schedule,
  type ScheduleDraft,
} from '@/entities/schedule'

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
  draftEnabled = false,
}: {
  schedule: Schedule
  lesson: Schedule['lessons'][number]
  onClose: () => void
  onSaved: (scheduleID?: number) => Promise<unknown>
  draftEnabled?: boolean
}) {
  const queryClient = useQueryClient()
  const draftKey = ['schedule-move-draft', schedule.id]
  const draftQuery = useQuery({
    queryKey: draftKey,
    queryFn: ({ signal }) => getScheduleDraft(schedule.id, signal),
    enabled: draftEnabled,
    retry: false,
  })
  const draft = draftEnabled ? draftQuery.data : undefined
  const draftSlot = draft?.changes.find((change) => change.lesson_id === lesson.id)?.slot
  const [editedDay, setDay] = useState<string>()
  const [editedPeriod, setPeriod] = useState<number>()
  const day = editedDay ?? draftSlot?.day ?? lesson.day ?? 'MO'
  const period = editedPeriod ?? draftSlot?.period ?? lesson.period ?? 1
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  const [notice, setNotice] = useState('')

  function updateDraft(value: ScheduleDraft) {
    queryClient.setQueryData(draftKey, value)
    setDay(undefined)
    setPeriod(undefined)
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setPending(true)
    setError('')
    setNotice('')
    try {
      if (draftEnabled) {
        if (!draft) throw new Error('Черновик ещё загружается')
        const result = await moveScheduleDraft(schedule.id, draft.revision, [
          { lesson_id: lesson.id, slot: { day, period, parity: lesson.parity ?? 'every' } },
        ])
        updateDraft(result.draft)
        setNotice('Перенос сохранён в черновике. Исходная версия расписания не изменена.')
      } else {
        await moveScheduleLesson(schedule.id, lesson.id, day, period)
        await onSaved()
        onClose()
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause))
    } finally {
      setPending(false)
    }
  }

  async function draftAction(action: 'undo' | 'redo' | 'reject' | 'commit') {
    if (!draft) return
    setPending(true)
    setError('')
    setNotice('')
    try {
      if (action === 'commit') {
        const committed = await commitScheduleDraft(schedule.id, draft.revision)
        await onSaved(committed.schedule_id)
        onClose()
        return
      }
      const result = await updateScheduleDraft(schedule.id, action, draft.revision)
      if (action === 'reject') {
        const empty = { ...draft, revision: 0, changes: [], can_undo: false, can_redo: false }
        updateDraft(empty)
        setNotice('Черновик отклонён. Сохранённая версия не изменена.')
        return
      }
      if ('revision' in result) updateDraft(result)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause))
    } finally {
      setPending(false)
    }
  }

  const visibleError = error || (draftEnabled ? draftQuery.error?.message : '')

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
      <button type="submit" className="quiet-button" disabled={pending || (draftEnabled && !draft)}>
        {draftEnabled ? 'Сохранить перенос в черновик' : 'Сохранить перенос'}
      </button>
      <button type="button" className="quiet-button" onClick={onClose} disabled={pending}>
        {draftEnabled ? 'Закрыть' : 'Отмена'}
      </button>
      {draftEnabled && draft && (
        <div className="draft-actions" aria-label="Действия с черновиком">
          <span className="muted">
            Черновик · ревизия {draft.revision} · изменений: {draft.changes.length}
          </span>
          {draft.changes.slice(-5).map((change) => {
            const original = schedule.lessons.find((item) => item.id === change.lesson_id)
            return (
              <span className="muted" key={change.lesson_id}>
                {original?.discipline ?? `Занятие ${change.lesson_id}`} · {original?.day ?? '—'}{' '}
                {original?.period ?? '—'} → {change.slot.day} {change.slot.period}
              </span>
            )
          })}
          <button
            type="button"
            className="quiet-button"
            onClick={() => void draftAction('undo')}
            disabled={pending || !draft.can_undo}
          >
            Отменить
          </button>
          <button
            type="button"
            className="quiet-button"
            onClick={() => void draftAction('redo')}
            disabled={pending || !draft.can_redo}
          >
            Повторить
          </button>
          <button
            type="button"
            className="quiet-button"
            onClick={() => void draftAction('reject')}
            disabled={pending || !draft.changes.length}
          >
            Отклонить черновик
          </button>
          <button
            type="button"
            className="primary-button"
            onClick={() => void draftAction('commit')}
            disabled={pending || !draft.changes.length}
          >
            Зафиксировать версию
          </button>
        </div>
      )}
      {notice && (
        <p className="muted" role="status">
          {notice}
        </p>
      )}
      {visibleError && (
        <p className="error" role="alert">
          {visibleError}
        </p>
      )}
    </form>
  )
}
