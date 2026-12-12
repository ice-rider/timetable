import { useState } from 'react'
import { useNavigate } from 'react-router'
import type { Schedule } from '@/entities/schedule'
import {
  downloadSchedule,
  downloadScheduleExcel,
  serializeSchedule,
} from '@/features/export-schedule'
import { PENDING_TTX_STORAGE_KEY } from '@/shared/lib/timetable-handoff'
import type { useSavedSchedule } from '../model/useSavedSchedule.ts'
import type { useScheduleFilters } from '../model/useScheduleFilters.ts'
import { MoveLesson } from './MoveLesson.tsx'
import { Timetable } from './Timetable.tsx'

type Props = ReturnType<typeof useSavedSchedule> & {
  filters: ReturnType<typeof useScheduleFilters>
  onSelect: (id: number) => void
}

export function SavedSchedule({ schedules, scheduleID, schedule, filters, onSelect }: Props) {
  const navigate = useNavigate()
  const [exportError, setExportError] = useState('')
  const [excelExporting, setExcelExporting] = useState(false)

  async function exportSchedule(selected: Schedule, format: 'ttx' | 'excel' | 'visualize') {
    try {
      if (format === 'visualize') {
        const ttx = serializeSchedule(selected, true)
        sessionStorage.setItem(PENDING_TTX_STORAGE_KEY, ttx)
        navigate('/vizualize-timetable?generated=1')
      } else if (format === 'ttx') {
        downloadSchedule(selected)
      } else {
        setExcelExporting(true)
        await downloadScheduleExcel(selected)
      }
      setExportError('')
    } catch (error) {
      setExportError(error instanceof Error ? error.message : String(error))
    } finally {
      setExcelExporting(false)
    }
  }

  const selected = schedule.data
  const [move, setMove] = useState<{ scheduleId: number; lesson: Schedule['lessons'][number] }>()

  return (
    <section className="schedule-section" id="saved-schedules">
      <div className="section-heading">
        <div>
          <span className="eyebrow">СОХРАНЁННЫЕ ВАРИАНТЫ</span>
          <h2>Расписание</h2>
        </div>
        {schedules.data && schedules.data.length > 0 && (
          <div className="schedule-actions">
            <select
              aria-label="Выбрать сохранённое расписание"
              value={scheduleID ?? ''}
              onChange={(event) => onSelect(Number(event.target.value))}
            >
              {schedules.data.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.name}
                  {item.archived ? ' · архив' : ''}
                </option>
              ))}
            </select>
            {selected && (
              <>
                <button
                  className="quiet-button"
                  onClick={() => void exportSchedule(selected, 'ttx')}
                >
                  Скачать JSON ({selected.teaching_weeks ? 'TTX/2' : 'TTX/1'})
                </button>
                <button
                  className="quiet-button"
                  onClick={() => void exportSchedule(selected, 'excel')}
                  disabled={excelExporting}
                >
                  {excelExporting ? 'Готовим Excel…' : 'Скачать Excel'}
                </button>
                <button
                  className="quiet-button"
                  onClick={() => void exportSchedule(selected, 'visualize')}
                >
                  Открыть в визуализаторе
                </button>
              </>
            )}
          </div>
        )}
      </div>
      {selected?.archived && (
        <p className="muted archived-schedule-notice" role="status">
          Архивное расписание · только просмотр. Его можно скачать или открыть в визуализаторе.
        </p>
      )}
      {selected?.teaching_weeks && (
        <p className="muted">
          Фактические недели сохраняются в TTX/2 и на листе «Учебные недели» в Excel. TTX/1 их не
          поддерживает.
        </p>
      )}
      {selected?.teaching_weeks && selected.ready === false && (
        <details className="panel">
          <summary>Диагностика · не размещено {selected.missing_hours ?? 0} ак. ч.</summary>
          <p>Визуализатор покажет размещённые занятия. Неразмещённые остаются в диагностике.</p>
          <ul>
            {selected.violations?.map((v, index) => (
              <li key={index}>{v.message}</li>
            ))}
          </ul>
        </details>
      )}
      {exportError && <p className="error">{exportError}</p>}
      {schedules.isError && <p className="error">{schedules.error.message}</p>}
      {schedules.isPending || (scheduleID !== null && schedule.isPending) ? (
        <div className="panel empty-schedule">Загружаем расписание…</div>
      ) : !schedules.data?.length ? (
        <div className="panel empty-schedule">
          <div className="empty-icon">▦</div>
          <h3>Здесь появится результат генерации</h3>
          <p className="muted">
            Запустите расчёт — расписание сохранится и будет доступно после перезагрузки.
          </p>
        </div>
      ) : schedule.isError ? (
        <div className="panel">
          <p className="error">{schedule.error.message}</p>
        </div>
      ) : selected ? (
        <>
          {move?.scheduleId === selected.id && (
            <MoveLesson
              key={move.lesson.id}
              schedule={selected}
              lesson={move.lesson}
              onSaved={() => schedule.refetch()}
              onClose={() => setMove(undefined)}
            />
          )}
          <Timetable
            schedule={selected}
            filters={filters}
            onMove={
              selected.teaching_weeks && !selected.archived
                ? (lesson) => setMove({ scheduleId: selected.id, lesson })
                : undefined
            }
          />
        </>
      ) : null}
    </section>
  )
}
