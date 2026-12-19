import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getSchedule, listSchedules } from '@/entities/schedule'
import type { HistoryMatch } from './api/history'
import { compareClock } from './compareClock'
import { PeriodComparison } from './PeriodComparison'

export function HistoricalComparison({ matches }: { matches: HistoryMatch[] }) {
  const [open, setOpen] = useState(false)
  const [id, setID] = useState(0)
  const schedules = useQuery({
    queryKey: ['schedules'],
    queryFn: ({ signal }) => listSchedules(signal),
    enabled: open,
  })
  const schedule = useQuery({
    queryKey: ['schedule', id],
    queryFn: ({ signal }) => getSchedule(id, signal),
    enabled: open && id > 0,
  })
  const result = id && schedule.data ? compareClock(matches, schedule.data) : null
  return (
    <section className="history-comparison" aria-label="Сравнение с сохранённым расписанием">
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>
        {open ? 'Свернуть сравнение' : 'Сравнить время занятий'}
      </button>
      {open && (
        <div>
          <p>
            Показываем, сколько строк недельного источника сохранили день и номер пары. Сравнение не
            оценивает совпадение дат, недель, окон или полноту семестра.
          </p>
          <label>
            Сохранённое расписание для сравнения{' '}
            <select value={id || ''} onChange={(e) => setID(Number(e.target.value))}>
              <option value="">Выберите расписание</option>
              {(schedules.data ?? []).map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name} · №{s.id}
                </option>
              ))}
            </select>
          </label>
          {(schedules.isLoading || (id > 0 && schedule.isLoading)) && (
            <p role="status">Загрузка…</p>
          )}
          {schedules.isSuccess && !schedules.data.length && (
            <p>Нет доступных сохранённых расписаний.</p>
          )}
          {(schedules.isError || schedule.isError) && (
            <p role="alert">
              Не удалось загрузить данные.{' '}
              <button
                type="button"
                onClick={() => void (schedules.isError ? schedules.refetch() : schedule.refetch())}
              >
                Повторить
              </button>
            </p>
          )}
          {schedule.data && (
            <PeriodComparison key={id} matches={matches} schedule={schedule.data} />
          )}
          {result && (
            <div aria-live="polite">
              <p>
                <strong>
                  {result.compared
                    ? `День и пара совпали: ${result.same} из ${result.compared}.`
                    : 'Нет сопоставимых строк.'}
                </strong>{' '}
                Покрытие: {result.compared} из {result.total} строк источника.
              </p>
              <p>
                Не подтверждены вручную: {result.unconfirmed}; другая или неизвестная версия набора:{' '}
                {result.wrongDataset}; датированные строки или неизвестное время: {result.unknown};
                занятие не найдено или не размещено: {result.unplaced}.
              </p>
            </div>
          )}
        </div>
      )}
    </section>
  )
}
