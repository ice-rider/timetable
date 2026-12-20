import { useEffect, useState } from 'react'
import { useWeightProfiles, WeightProfileEditor } from '@/features/edit-weight-profile'
import type { GenerationSettings } from '../model/useGeneration.ts'

type Props = {
  busy: boolean
  starting: boolean
  lessonCount?: number
  canLoadDemo: boolean
  startLabel?: string
  scenarioProfileId?: number
  initialProfileId?: number
  allowStart?: boolean
  startDisabledReason?: string
  profiles: ReturnType<typeof useWeightProfiles>
  onStart: (settings: GenerationSettings) => void
}

export function GenerationForm({
  busy,
  starting,
  lessonCount,
  canLoadDemo,
  startLabel = 'Запустить генерацию',
  scenarioProfileId,
  initialProfileId,
  allowStart = true,
  startDisabledReason,
  profiles,
  onStart,
}: Props) {
  const [scheduleName, setScheduleName] = useState('Рабочее расписание')
  const [timeMode, setTimeMode] = useState<'duration' | 'until_stopped'>('duration')
  const [durationChoice, setDurationChoice] = useState('30')
  const [customMinutes, setCustomMinutes] = useState('15')
  const preferredProfileId = scenarioProfileId ?? initialProfileId
  useEffect(() => {
    if (
      preferredProfileId &&
      profiles.editorProps.profiles.some((profile) => profile.id === preferredProfileId) &&
      profiles.editorProps.selectedProfileId !== preferredProfileId
    ) {
      profiles.editorProps.onSelectProfile(preferredProfileId)
    }
  }, [preferredProfileId, profiles.editorProps])
  const minutes = Number(customMinutes)
  const customDurationValid =
    timeMode !== 'duration' ||
    durationChoice !== 'custom' ||
    (customMinutes.trim() !== '' &&
      Number.isSafeInteger(minutes) &&
      minutes > 0 &&
      minutes <= 35_791_394)

  function start() {
    const name = scheduleName.trim()
    if (!name || busy || starting || !lessonCount || !customDurationValid || !allowStart) return
    onStart({
      name,
      timeMode,
      ...(timeMode === 'duration'
        ? { durationSeconds: durationChoice === 'custom' ? minutes * 60 : Number(durationChoice) }
        : {}),
      weights: profiles.weights,
      profileId: profiles.editorProps.selectedProfileId,
    })
  }

  return (
    <form
      className="panel generation-panel"
      id="generation-settings"
      onSubmit={(event) => {
        event.preventDefault()
        start()
      }}
    >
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
        <input
          required
          maxLength={120}
          value={scheduleName}
          onChange={(event) => setScheduleName(event.target.value)}
        />
      </label>
      <fieldset className="field">
        <legend>Время поиска</legend>
        <label>
          <input
            type="radio"
            name="generation-time-mode"
            checked={timeMode === 'duration'}
            onChange={() => setTimeMode('duration')}
          />
          Ограничить время
        </label>
        <label>
          <input
            type="radio"
            name="generation-time-mode"
            checked={timeMode === 'until_stopped'}
            onChange={() => setTimeMode('until_stopped')}
          />
          Работать до остановки
        </label>
      </fieldset>
      {timeMode === 'duration' && (
        <>
          <label className="field">
            Лимит времени
            <select
              value={durationChoice}
              onChange={(event) => setDurationChoice(event.target.value)}
            >
              <option value="10">10 секунд · быстрый просмотр</option>
              <option value="30">30 секунд · обычно</option>
              <option value="60">1 минута · тщательнее</option>
              <option value="120">2 минуты · расширенный поиск</option>
              <option value="300">5 минут</option>
              <option value="custom">Указать другое</option>
            </select>
          </label>
          {durationChoice === 'custom' && (
            <label className="field">
              Минуты (целое число)
              <input
                type="number"
                min="1"
                max="35791394"
                step="1"
                value={customMinutes}
                aria-invalid={!customDurationValid}
                onChange={(event) => setCustomMinutes(event.target.value)}
              />
            </label>
          )}
          {!customDurationValid && (
            <p className="error">Введите целое число минут от 1 до 35 791 394.</p>
          )}
        </>
      )}

      <button
        type="submit"
        className="primary-button"
        aria-describedby={!allowStart && startDisabledReason ? 'generation-unavailable' : undefined}
        disabled={
          busy ||
          starting ||
          !lessonCount ||
          !scheduleName.trim() ||
          !customDurationValid ||
          !allowStart
        }
      >
        {starting ? 'Запускаем…' : busy ? 'Генерация уже выполняется' : startLabel}
        {!busy && !starting && <span aria-hidden="true"> →</span>}
      </button>
      {!allowStart && startDisabledReason && (
        <p className="muted" id="generation-unavailable">
          {startDisabledReason}
        </p>
      )}
      <details className="generation-weights">
        <summary>Критерии и профили весов</summary>
        {scenarioProfileId ? (
          <p className="muted">
            Сценарий использует сохранённый профиль «
            {profiles.editorProps.profiles.find((profile) => profile.id === scenarioProfileId)
              ?.name ?? scenarioProfileId}
            ». Для смены профиля создайте новый сценарий.
          </p>
        ) : (
          <WeightProfileEditor {...profiles.editorProps} />
        )}
        {profiles.saveError && <p className="error">{profiles.saveError.message}</p>}
        {profiles.removeError && <p className="error">{profiles.removeError.message}</p>}
      </details>
      {lessonCount === 0 && (
        <div className="empty-data">
          <strong>Учебный план пока пуст</strong>
          <p>
            {canLoadDemo
              ? 'Загрузите синтетический набор на шаге «Загрузка», чтобы попробовать генерацию.'
              : 'Для локального демо попросите администратора загрузить синтетический набор командой make seed.'}
          </p>
        </div>
      )}
    </form>
  )
}
