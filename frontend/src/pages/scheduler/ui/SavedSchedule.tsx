import { ExternalFacts } from '@/features/external-facts/ExternalFacts'
import { externalScheduleRows } from '@/features/external-facts/model'
import { useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import type { Schedule } from '@/entities/schedule'
import { downloadSchedule, downloadScheduleExcel } from '@/features/export-schedule'
import type { useSavedSchedule } from '../model/useSavedSchedule.ts'
import type { useScheduleFilters } from '../model/useScheduleFilters.ts'
import { NativeScheduleEditor } from './NativeScheduleEditor.tsx'
import { MissingHoursPanel } from './MissingHoursPanel.tsx'

type Props = ReturnType<typeof useSavedSchedule> & {
  filters: ReturnType<typeof useScheduleFilters>
  onSelect: (id: number) => void
  scenarioID?: number
  draftEnabled?: boolean
  layerRevision?: number
  canEdit?: boolean
}

export function SavedSchedule({
  schedules,
  scheduleID,
  schedule,
  filters,
  onSelect,
  scenarioID,
  draftEnabled = false,
  layerRevision,
  canEdit = true,
}: Props) {
  const navigate = useNavigate()
  const location = useLocation()
  const [exportError, setExportError] = useState('')
  const [excelExporting, setExcelExporting] = useState(false)

  async function exportSchedule(selected: Schedule, format: 'ttx' | 'excel' | 'visualize') {
    try {
      if (format === 'visualize') {
        const profileID = Number(new URLSearchParams(location.search).get('profile_id'))
        const step = location.pathname.split('/').at(-1)
        const nativeDraft =
          canEdit &&
          draftEnabled &&
          scenarioID &&
          layerRevision !== undefined &&
          selected.teaching_weeks &&
          !selected.archived
            ? { scenarioID, scheduleID: selected.id, layerRevision, step, profileID }
            : undefined
        navigate(`/vizualize-timetable?schedule_id=${selected.id}`, { state: { nativeDraft } })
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
  const isIncomplete = Boolean(selected?.lessons.some((lesson) => !lesson.placed))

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
              {scheduleID !== null && !schedules.data.some((item) => item.id === scheduleID) && (
                <option value={scheduleID}>Расписание №{scheduleID} не в списке</option>
              )}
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
                  disabled={isIncomplete}
                  aria-describedby={isIncomplete ? 'draft-export-reason' : undefined}
                >
                  Скачать JSON ({selected.teaching_weeks ? 'TTX/2' : 'TTX/1'})
                </button>
                <button
                  className="quiet-button"
                  onClick={() => void exportSchedule(selected, 'excel')}
                  disabled={excelExporting || isIncomplete}
                  aria-describedby={isIncomplete ? 'draft-export-reason' : undefined}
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
      {isIncomplete && (
        <p id="draft-export-reason" className="warning">
          Экспорт доступен после размещения всех занятий. Размещённые занятия можно открыть в
          визуализаторе.
        </p>
      )}
      <ExternalFacts facts={externalScheduleRows(selected?.external_facts ?? [])} />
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
      {Boolean(selected?.surplus_hours) && (
        <p className="warning">
          Вариант содержит избыточные занятия: {selected?.surplus_hours} ак. ч. При утверждении
          нужно подтвердить этот объём.
        </p>
      )}
      {Boolean(selected?.course_terms?.length) && (
        <details className="panel">
          <summary>Сроки курсов и рабочие гипотезы ({selected?.course_terms?.length})</summary>
          <ul>
            {selected?.course_terms?.map((term) => (
              <li key={term.item_id}>
                Нагрузка №{term.item_id} ·{' '}
                {term.start_week ? `с недели ${term.start_week}` : 'с первой учебной недели'},{' '}
                {term.teaching_weeks} учеб. нед.
                {' · '}
                {term.planned_hours} из {term.required_hours} требуемых ак. ч.
                {term.assumed ? ' · рабочая гипотеза' : !term.confirmed ? ' · не подтверждено' : ''}
                {term.draft_surplus_hours
                  ? ` · запрос чернового избытка: ${term.draft_surplus_hours} ак. ч.`
                  : ''}
              </li>
            ))}
          </ul>
        </details>
      )}
      {selected && (
        <MissingHoursPanel
          key={selected.id}
          breakdown={selected.missing_diagnostics}
          missingHours={selected.missing_hours}
          layer={selected.layer}
          calendarsConfirmed={selected.calendars_confirmed}
          warnings={selected.warnings}
          violations={selected.violations}
        />
      )}
      {exportError && <p className="error">{exportError}</p>}
      {schedules.isError && (
        <div className="workflow-retry">
          <p className="error" role="alert">
            {schedules.error.message}
          </p>
          <button
            type="button"
            className="quiet-button"
            disabled={schedules.isFetching}
            onClick={() => void schedules.refetch()}
          >
            Повторить загрузку списка
          </button>
        </div>
      )}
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
          <p className="error" role="alert">
            {schedule.error.message}
          </p>
          <button
            type="button"
            className="quiet-button"
            disabled={schedule.isFetching}
            onClick={() => void schedule.refetch()}
          >
            Повторить загрузку расписания
          </button>
        </div>
      ) : selected ? (
        <>
          {(selected.changes_from_previous || selected.changes_from_first_layer) && (
            <section className="panel" aria-label="Изменения между слоями расписания">
              <h3>Изменения относительно предыдущего слоя</h3>
              {selected.changes_from_previous && (
                <p>
                  Изменено занятий: {selected.changes_from_previous.changed_lessons}; учебных
                  недель: {selected.changes_from_previous.changed_weeks}; комнат:{' '}
                  {selected.changes_from_previous.room_changes}; времени:{' '}
                  {selected.changes_from_previous.time_changes}.
                </p>
              )}
              {selected.changes_from_first_layer && (
                <p>
                  Накопленные изменения относительно первого слоя: занятий{' '}
                  {selected.changes_from_first_layer.changed_lessons}; учебных недель{' '}
                  {selected.changes_from_first_layer.changed_weeks}; комнат{' '}
                  {selected.changes_from_first_layer.room_changes}; времени{' '}
                  {selected.changes_from_first_layer.time_changes}.
                </p>
              )}
            </section>
          )}
          <NativeScheduleEditor
            key={selected.id}
            schedule={selected}
            filters={filters}
            onSaved={async (nextScheduleID) => {
              if (nextScheduleID) onSelect(nextScheduleID)
              await schedules.refetch()
              if (!nextScheduleID) await schedule.refetch()
            }}
            canEdit={canEdit}
            draftEnabled={draftEnabled}
            scenarioID={scenarioID}
            layerRevision={layerRevision}
          />
        </>
      ) : null}
    </section>
  )
}
