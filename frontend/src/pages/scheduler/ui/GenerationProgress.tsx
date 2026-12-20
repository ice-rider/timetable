import { Link } from 'react-router'
import type { GenerationJob } from '@/entities/generation-job'
import { formatDuration } from '../model/duration.ts'
import { useJobClock } from '../model/useJobClock.ts'
import { Metric } from './Metric.tsx'

const STATUS_LABELS: Record<GenerationJob['status'], string> = {
  queued: 'В очереди',
  running: 'Составляем расписание',
  completed: 'Готово',
  failed: 'Ошибка генерации',
  cancelled: 'Остановлено',
}
const STAGE_LABELS: Record<string, string> = {
  queued: 'Ожидает свободного запуска',
  feasibility: 'Ищем вариант, в котором все занятия размещены без конфликтов',
  optimization: 'Улучшаем найденное расписание; лучший вариант обновляется ниже',
  completed: 'Расписание сохранено',
}

type Props = {
  currentJob: GenerationJob
  busy: boolean
  updatedAt: number
  stopPending: boolean
  stopError?: string
  onStop: () => void
  diagnosticsHref?: string
}

export function GenerationProgress({
  currentJob,
  busy,
  updatedAt,
  stopPending,
  stopError,
  onStop,
  diagnosticsHref,
}: Props) {
  const { elapsedSeconds, remainingSeconds } = useJobClock(
    currentJob,
    updatedAt,
    currentJob.status === 'running',
  )
  const unlimited = busy && currentJob.time_mode === 'until_stopped'
  const indeterminate =
    unlimited || currentJob.status === 'queued' || currentJob.stage === 'feasibility'
  const firstFeasibleFound = Boolean(
    busy &&
    currentJob.preview &&
    currentJob.preview.placed === currentJob.lessons &&
    currentJob.preview.hard_violations === 0,
  )
  const diagnostic =
    (currentJob.status === 'completed' || currentJob.status === 'cancelled') &&
    currentJob.result?.ready === false
  const missingHours =
    currentJob.result?.missing_diagnostics?.total_hours ?? currentJob.result?.missing_hours
  return (
    <section className="panel progress-panel" aria-label="Состояние расчёта">
      <div className="progress-heading">
        <div>
          <span className="eyebrow">ЗАДАЧА · {currentJob.id.slice(0, 8)}</span>
          <h2 aria-live="polite">
            {diagnostic ? 'Сохранена диагностика' : STATUS_LABELS[currentJob.status]}
          </h2>
          <p className="muted">
            {diagnostic
              ? [
                  currentJob.result?.calendars_confirmed === false
                    ? 'Календари групп не подтверждены'
                    : '',
                  missingHours === undefined
                    ? 'Объём недобора не сохранён'
                    : missingHours > 0
                      ? `Не удалось разместить ${missingHours.toLocaleString('ru-RU')} ак. ч.`
                      : 'Недобора часов нет',
                ]
                  .filter(Boolean)
                  .join(' · ')
              : currentJob.status === 'queued'
                ? STAGE_LABELS.queued
                : (STAGE_LABELS[currentJob.stage] ?? currentJob.stage)}
          </p>
          {diagnostic && diagnosticsHref && (missingHours ?? 0) > 0 && (
            <Link to={diagnosticsHref}>К причинам недобора в сохранённом варианте</Link>
          )}
        </div>
        {busy && (
          <button className="danger-button" onClick={onStop} disabled={stopPending}>
            {stopPending ? 'Останавливаем…' : 'Остановить и сохранить'}
          </button>
        )}
      </div>
      {stopError && (
        <p className="error" role="alert">
          {stopError}
        </p>
      )}
      {currentJob.status === 'failed' && currentJob.error && (
        <p className="error">{currentJob.error}</p>
      )}
      {firstFeasibleFound && (
        <div className="feasible-notice" role="status">
          <span className="status-dot" />
          Первый вариант без жёстких конфликтов найден. Продолжаем улучшать качество.
        </div>
      )}
      <div
        className="progress-track"
        role="progressbar"
        aria-label="Прогресс расчёта по выбранному времени"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={indeterminate ? undefined : currentJob.progress}
      >
        <div
          className={`progress-value ${indeterminate ? 'indeterminate' : ''}`}
          style={indeterminate ? undefined : { width: `${currentJob.progress}%` }}
        />
      </div>
      <div className="progress-meta">
        <span>
          {currentJob.status === 'queued'
            ? 'В очереди'
            : currentJob.stage === 'feasibility'
              ? 'Подготовка первого варианта'
              : unlimited
                ? 'Поиск продолжается'
                : `${currentJob.progress}%`}
        </span>
        <span>{timeLabel(currentJob, busy, elapsedSeconds, remainingSeconds)}</span>
      </div>
      {busy && (
        <p className="progress-estimate">
          Время ориентировочное: сначала система ищет расписание без накладок, затем улучшает его до
          конца выбранного времени или пока вы не остановите расчёт.
        </p>
      )}
      <div className="job-stats">
        <Metric value={`${currentJob.placed} / ${currentJob.lessons}`} label="размещено занятий" />
        <Metric value={currentJob.hard_violations} label="жёстких конфликтов" />
        <Metric value={Math.round(currentJob.soft_penalty)} label="штраф качества" />
        <Metric value={currentJob.steps.toLocaleString('ru-RU')} label="шагов поиска" />
      </div>
      {Boolean(currentJob.result?.surplus_hours) && (
        <p className="warning">
          Избыточно назначено: {currentJob.result?.surplus_hours} ак. ч. Сохранение черновика не
          утверждает эти занятия.
        </p>
      )}
      {currentJob.result?.violations.length ? (
        <details className="job-violations" open={currentJob.result.violations.length <= 5}>
          <summary>
            Ограничения, которые не удалось выполнить: {currentJob.result.violations.length}
          </summary>
          <ul>
            {currentJob.result.violations.map((violation, index) => (
              <li key={`${violation.rule}-${index}`}>
                <b>{violation.rule}</b> {violation.message}
              </li>
            ))}
          </ul>
        </details>
      ) : null}
    </section>
  )
}

function timeLabel(
  job: GenerationJob,
  busy: boolean,
  elapsedSeconds: number,
  remainingSeconds: number,
): string {
  if (!busy) return `Прошло ${formatDuration(elapsedSeconds)}`
  if (job.time_mode === 'until_stopped' || job.budget_seconds === 0)
    return `Прошло ${formatDuration(elapsedSeconds)} · до остановки`
  if (job.status === 'queued') return `Лимит после запуска · ${formatDuration(job.budget_seconds)}`
  if (elapsedSeconds >= job.budget_seconds)
    return `Прошло ${formatDuration(elapsedSeconds)} · выбранный лимит времени достигнут`
  return `Прошло ${formatDuration(elapsedSeconds)} из ~${formatDuration(job.budget_seconds)} · осталось около ${formatDuration(remainingSeconds)}`
}
