import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  commitScheduleDraft,
  evaluateScheduleDraft,
  getScenarioDraft,
  moveScheduleDraft,
  moveScheduleLesson,
  updateScheduleDraft,
  type Schedule,
  type ScheduleDraft,
  type ScheduleDraftEvaluation,
} from '@/entities/schedule'
import type { MoveDestination } from './Timetable.tsx'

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
  scenarioID,
  layerRevision,
  initialTarget,
}: {
  schedule: Schedule
  lesson: Schedule['lessons'][number]
  onClose: () => void
  onSaved: (scheduleID?: number) => Promise<unknown>
  draftEnabled?: boolean
  scenarioID?: number
  layerRevision?: number
  initialTarget?: MoveDestination
}) {
  const queryClient = useQueryClient()
  const draftKey = ['schedule-move-draft', scenarioID, schedule.id]
  const draftQuery = useQuery({
    queryKey: draftKey,
    queryFn: ({ signal }) => getScenarioDraft(scenarioID!, signal),
    enabled: draftEnabled && scenarioID !== undefined,
    retry: false,
  })
  const draft = draftEnabled ? draftQuery.data : undefined
  const draftSlot = draft?.changes.find((change) => change.lesson_id === lesson.id)?.slot
  const [editedDay, setDay] = useState<string | undefined>(initialTarget?.day)
  const [editedPeriod, setPeriod] = useState<number | undefined>(initialTarget?.period)
  const day = editedDay ?? draftSlot?.day ?? lesson.day ?? 'MO'
  const period = editedPeriod ?? draftSlot?.period ?? lesson.period ?? 1
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  const [notice, setNotice] = useState('')
  const [preview, setPreview] = useState<{ key: string; result: ScheduleDraftEvaluation }>()
  const heading = useRef<HTMLElement>(null)
  const key = `${day}/${period}/${draft?.revision}/${layerRevision}`
  const result = preview?.key === key ? preview.result : undefined
  const noChange =
    day === (draftSlot?.day ?? lesson.day) && period === (draftSlot?.period ?? lesson.period)
  const target =
    scenarioID && layerRevision !== undefined
      ? { scenario_id: scenarioID, layer_revision: layerRevision }
      : undefined
  const editReady =
    !draftEnabled ||
    Boolean(draft && !draft.stale && draft.base_schedule_id === schedule.id && target)
  const refreshLayer = () => {
    void queryClient.invalidateQueries({ queryKey: ['scenario-layers', scenarioID] })
    void queryClient.invalidateQueries({ queryKey: ['scenario-draft', scenarioID] })
  }

  const validRange = period + (lesson.duration ?? 1) - 1 <= schedule.periods_per_day
  const changes = [
    { lesson_id: lesson.id, slot: { day, period, parity: lesson.parity ?? ('every' as const) } },
  ]
  useEffect(() => {
    if (initialTarget) heading.current?.focus()
  }, [initialTarget])
  function invalidatePreview() {
    setPreview(undefined)
    setNotice('')
    setError('')
  }

  function updateDraft(value: ScheduleDraft) {
    queryClient.setQueryData(draftKey, value)
    setPreview(undefined)
    setDay(undefined)
    setPeriod(undefined)
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || !editReady || !validRange || noChange || (result && !result.valid)) return
    setPending(true)
    setError('')
    setNotice('')
    try {
      if (draftEnabled) {
        if (!draft || !scenarioID || layerRevision === undefined) {
          throw new Error('Черновик ещё загружается')
        }
        if (!result) {
          const response = await evaluateScheduleDraft(
            schedule.id,
            scenarioID,
            draft.revision,
            layerRevision,
            changes,
          )
          setPreview({ key, result: response })
          return
        }
        if (
          !result.valid ||
          result.revision !== draft.revision ||
          result.layer_revision !== layerRevision
        ) {
          setPreview(undefined)
          throw new Error('Черновик изменился. Проверьте перенос ещё раз.')
        }
        const moved = await moveScheduleDraft(schedule.id, draft.revision, changes, target)
        updateDraft(moved.draft)
        refreshLayer()
        setNotice('Перенос сохранён в черновике. Исходная версия расписания не изменена.')
      } else {
        await moveScheduleLesson(schedule.id, lesson.id, day, period)
        await onSaved()
        onClose()
      }
    } catch (cause) {
      setPreview(undefined)
      setError(cause instanceof Error ? cause.message : String(cause))
    } finally {
      setPending(false)
    }
  }

  async function draftAction(action: 'undo' | 'redo' | 'reject' | 'commit') {
    if (!draft || !editReady || !target) return
    setPreview(undefined)
    setPending(true)
    setError('')
    setNotice('')
    try {
      if (action === 'commit') {
        const committed = await commitScheduleDraft(schedule.id, draft.revision, target)
        refreshLayer()
        await onSaved(committed.schedule_id)
        onClose()
        return
      }
      const result = await updateScheduleDraft(schedule.id, action, draft.revision, target)
      refreshLayer()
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
      <strong ref={heading} tabIndex={-1}>
        {lesson.alternating_with ? 'Перенос обеих подгрупп' : 'Перенос занятия'} ·{' '}
        {lesson.discipline}
      </strong>
      <div className="filter-control">
        <label>
          День
          <select
            disabled={pending}
            value={day}
            onChange={(event) => {
              invalidatePreview()
              setDay(event.target.value)
            }}
          >
            {days.slice(0, schedule.days).map(([code, label]) => (
              <option key={code} value={code}>
                {label}
              </option>
            ))}
          </select>
        </label>
        <label>
          Первая пара
          <select
            disabled={pending}
            value={period}
            onChange={(event) => {
              invalidatePreview()
              setPeriod(Number(event.target.value))
            }}
          >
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
      <button
        type="submit"
        className="primary-button"
        disabled={pending || !editReady || !validRange || noChange || result?.valid === false}
      >
        {draftEnabled
          ? result?.valid
            ? 'Подтвердить перенос в черновик'
            : 'Проверить перенос'
          : 'Сохранить перенос'}
      </button>
      {noChange && <span className="muted">Выберите другое время.</span>}
      {!validRange && <span className="muted">Блок не помещается до конца дня.</span>}
      {draft?.stale && <p role="status">Черновик устарел. Откройте актуальную версию.</p>}
      {result && <MoveEvaluation result={result} schedule={schedule} />}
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

const moveCriteria: Record<string, string> = {
  gaps: 'Обычные окна',
  subgroup_gaps: 'Окна подгрупп',
  corpus_transitions: 'Переходы между корпусами',
  room_capacity_waste: 'Свободные места в аудитории',
  curriculum_compactness: 'Компактность занятий',
  teacher_preferences: 'Пожелания преподавателей',
  study_period: 'Время занятий по курсам',
}

function MoveEvaluation({
  result,
  schedule,
}: {
  result: ScheduleDraftEvaluation
  schedule: Schedule
}) {
  const title = (id: number) =>
    schedule.lessons.find((lesson) => lesson.id === id)?.discipline ?? 'Занятие'
  const placement = (row: ScheduleDraftEvaluation['after'][number] | undefined) => {
    if (!row?.placed || !row.period) return 'не размещено'
    const end = row.period + (row.duration ?? 1) - 1
    return `${days.find(([key]) => key === row.day)?.[1] ?? row.day}, ${row.period === end ? row.period : `${row.period}–${end}`}`
  }
  const issues = (result.evaluation.violations ?? []).filter(
    ({ strictness, rule }) => strictness === 'hard' && rule !== 'H7',
  )
  const visibleDeltas = Object.entries(result.evaluation.soft_delta ?? {}).filter(
    ([key, value]) => value !== 0 && moveCriteria[key],
  )
  const fmt = (number: number) =>
    new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 2 }).format(number)
  return (
    <section className="move-evaluation" aria-label="Результат проверки переноса" role="status">
      <strong>{result.valid ? 'Перенос допустим' : 'Перенос не прошёл проверку'}</strong>
      <ul>
        {result.after.map((row) => (
          <li key={row.lesson_id}>
            {title(row.lesson_id)}:{' '}
            {placement(result.before.find((old) => old.lesson_id === row.lesson_id))} →{' '}
            {placement(row)}
          </li>
        ))}
      </ul>
      {issues.length > 0 && (
        <ul className="move-evaluation-conflicts">
          {issues.map((issue, i) => (
            <li key={`${issue.rule}-${i}`}>{issue.message}</li>
          ))}
        </ul>
      )}
      <p>
        Мягкий штраф: {fmt(result.before_soft_penalty)} → {fmt(result.after_soft_penalty)}.
      </p>
      {visibleDeltas.length > 0 && (
        <p>
          {visibleDeltas
            .map(([key, value]) => `${moveCriteria[key]} ${value > 0 ? '+' : ''}${value}`)
            .join(' · ')}
        </p>
      )}
      <p>Исходная версия не изменена.</p>
    </section>
  )
}
