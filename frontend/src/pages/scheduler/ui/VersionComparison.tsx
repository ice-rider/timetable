import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  compareScenarioVersions,
  type VersionComparisonPlacement,
  type VersionComparisonViolation,
} from '@/entities/scenario/api/scenarios'
import type { ScenarioVersion } from '@/entities/scenario'

const CHANGES_PER_PAGE = 24

export function VersionComparison({
  scenarioID,
  versions,
  initialLeft,
  initialRight,
}: {
  scenarioID: number
  versions: ScenarioVersion[]
  initialLeft?: number
  initialRight?: number
}) {
  const saved = useMemo(
    () => versions.filter((version) => version.schedule_id !== undefined),
    [versions],
  )
  const [selection, setSelection] = useState<{
    scenarioID: number
    left?: number
    right?: number
  }>()
  const picked = selection?.scenarioID === scenarioID ? selection : undefined
  const selectedLeft = picked?.left ?? initialLeft
  const selectedRight = picked?.right ?? initialRight
  const left = saved.find((version) => version.id === selectedLeft)?.id ?? 0
  const right = saved.find((version) => version.id === selectedRight)?.id ?? 0
  const pairKey = `${scenarioID}:${left}:${right}`
  const [weekFilter, setWeekFilter] = useState<{ pairKey: string; value: number | 'all' }>()
  const week = weekFilter?.pairKey === pairKey ? weekFilter.value : 'all'
  const [overlay, setOverlay] = useState(false)
  const [grid, setGrid] = useState<{ pairKey: string; open: boolean }>()
  const [paging, setPaging] = useState<{ viewKey: string; page: number }>()
  const query = useQuery({
    queryKey: ['scenario-comparison', scenarioID, left, right],
    queryFn: ({ signal }) => compareScenarioVersions(scenarioID, left, right, signal),
    enabled: left > 0 && right > 0 && left !== right,
  })
  const activeWeekCycle = query.data?.week_parities?.find((entry) => entry.week === week)?.cycle
  const matchesWeek = (placement?: VersionComparisonPlacement) =>
    placement?.placed &&
    (week === 'all' ||
      (placement.weeks?.length
        ? placement.weeks.includes(week)
        : placement.parity === 'every' ||
          (activeWeekCycle !== undefined && placement.parity === activeWeekCycle)))
  const changes = query.data?.changes?.changes ?? []
  const filteredChanges =
    week === 'all' ? changes : changes.filter((c) => matchesWeek(c.before) || matchesWeek(c.after))
  const viewKey = `${pairKey}:${week}`
  const pageCount = Math.max(1, Math.ceil(filteredChanges.length / CHANGES_PER_PAGE))
  const page = Math.min(pageCount, paging?.viewKey === viewKey ? paging.page : 1)
  const first = (page - 1) * CHANGES_PER_PAGE
  const visible = filteredChanges.slice(first, first + CHANGES_PER_PAGE)
  const showGrid = grid?.pairKey === pairKey ? grid.open : changes.length <= CHANGES_PER_PAGE
  const label = (version: ScenarioVersion) =>
    `Версия ${version.id} · ${version.layer ?? version.kind}`
  const slot = (placement?: VersionComparisonPlacement) =>
    placement?.placed
      ? `День ${placement.day}, пара ${placement.period}, ${placement.parity ?? ''}; недели ${(placement.weeks ?? []).join(', ') || 'не указаны'}; кабинет ${placement.room_id ?? '—'}`
      : 'Не размещено'

  return (
    <section
      className="mt-3 rounded border border-slate-200 bg-white p-3"
      id="compare-versions"
      tabIndex={-1}
      aria-label="Сравнение версий расписания"
    >
      <h3 className="font-semibold">Сравнить версии</h3>
      <div className="mt-2 grid gap-2 md:grid-cols-2">
        <label>
          Слева
          <select
            className="ml-2 rounded border p-1"
            value={left}
            onChange={(event) =>
              setSelection({ scenarioID, left: Number(event.target.value), right })
            }
          >
            <option value={0}>Выберите версию</option>
            {saved.map((version) => (
              <option key={version.id} value={version.id}>
                {label(version)}
              </option>
            ))}
          </select>
        </label>
        <label>
          Справа
          <select
            className="ml-2 rounded border p-1"
            value={right}
            onChange={(event) =>
              setSelection({ scenarioID, left, right: Number(event.target.value) })
            }
          >
            <option value={0}>Выберите версию</option>
            {saved.map((version) => (
              <option key={version.id} value={version.id}>
                {label(version)}
              </option>
            ))}
          </select>
        </label>
      </div>
      {(selectedLeft && !left) || (selectedRight && !right) ? (
        <p role="status" className="mt-2 text-sm">
          Одна из версий из ссылки недоступна для сравнения. Выберите другую явно.
        </p>
      ) : null}
      {(!left || !right || left === right) && (
        <p role="status" className="mt-2 text-sm">
          Выберите две разные версии. Детали загрузятся после выбора.
        </p>
      )}
      {query.isPending && query.fetchStatus !== 'idle' && (
        <p role="status" className="mt-2 text-sm">
          Сравниваем…
        </p>
      )}
      {query.isError && (
        <p role="alert" className="mt-2 text-sm text-red-700">
          Не удалось сравнить версии: {query.error.message}
        </p>
      )}
      {query.data && (
        <>
          {!query.data.dataset_compatible || !query.data.calendar_compatible ? (
            <p role="alert" className="mt-2 text-sm text-amber-800">
              Сравнение недель недоступно:{' '}
              {query.data.compatibility_reason === 'incompatible_dataset_versions'
                ? 'версии используют разные наборы данных.'
                : 'календарные настройки обучения различаются.'}{' '}
              Номера недель между такими календарями не сопоставляются.
            </p>
          ) : (
            <>
              <p className="mt-2 text-sm" aria-label="Сводка изменений">
                + Добавлено: {query.data.changes?.added ?? 0} · − Удалено:{' '}
                {query.data.changes?.removed ?? 0} · ↔ Изменено: {query.data.changes?.changed ?? 0}{' '}
                · Нарушения: {query.data.left_metrics?.hard_violations ?? 0} →{' '}
                {query.data.right_metrics?.hard_violations ?? 0} · Оценка:{' '}
                {query.data.left_metrics?.soft_penalty ?? 0} →{' '}
                {query.data.right_metrics?.soft_penalty ?? 0}
              </p>
              <div className="mt-2 flex flex-wrap items-center gap-3 text-sm">
                <label>
                  Неделя источника
                  <select
                    className="ml-2 rounded border p-1"
                    value={week}
                    onChange={(event) =>
                      setWeekFilter({
                        pairKey,
                        value: event.target.value === 'all' ? 'all' : Number(event.target.value),
                      })
                    }
                  >
                    <option value="all">Все недели</option>
                    {(query.data.teaching_weeks ?? []).map((value) => (
                      <option key={value} value={value}>
                        {value}
                      </option>
                    ))}
                  </select>
                </label>
                <button
                  type="button"
                  className="rounded border px-2 py-1"
                  aria-pressed={showGrid}
                  onClick={() => setGrid({ pairKey, open: !showGrid })}
                >
                  {showGrid ? 'Скрыть сетку изменений' : 'Показать сетку изменений'}
                </button>
                {showGrid && (
                  <button
                    type="button"
                    className="rounded border px-2 py-1"
                    aria-pressed={overlay}
                    onClick={() => setOverlay((value) => !value)}
                  >
                    {overlay ? 'Скрыть наложение' : 'Показать наложение'}
                  </button>
                )}
                <span aria-label="Обозначения">↔ Изменено · + Добавлено · − Удалено</span>
              </div>
              {showGrid && (
                <div
                  className="mt-2 overflow-x-auto"
                  role="region"
                  aria-label="Синхронизированные сетки изменений"
                >
                  {pageCount > 1 && (
                    <p className="muted">Сетка показывает изменения с текущей страницы.</p>
                  )}
                  <table className="w-full border-collapse text-sm">
                    <thead>
                      <tr>
                        <th className="border p-2">Время</th>
                        <th className="border p-2">Версия слева</th>
                        <th className="border p-2">Версия справа</th>
                        {overlay && <th className="border p-2">Наложение изменений</th>}
                      </tr>
                    </thead>
                    <tbody>
                      {Array.from({ length: query.data.days ?? 0 }, (_, day) =>
                        Array.from({ length: query.data.periods_per_day ?? 0 }, (_, index) => ({
                          day,
                          period: index + 1,
                        })),
                      )
                        .flat()
                        .map(({ day, period }) => {
                          const at = (placement?: VersionComparisonPlacement) =>
                            placement?.day === day &&
                            placement.period === period &&
                            matchesWeek(placement)
                          const changes = visible.filter(
                            (change) => at(change.before) || at(change.after),
                          )
                          if (changes.length === 0) return null
                          const cell = (side: 'before' | 'after') =>
                            changes
                              .filter((change) => at(change[side]))
                              .map(
                                (change) =>
                                  `${change.kind === 'added' ? '+ Добавлено' : change.kind === 'removed' ? '− Удалено' : '↔ Изменено'} · #${change.lesson_id}`,
                              )
                              .join('; ')
                          return (
                            <tr key={`${day}-${period}`}>
                              <th className="border p-2">
                                День {day + 1}, пара {period}
                              </th>
                              <td className="border p-2">{cell('before') || '—'}</td>
                              <td className="border p-2">{cell('after') || '—'}</td>
                              {overlay && (
                                <td className="border p-2">
                                  {changes
                                    .map(
                                      (change) =>
                                        `↔ #${change.lesson_id}: ${change.fields?.join(', ') ?? change.kind}`,
                                    )
                                    .join('; ')}
                                </td>
                              )}
                            </tr>
                          )
                        })}
                    </tbody>
                  </table>
                </div>
              )}
              <ComparisonIssues
                key={`${pairKey}:left`}
                label="Сообщения слева"
                violations={query.data.left_metrics?.violations ?? []}
              />
              <ComparisonIssues
                key={`${pairKey}:right`}
                label="Сообщения справа"
                violations={query.data.right_metrics?.violations ?? []}
              />
              <div className="mt-2 overflow-x-auto">
                <table className="w-full border-collapse text-left text-sm">
                  <thead>
                    <tr>
                      <th className="border p-2">Изменение</th>
                      <th className="border p-2">Занятие</th>
                      <th className="border p-2">Слева</th>
                      <th className="border p-2">Справа</th>
                      <th className="border p-2">Поля</th>
                    </tr>
                  </thead>
                  <tbody>
                    {visible.map((change) => (
                      <tr key={change.lesson_id}>
                        <td className="border p-2">
                          {change.kind === 'added'
                            ? '+ Добавлено'
                            : change.kind === 'removed'
                              ? '− Удалено'
                              : '↔ Изменено'}
                        </td>
                        <td className="border p-2">{change.lesson_id}</td>
                        <td className="border p-2">{slot(change.before)}</td>
                        <td className="border p-2">{slot(change.after)}</td>
                        <td className="border p-2">{change.fields?.join(', ') ?? '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              {filteredChanges.length === 0 ? (
                <p className="mt-2 text-sm muted">Нет изменений для выбранной недели.</p>
              ) : (
                <nav
                  className="mt-2 flex flex-wrap items-center gap-2"
                  aria-label="Страницы изменений"
                >
                  <span role="status">
                    {first + 1}–{first + visible.length} из {filteredChanges.length}
                  </span>
                  {pageCount > 1 && (
                    <>
                      <button
                        type="button"
                        className="quiet-button"
                        disabled={page === 1}
                        onClick={() => setPaging({ viewKey, page: page - 1 })}
                      >
                        Предыдущие
                      </button>
                      <button
                        type="button"
                        className="quiet-button"
                        disabled={page === pageCount}
                        onClick={() => setPaging({ viewKey, page: page + 1 })}
                      >
                        Следующие
                      </button>
                    </>
                  )}
                </nav>
              )}
            </>
          )}
        </>
      )}
    </section>
  )
}

function ComparisonIssues({
  label,
  violations,
}: {
  label: string
  violations: VersionComparisonViolation[]
}) {
  const [open, setOpen] = useState(false)
  const [page, setPage] = useState(1)
  const offset = (page - 1) * CHANGES_PER_PAGE
  return (
    <details className="mt-2 text-sm" onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary>
        {label} ({violations.length})
      </summary>
      {open && (
        <>
          {violations.length > 0 ? (
            <ul className="mt-1 list-disc pl-5">
              {violations.slice(offset, offset + CHANGES_PER_PAGE).map((item, index) => (
                <li key={offset + index}>
                  {item.rule}: {item.message}
                  {item.lesson_ids.length ? ` · занятия ${item.lesson_ids.join(', ')}` : ''}
                </li>
              ))}
            </ul>
          ) : (
            <p className="muted">Сообщений нет.</p>
          )}
          {violations.length > CHANGES_PER_PAGE && (
            <div className="mt-2 flex flex-wrap items-center gap-2">
              <span role="status">
                {offset + 1}–{Math.min(offset + CHANGES_PER_PAGE, violations.length)} из{' '}
                {violations.length}
              </span>
              <button
                type="button"
                className="quiet-button"
                disabled={page === 1}
                onClick={() => setPage(page - 1)}
              >
                Предыдущие
              </button>
              <button
                type="button"
                className="quiet-button"
                disabled={offset + CHANGES_PER_PAGE >= violations.length}
                onClick={() => setPage(page + 1)}
              >
                Следующие
              </button>
            </div>
          )}
        </>
      )}
    </details>
  )
}
