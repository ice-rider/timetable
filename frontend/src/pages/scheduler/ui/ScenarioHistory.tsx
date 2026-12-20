import { useMemo, useRef, useState, type CSSProperties } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import type { RestoreScenarioVersionResult, Scenario, ScenarioVersion } from '@/entities/scenario'
import { approveScenarioVersion, forkScenario, restoreScenarioVersion } from '@/entities/scenario'
import { ApiError } from '@/shared/api'
import { getSchedule } from '@/entities/schedule'
import { downloadSchedule, downloadScheduleExcel } from '@/features/export-schedule'
import { orderHistory } from '../model/orderHistory.ts'

type Props = {
  versions: ScenarioVersion[]
  selectedScheduleID?: number | null
  selectedVersionID?: number
  selectedPreviewVersionID?: number
  onOpenPreview: (jobID: string, revision: string) => void
  onOpen: (scheduleID: number) => void
  onBranch: (scenario: Scenario) => void
  restoreContext?: {
    scenarioID: number
    revision: number
    parentScheduleID?: number
    activeJob: boolean
    hasDraft: boolean
    datasetMatches: boolean
  }
  onRestored?: (result: RestoreScenarioVersionResult) => void
}

const LAYER_NAMES = {
  full_time: 'V1 · Очная',
  full_time_part_time: 'V2 · Очно-заочная',
  all_forms: 'V3 · Заочная',
} as const

function versionLabel(version: ScenarioVersion) {
  if (version.kind === 'root') return 'Корень сценария'
  if (version.kind === 'layer')
    return version.layer ? LAYER_NAMES[version.layer] : 'Слой без названия'
  if (version.kind === 'manual') return 'Ручная правка'
  if (version.kind === 'restore') return 'Восстановление'
  if (version.kind === 'preview') return 'Предпросмотр'
  return 'Результат расчёта'
}

export function ScenarioHistory({
  versions,
  selectedScheduleID,
  selectedVersionID,
  selectedPreviewVersionID,
  onOpen,
  onOpenPreview,
  onBranch,
  restoreContext,
  onRestored,
}: Props) {
  const client = useQueryClient()
  const [selected, setSelected] = useState<number | null>(null)
  const [branchName, setBranchName] = useState('')
  const [exportError, setExportError] = useState('')
  const forkRequest = useRef<{ key: string; id: string } | null>(null)
  const restoreInFlight = useRef(false)
  const ordered = useMemo(() => orderHistory(versions), [versions])
  const selectedID =
    selected ??
    selectedVersionID ??
    selectedPreviewVersionID ??
    versions.find((version) => selectedScheduleID && version.schedule_id === selectedScheduleID)?.id
  const fork = useMutation({
    mutationFn: (version: ScenarioVersion) => {
      const name = branchName.trim()
      const key = JSON.stringify([version.scenario_id, version.id, name])
      if (forkRequest.current?.key !== key) {
        const id =
          globalThis.crypto?.randomUUID?.() ??
          `fork-${Date.now()}-${Math.random().toString(36).slice(2)}`
        forkRequest.current = { key, id }
      }
      return forkScenario(version.scenario_id, {
        request_id: forkRequest.current.id,
        name,
        version_id: version.id,
      })
    },
    onSuccess: (scenario) => {
      forkRequest.current = null
      void client.invalidateQueries({ queryKey: ['scenario-history'] })
      onBranch(scenario)
    },
  })
  const approve = useMutation({
    mutationFn: async (version: ScenarioVersion) => {
      if (!version.schedule_id) return null
      const schedule = await getSchedule(version.schedule_id)
      const surplus = schedule.surplus_hours ?? 0
      if (surplus > 0) {
        if (
          !window.confirm(
            `В версии №${version.id} на ${surplus} акад. ч. больше, чем требуется по плану. Подтверждаете утверждение версии с этим избытком?`,
          )
        )
          return null
        return approveScenarioVersion(version.scenario_id, version.id, surplus)
      }
      return approveScenarioVersion(version.scenario_id, version.id)
    },
    onSuccess: (result) => {
      if (result) void client.invalidateQueries({ queryKey: ['scenario-history'] })
    },
  })
  const current = versions.find((version) => version.id === selectedID)
  const currentBase = versions.find(
    (version) =>
      version.schedule_id &&
      version.schedule_id === restoreContext?.parentScheduleID &&
      version.layer,
  )
  const restoreReason = !restoreContext
    ? 'Загружаем состояние исходного сценария.'
    : !current?.schedule_id || current.kind === 'preview'
      ? 'В этой версии нет сохранённого расписания.'
      : current.scenario_id !== restoreContext.scenarioID
        ? 'Эта версия принадлежит другой ветке. Откройте её историю или создайте ответвление.'
        : !restoreContext.datasetMatches
          ? 'Нельзя восстановить версию неактивного набора.'
          : restoreContext.activeJob
            ? 'Сначала остановите активную задачу.'
            : restoreContext.hasDraft
              ? 'Сначала сохраните или отклоните открытый черновик.'
              : current.schedule_id === restoreContext.parentScheduleID
                ? 'Эта версия уже является текущей.'
                : !restoreContext.parentScheduleID
                  ? 'Сначала сохраните текущий слой.'
                  : currentBase?.layer && current.layer && currentBase.layer !== current.layer
                    ? 'Версия другого слоя. Создайте явное ответвление.'
                    : undefined
  const restore = useMutation({
    mutationFn: ({ version, revision }: { version: ScenarioVersion; revision: number }) =>
      restoreScenarioVersion(version.scenario_id, version.id, revision),
    onSuccess: (result) => {
      for (const key of [
        ['scenario-history', result.scenario_id],
        ['scenario-versions', result.scenario_id],
        ['scenario-layers', result.scenario_id],
        ['scenario-draft', result.scenario_id],
        ['schedules'],
        ['runs'],
        ['run'],
      ]) {
        void client.invalidateQueries({ queryKey: key })
      }
      setSelected(result.version_id)
      onRestored?.(result)
    },
    onError: (_, { version }) => {
      void client.invalidateQueries({ queryKey: ['scenario-layers', version.scenario_id] })
      void client.invalidateQueries({ queryKey: ['scenario-draft', version.scenario_id] })
    },
    onSettled: () => {
      restoreInFlight.current = false
    },
  })
  const restoreMessages: Record<string, string> = {
    restore_stale:
      'Ревизия изменилась в другой вкладке. Проверьте обновлённую историю и повторите решение.',
    restore_active_job: 'Сначала остановите текущий расчёт.',
    restore_open_draft: 'Сначала сохраните или отклоните черновик.',
    restore_fork_required: 'Для версии другого слоя создайте явное ответвление.',
    restore_unsettled: 'Сначала зафиксируйте текущее расписание слоя.',
    restore_no_schedule: 'В этой версии нет расписания для восстановления.',
    restore_already_current: 'Эта версия уже является текущей.',
    restore_conflicts: 'Сохранённое расписание не прошло проверку действующих ограничений.',
    dataset_changed: 'Активный набор сменился. Восстановление не выполнено.',
  }

  function confirmRestore(version: ScenarioVersion) {
    if (!restoreContext || restoreReason || restoreInFlight.current) return
    if (
      !window.confirm(
        `Восстановить расписание версии №${version.id} как новую текущую версию? Прежняя история и утверждения исходных версий сохранятся.`,
      )
    )
      return
    restoreInFlight.current = true
    restore.mutate({ version, revision: restoreContext.revision })
  }

  async function exportVersion(version: ScenarioVersion, format: 'json' | 'excel') {
    if (!version.schedule_id) return
    try {
      const schedule = await getSchedule(version.schedule_id)
      if (format === 'json') downloadSchedule(schedule)
      else await downloadScheduleExcel(schedule)
      setExportError('')
    } catch (error) {
      setExportError(error instanceof Error ? error.message : String(error))
    }
  }

  return (
    <section className="panel scenario-history" aria-labelledby="scenario-history-title">
      <h3 id="scenario-history-title">История сценария · {ordered.length} сохранённых событий</h3>
      <p className="muted">
        Внутренние checkpoints не отображаются. Качество показано фактическими метриками.
      </p>
      {ordered.length === 0 ? (
        <p className="muted">Сохранённых версий пока нет.</p>
      ) : (
        <ol className="scenario-history-tree" aria-label="Дерево версий сценария">
          {ordered.map(({ version, depth }) => (
            <li
              key={`${version.scenario_id}-${version.id}`}
              style={{ '--history-depth': depth } as CSSProperties}
            >
              <button
                className="scenario-history-node"
                type="button"
                aria-pressed={selectedID === version.id}
                onClick={() => setSelected(version.id)}
              >
                <strong>
                  {versionLabel(version)} · #{version.id}
                </strong>
                <span>
                  {version.scenario_name ?? 'Сценарий'} · {version.author ?? 'Автор не указан'} ·{' '}
                  {version.created_at
                    ? new Date(version.created_at).toLocaleString()
                    : 'Дата не указана'}
                </span>
                <span>
                  Родитель: {version.parent_id ?? 'нет'}
                  {version.restored_from_version_id
                    ? ` · восстановлено из №${version.restored_from_version_id}`
                    : ''}
                  {version.approved ? ' · утверждено' : ''}
                  {version.kind === 'preview'
                    ? ' · только чтение'
                    : version.complete === false
                      ? ' · неполная версия'
                      : ''}
                </span>
                {version.placed !== undefined && (
                  <span>
                    Размещено: {version.placed} · конфликтов: {version.hard_violations ?? 0} ·
                    штраф: {version.soft_penalty ?? 0}
                  </span>
                )}
                {version.warnings?.length ? (
                  <span className="warning">{version.warnings.join('; ')}</span>
                ) : null}
              </button>
            </li>
          ))}
        </ol>
      )}
      {!current && selectedVersionID !== undefined && (
        <p className="warning" role="status">
          Версия из ссылки не найдена в доступной истории этого сценария.
        </p>
      )}
      {current && (
        <div className="scenario-history-actions" aria-label="Действия с выбранной версией">
          <p>Выбрана версия #{current.id}</p>
          {current.preview_job_id && current.best_revision ? (
            <button
              type="button"
              className="quiet-button"
              onClick={() => onOpenPreview(current.preview_job_id!, current.best_revision!)}
            >
              Открыть предпросмотр
            </button>
          ) : (
            current.kind !== 'preview' && (
              <>
                <button
                  type="button"
                  className="quiet-button"
                  disabled={!current.schedule_id}
                  onClick={() => current.schedule_id && onOpen(current.schedule_id)}
                >
                  Открыть расписание
                </button>
                <button
                  type="button"
                  className="quiet-button"
                  disabled={!current.schedule_id}
                  onClick={() => void exportVersion(current, 'json')}
                >
                  Экспорт JSON
                </button>
                <button
                  type="button"
                  className="quiet-button"
                  disabled={!current.schedule_id}
                  onClick={() => void exportVersion(current, 'excel')}
                >
                  Экспорт Excel
                </button>
                <button
                  type="button"
                  className="quiet-button"
                  disabled={
                    !current.schedule_id ||
                    current.complete !== true ||
                    current.approved ||
                    approve.isPending
                  }
                  onClick={() => approve.mutate(current)}
                >
                  {current.approved
                    ? 'Утверждено'
                    : approve.isPending
                      ? 'Проверяем перед утверждением…'
                      : 'Утвердить'}
                </button>
                {current.schedule_id && onRestored && (
                  <>
                    <button
                      type="button"
                      className="quiet-button"
                      disabled={Boolean(restoreReason) || restore.isPending}
                      onClick={() => confirmRestore(current)}
                    >
                      {restore.isPending ? 'Восстанавливаем…' : 'Восстановить новой версией'}
                    </button>
                    {restoreReason && <p className="muted">{restoreReason}</p>}
                  </>
                )}
                <label>
                  Название ответвления{' '}
                  <input
                    value={branchName}
                    maxLength={120}
                    onChange={(event) => setBranchName(event.target.value)}
                  />
                </label>
                <button
                  type="button"
                  className="quiet-button"
                  disabled={!branchName.trim() || fork.isPending}
                  onClick={() => fork.mutate(current)}
                >
                  {fork.isPending ? 'Создаём…' : 'Ответвить от версии'}
                </button>
              </>
            )
          )}
          {approve.error && (
            <p className="error" role="alert">
              Не удалось утвердить: {approve.error.message}
            </p>
          )}
          {restore.error && (
            <p className="error" role="alert">
              Не удалось восстановить:{' '}
              {restore.error instanceof ApiError
                ? (restoreMessages[restore.error.code] ?? restore.error.message)
                : restore.error.message}
            </p>
          )}
          {fork.error && (
            <p className="error" role="alert">
              Не удалось создать ответвление: {fork.error.message}
            </p>
          )}
          {exportError && (
            <p className="error" role="alert">
              Не удалось экспортировать: {exportError}
            </p>
          )}
        </div>
      )}
      {selectedScheduleID && current?.schedule_id === selectedScheduleID && (
        <p className="muted" role="status">
          Эта версия уже выбрана.
        </p>
      )}
    </section>
  )
}
