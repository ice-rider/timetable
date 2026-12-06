import { useState } from 'react'
import { useWeightProfiles, WeightProfileEditor } from '@/features/edit-weight-profile'
import type { GenerationSettings } from '../model/useGeneration.ts'

type Props = {
  busy: boolean
  starting: boolean
  lessonCount?: number
  canLoadDemo: boolean
  notice: string
  startError?: string
  continueError?: string
  onStart: (settings: GenerationSettings) => void
}

export function GenerationForm({
  busy,
  starting,
  lessonCount,
  canLoadDemo,
  notice,
  startError,
  continueError,
  onStart,
}: Props) {
  const [scheduleName, setScheduleName] = useState('Рабочее расписание')
  const [budget, setBudget] = useState(30)
  const profiles = useWeightProfiles()

  function start() {
    onStart({
      name: scheduleName,
      budget,
      weights: profiles.weights,
      profileId: profiles.editorProps.selectedProfileId,
    })
  }

  return (
    <div className="panel generation-panel" id="generation-settings">
      <div className="panel-heading">
        <div>
          <span className="eyebrow">НОВЫЙ РАСЧЁТ</span>
          <h2>Составить расписание</h2>
        </div>
        <span className="icon-mark" aria-hidden="true">
          ↗
        </span>
      </div>
      <p className="muted">
        Решатель сначала размещает все занятия без нарушений, затем ищет более удобный вариант.
        Лучший найденный результат сохраняется автоматически.
      </p>
      <label className="field">
        Название варианта
        <input value={scheduleName} onChange={(event) => setScheduleName(event.target.value)} />
      </label>
      <label className="field">
        Время поиска
        <select value={budget} onChange={(event) => setBudget(Number(event.target.value))}>
          <option value={10}>10 секунд · быстрый просмотр</option>
          <option value={30}>30 секунд · обычно</option>
          <option value={60}>1 минута · тщательнее</option>
          <option value={120}>2 минуты · расширенный поиск</option>
          <option value={300}>5 минут · максимум</option>
          <option value={999}>до завершения</option>
        </select>
      </label>

      {startError && <p className="error">{startError}</p>}
      {continueError && <p className="error">{continueError}</p>}
      {notice && <p className="success-message">{notice}</p>}
      <button
        className="primary-button"
        onClick={start}
        disabled={busy || starting || !lessonCount}
      >
        {starting ? 'Запускаем…' : busy ? 'Генерация уже выполняется' : 'Запустить генерацию'}
        {!busy && !starting && <span aria-hidden="true"> →</span>}
      </button>
      <details className="generation-weights">
        <summary>Критерии и профили весов</summary>
        <WeightProfileEditor {...profiles.editorProps} />
        {profiles.saveError && <p className="error">{profiles.saveError.message}</p>}
        {profiles.removeError && <p className="error">{profiles.removeError.message}</p>}
      </details>
      {lessonCount === 0 && (
        <div className="empty-data">
          <strong>Учебный план пока пуст</strong>
          <p>
            {canLoadDemo
              ? 'Загрузите синтетический набор кнопкой справа, чтобы попробовать генерацию.'
              : 'Для локального демо попросите администратора загрузить синтетический набор командой make seed.'}
          </p>
        </div>
      )}
    </div>
  )
}
