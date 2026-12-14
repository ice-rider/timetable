import { useMemo, useState, type CSSProperties } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import type { Scenario, ScenarioVersion } from '@/entities/scenario'
import { approveScenarioVersion, forkScenario } from '@/entities/scenario'
import { getSchedule } from '@/entities/schedule'
import { downloadSchedule, downloadScheduleExcel } from '@/features/export-schedule'

type Props = {
  scenarioID: number
  versions: ScenarioVersion[]
  selectedScheduleID?: number | null
  onOpen: (scheduleID: number) => void
  onBranch: (scenario: Scenario) => void
}

function versionLabel(version: ScenarioVersion) {
  if (version.kind === 'root') return 'Корень сценария'
  if (version.kind === 'layer') return `Слой ${version.layer ?? 'без названия'}`
  if (version.kind === 'manual') return 'Ручная правка'
  if (version.kind === 'preview') return 'Предпросмотр'
  return 'Результат расчёта'
}

export function ScenarioHistory({ scenarioID, versions, selectedScheduleID, onOpen, onBranch }: Props) {
  const client = useQueryClient()
  const [selected, setSelected] = useState<number | null>(null)
  const [branchName, setBranchName] = useState('')
  const [exportError, setExportError] = useState('')
  const ordered = useMemo(() => {
    const children = new Map<number | null, ScenarioVersion[]>()
    for (const version of versions) {
      const parent = version.parent_id ?? null
      children.set(parent, [...(children.get(parent) ?? []), version])
    }
    const rows: Array<{ version: ScenarioVersion; depth: number }> = []
    const visited = new Set<number>()
    const walk = (parent: number | null, depth: number) => {
      for (const version of children.get(parent) ?? []) {
        if (visited.has(version.id)) continue
        visited.add(version.id)
        rows.push({ version, depth })
        walk(version.id, depth + 1)
      }
    }
    walk(null, 0)
    for (const version of versions) if (!visited.has(version.id)) rows.push({ version, depth: 0 })
    return rows
  }, [versions])
  const fork = useMutation({
    mutationFn: (version: ScenarioVersion) => forkScenario(scenarioID, {
      request_id: typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : `fork-${Date.now()}-${version.id}`,
      name: branchName.trim(),
      version_id: version.id,
    }),
    onSuccess: (scenario) => {
      void client.invalidateQueries({ queryKey: ['scenario-history'] })
      onBranch(scenario)
    },
  })
  const approve = useMutation({
    mutationFn: (versionID: number) => approveScenarioVersion(scenarioID, versionID),
    onSuccess: () => void client.invalidateQueries({ queryKey: ['scenario-history', scenarioID] }),
  })
  const current = versions.find((version) => version.id === selected)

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

  return <section className="panel scenario-history" aria-labelledby="scenario-history-title">
    <h3 id="scenario-history-title">История сценария · {versions.length} сохранённых событий</h3>
    <p className="muted">Внутренние checkpoints не отображаются. Качество показано фактическими метриками, без процентов.</p>
    {ordered.length === 0 ? <p className="muted">Сохранённых версий пока нет.</p> : <ol className="scenario-history-tree" aria-label="Дерево версий сценария">
      {ordered.map(({ version, depth }) => <li key={`${version.scenario_id}-${version.id}`} style={{ '--history-depth': depth } as CSSProperties}>
        <button className="scenario-history-node" type="button" aria-pressed={selected === version.id} onClick={() => setSelected(version.id)}>
          <strong>{versionLabel(version)} · #{version.id}</strong>
          <span>{version.scenario_name ?? 'Сценарий'} · {version.author ?? 'Автор не указан'} · {version.created_at ? new Date(version.created_at).toLocaleString() : 'Дата не указана'}</span>
          <span>Родитель: {version.parent_id ?? 'нет'}{version.approved ? ' · утверждено' : ''}{version.complete === false ? ' · неполная версия' : ''}</span>
          {version.placed !== undefined && <span>Размещено: {version.placed} · конфликтов: {version.hard_violations ?? 0} · штраф: {version.soft_penalty ?? 0}</span>}
          {version.warnings?.length ? <span className="warning">{version.warnings.join('; ')}</span> : null}
        </button>
      </li>)}
    </ol>}
    {current && <div className="scenario-history-actions" aria-label="Действия с выбранной версией">
      <p>Выбрана версия #{current.id}</p>
      <button type="button" className="quiet-button" disabled={!current.schedule_id} onClick={() => current.schedule_id && onOpen(current.schedule_id)}>Открыть расписание</button>
      <button type="button" className="quiet-button" disabled={!current.schedule_id} onClick={() => void exportVersion(current, 'json')}>Экспорт JSON</button>
      <button type="button" className="quiet-button" disabled={!current.schedule_id} onClick={() => void exportVersion(current, 'excel')}>Экспорт Excel</button>
      <button type="button" className="quiet-button" disabled={!current.schedule_id || current.complete === false || current.approved || approve.isPending} onClick={() => approve.mutate(current.id)}>{current.approved ? 'Утверждено' : 'Утвердить'}</button>
      <label>Название ответвления <input value={branchName} maxLength={120} onChange={(event) => setBranchName(event.target.value)} /></label>
      <button type="button" className="quiet-button" disabled={!branchName.trim() || fork.isPending} onClick={() => fork.mutate(current)}>{fork.isPending ? 'Создаём…' : 'Ответвить от версии'}</button>
      {approve.error && <p className="error" role="alert">Не удалось утвердить: {approve.error.message}</p>}
      {fork.error && <p className="error" role="alert">Не удалось создать ответвление: {fork.error.message}</p>}
      {exportError && <p className="error" role="alert">Не удалось экспортировать: {exportError}</p>}
    </div>}
    {selectedScheduleID && current?.schedule_id === selectedScheduleID && <p className="muted" role="status">Эта версия уже выбрана.</p>}
  </section>
}
