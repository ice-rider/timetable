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
  continuePending: boolean
  stopError?: string
  onStop: () => void
}

export function GenerationProgress({
  currentJob,
  busy,
  updatedAt,
  stopPending,
  continuePending,
  stopError,
  onStop,
}: Props) {
  const { elapsedSeconds, remainingSeconds } = useJobClock(currentJob, updatedAt, busy)
  const indeterminate = currentJob.status === 'queued' || currentJob.stage === 'feasibility'
  const firstFeasibleFound = Boolean(
    busy &&
    currentJob.preview &&
    currentJob.preview.placed === currentJob.lessons &&
    currentJob.preview.hard_violations === 0,
  )
  const diagnostic = currentJob.status === 'completed' && currentJob.result?.ready === false
  return (
    <section className="panel progress-panel" aria-live="polite">
      <div className="progress-heading">
        <div>
          <span className="eyebrow">ЗАДАЧА · {currentJob.id.slice(0, 8)}</span>
          <h2>{diagnostic ? 'Сохранена диагностика' : STATUS_LABELS[currentJob.status]}</h2>
          <p className="muted">
            {diagnostic
              ? `Непроставленные часы · ${currentJob.result?.missing_hours ?? 0}`
              : currentJob.status === 'queued'
                ? STAGE_LABELS.queued
                : (STAGE_LABELS[currentJob.stage] ?? currentJob.stage)}
          </p>
        </div>
        {busy && (
          <button className="danger-button" onClick={onStop} disabled={stopPending}>
            {stopPending || continuePending ? 'Останавливаем…' : 'Остановить и сохранить'}
          </button>
        )}
      </div>
      {stopError && <p className="error">{stopError}</p>}
      {currentJob.status === 'failed' && currentJob.error && (
        <p className="error">{currentJob.error}</p>
      )}
      {firstFeasibleFound && (
        <div className="feasible-notice" role="status">
          <span className="status-dot" />
          Первый вариант без жёстких конфликтов найден. Продолжаем улучшать качество.
        </div>
      )}
      <div className="progress-track">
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
              : `${currentJob.progress}%`}
        </span>
        <span>
          {currentJob.status === 'queued'
            ? `Лимит после запуска · ${formatDuration(currentJob.budget_seconds)}`
            : remainingSeconds === 0 && elapsedSeconds >= currentJob.budget_seconds
              ? `Прошло ${formatDuration(elapsedSeconds)} · выбранный лимит времени достигнут`
              : `Прошло ${formatDuration(elapsedSeconds)} из ~${formatDuration(currentJob.budget_seconds)} · осталось около ${formatDuration(remainingSeconds)}`}
        </span>
      </div>
      {busy && (
        <p className="progress-estimate">
          Время ориентировочное: сначала система ищет расписание без накладок, затем улучшает его до
          конца выбранного времени.
        </p>
      )}
      <div className="job-stats">
        <Metric value={`${currentJob.placed} / ${currentJob.lessons}`} label="размещено занятий" />
        <Metric value={currentJob.hard_violations} label="жёстких конфликтов" />
        <Metric value={Math.round(currentJob.soft_penalty)} label="штраф качества" />
        <Metric value={currentJob.steps.toLocaleString('ru-RU')} label="шагов поиска" />
      </div>
      {currentJob.result?.violations.length ? (
        <div className="job-violations">
          <strong>Ограничения, которые не удалось выполнить</strong>
          <ul>
            {currentJob.result.violations.map((violation, index) => (
              <li key={`${violation.rule}-${index}`}>
                <b>{violation.rule}</b> {violation.message}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </section>
  )
}
