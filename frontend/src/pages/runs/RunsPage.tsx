import { useState, type FormEvent, type ReactNode } from 'react'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams, useSearchParams } from 'react-router'
import { getCurrentUser, type User } from '@/entities/session'
import { SOFT_CRITERIA } from '@/entities/weight-profile'
import { ApiError } from '@/shared/api'
import { LoginPanel } from '@/pages/scheduler/ui/LoginPanel'
import { getRun, listRuns, type Run, type RunActor, type RunEvent, type RunsFilter } from './api'
import './runs.css'

const unknown = 'Не зафиксировано'
const statusLabels: Record<string, string> = {
  queued: 'В очереди',
  running: 'Выполняется',
  completed: 'Завершён',
  cancelled: 'Остановлен',
  failed: 'Завершился ошибкой',
  interrupted: 'Прерван',
}
const layerLabels: Record<string, string> = {
  full_time: 'V1 · Очная',
  full_time_part_time: 'V2 · Очно-заочная',
  all_forms: 'V3 · Заочная',
}
const eventLabels: Record<string, string> = {
  queued: 'Задание принято',
  started: 'Расчёт начат',
  created: 'Создана попытка',
  run_created: 'Создана попытка',
  run_started: 'Расчёт начат',
  start: 'Расчёт начат',
  job_started: 'Расчёт начат',
  stop: 'Запрошена остановка',
  stopped: 'Запрошена остановка',
  stop_requested: 'Запрошена остановка',
  job_stop: 'Запрошена остановка',
  run_stopped: 'Расчёт остановлен',
  continued: 'Продолжено новой попыткой',
  continuation: 'Продолжено новой попыткой',
  run_continued: 'Продолжено новой попыткой',
  continue: 'Продолжено новой попыткой',
  completed: 'Расчёт завершён',
  finished: 'Расчёт завершён',
  run_finished: 'Расчёт завершён',
  cancelled: 'Расчёт остановлен',
  failed: 'Ошибка расчёта',
  layer_saved: 'Слой зафиксирован',
  layer_advanced: 'Слой зафиксирован',
  layer_finalized: 'Слой зафиксирован',
  preview_pinned: 'Закреплён предпросмотр',
  preview: 'Закреплён предпросмотр',
  manual_edit: 'Сохранена ручная правка',
  manual_commit: 'Черновик зафиксирован новой версией',
  restored: 'Состояние восстановлено в новой версии',
  draft_move: 'Перенос в черновике',
  draft_undo: 'Отменён перенос в черновике',
  draft_redo: 'Восстановлен перенос в черновике',
  draft_reject: 'Черновик отклонён',
  draft_commit: 'Черновик зафиксирован новой версией',
  approved: 'Утверждено (не публикация)',
  version_approved: 'Версия утверждена (не публикация)',
  published: 'Расписание опубликовано',
  schedule_published: 'Расписание опубликовано',
  forked: 'Создано ответвление',
  scenario_forked: 'Создано ответвление',
}
const criterionLabels = new Map<string, string>(SOFT_CRITERIA.map(({ key, title }) => [key, title]))
const fmtNumber = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 3 })

function numberLabel(value?: number) {
  return typeof value === 'number' && Number.isFinite(value) ? fmtNumber.format(value) : unknown
}

function dateLabel(value?: string) {
  if (!value) return unknown
  const date = new Date(value)
  return Number.isNaN(date.valueOf()) ? unknown : date.toLocaleString('ru-RU')
}

function Time({ value }: { value?: string }) {
  const text = dateLabel(value)
  return value && text !== unknown ? <time dateTime={value}>{text}</time> : <span>{text}</span>
}

function actorLabel(actor?: RunActor) {
  if (!actor) return unknown
  const role =
    actor.type === 'human'
      ? 'Человек'
      : actor.type === 'agent'
        ? 'ИИ-агент'
        : actor.type === 'system'
          ? 'Система'
          : 'Тип автора неизвестен'
  return `${role}${actor.display_name || actor.id ? ` · ${actor.display_name || actor.id}` : ''}`
}

function levelLabel(layer?: string) {
  return (layer && layerLabels[layer]) || unknown
}

function stateLabel(status: string) {
  return statusLabels[status] ?? 'Неизвестный статус'
}

function approvalLabel(state: Run['approval_state']) {
  return state === 'approved'
    ? 'Утверждена'
    : state === 'draft'
      ? 'Не утверждена'
      : state === 'not_applicable'
        ? 'Нет версии для утверждения'
        : unknown
}

function durationLabel(run: Run) {
  if (run.time_mode === 'until_stopped') return 'До ручной остановки'
  if (run.time_mode === 'duration')
    return run.duration_seconds !== undefined
      ? `${numberLabel(run.duration_seconds)} сек.`
      : 'Ограниченный поиск; длительность не зафиксирована'
  return unknown
}

function runHref(id: string, scenarioID?: number) {
  return `/runs/${encodeURIComponent(id)}${scenarioID ? `?scenario_id=${scenarioID}` : ''}`
}

function savedHref(scheduleID: number) {
  return `/vizualize-timetable?schedule_id=${scheduleID}`
}

function positiveID(value: string) {
  const id = Number(value)
  return /^[1-9]\d*$/.test(value) && Number.isSafeInteger(id) ? id : undefined
}

function scenarioOwner(run: Run) {
  // Ownership and writeability are determined by the server, not display names.
  return Boolean(run.scenario_id && run.can_manage === true)
}

function reviewHref(
  scenarioID: number,
  options: {
    scheduleID?: number
    versionID?: number
    left?: number
    right?: number
    anchor?: string
    previewJobID?: string
    previewRevision?: string
  } = {},
) {
  const query = new URLSearchParams({ scenario_id: String(scenarioID) })
  if (options.scheduleID) query.set('schedule_id', String(options.scheduleID))
  if (options.versionID) query.set('history_version_id', String(options.versionID))
  if (options.previewJobID && options.previewRevision) {
    query.set('preview_job', options.previewJobID)
    query.set('preview_revision', options.previewRevision)
  }
  if (options.left && options.right) {
    query.set('compare_left', String(options.left))
    query.set('compare_right', String(options.right))
  }
  return `/make-timetable/review?${query}${options.anchor ? `#${options.anchor}` : ''}`
}

function SectionHeading({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <header className="runs-heading">
      <div>
        <p className="eyebrow">ПЛАНИРОВАНИЕ · ЖУРНАЛ</p>
        <h1>{title}</h1>
      </div>
      {children}
    </header>
  )
}

export function RunsPage() {
  const { runID } = useParams()
  const client = useQueryClient()
  const account = useQuery({
    queryKey: ['current-user'],
    queryFn: ({ signal }) => getCurrentUser(signal),
    retry: false,
  })
  if (account.isPending) return <p role="status">Проверяем сессию…</p>
  if (account.error instanceof ApiError && account.error.status === 401) {
    return <LoginPanel onLogin={(user) => client.setQueryData(['current-user'], user)} />
  }
  if (account.isError)
    return (
      <section className="runs-panel">
        <h1>Не удалось открыть журнал запусков</h1>
        <p className="error" role="alert">
          {account.error.message}
        </p>
        <button
          className="quiet-button"
          type="button"
          disabled={account.isFetching}
          onClick={() => void account.refetch()}
        >
          Повторить вход в журнал
        </button>
      </section>
    )
  if (account.data.role !== 'admin')
    return (
      <section className="runs-panel">
        <h1>Журнал доступен администраторам</h1>
        <p>
          Текущая роль не позволяет читать журнал. Просмотр расписания доступен отдельно, если у вас
          есть ссылка.
        </p>
        <Link to="/vizualize-timetable">К визуализатору</Link>
      </section>
    )
  return runID ? <RunDetails id={runID} user={account.data} /> : <RunList user={account.data} />
}

function RunList({ user }: { user: User }) {
  const [params, setParams] = useSearchParams()
  const rawScenario = params.get('scenario_id') ?? ''
  const scenarioID = positiveID(rawScenario)
  const [field, setField] = useState<{ route: string; value: string }>()
  const text = field?.route === rawScenario ? field.value : rawScenario
  const filter: RunsFilter = { scenarioID }
  const records = useInfiniteQuery({
    queryKey: ['runs', user.id, scenarioID],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam, signal }) => listRuns(filter, pageParam, signal),
    getNextPageParam: (last, _all, previous) =>
      last.next_before && last.next_before !== previous ? last.next_before : undefined,
    enabled: !rawScenario || scenarioID !== undefined,
    retry: false,
  })
  const runs = [
    ...new Map(
      (records.data?.pages ?? []).flatMap(({ runs }) => runs.map((run) => [run.id, run] as const)),
    ).values(),
  ]

  function apply(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const value = text.trim()
    if (value && !positiveID(value)) return
    setField(undefined)
    setParams(value ? { scenario_id: value } : {})
  }

  return (
    <div className="runs-page">
      <SectionHeading title="Запуски">
        <Link to="/make-timetable">К планированию</Link>
      </SectionHeading>
      <p>
        Каждая строка — отдельная серверная попытка, а не сохранённая версия расписания. Продолжение
        имеет собственный идентификатор и ссылается на прежнюю попытку.
      </p>
      <section className="runs-panel">
        <form className="runs-filter" onSubmit={apply}>
          <label>
            Номер сценария{' '}
            <input
              inputMode="numeric"
              value={text}
              placeholder="Все сценарии"
              onChange={(event) => setField({ route: rawScenario, value: event.target.value })}
            />
          </label>
          <button
            type="submit"
            className="quiet-button"
            disabled={Boolean(text.trim() && !positiveID(text.trim()))}
          >
            Найти запуски
          </button>
          {(rawScenario || text) && (
            <button
              type="button"
              className="quiet-button"
              onClick={() => {
                setParams({})
                setField(undefined)
              }}
            >
              Сбросить фильтр
            </button>
          )}
          <button
            type="button"
            className="quiet-button"
            disabled={records.isFetching || Boolean(rawScenario && !scenarioID)}
            onClick={() => void records.refetch()}
          >
            Обновить список
          </button>
        </form>
        {((rawScenario && !scenarioID) || (text.trim() && !positiveID(text.trim()))) && (
          <p className="warning" role="status">
            Введите положительный целый номер сценария.
          </p>
        )}
        {records.isPending && records.fetchStatus === 'fetching' && (
          <p role="status">Загружаем запуски…</p>
        )}
        {records.isError && (
          <p className="error" role="alert">
            Не удалось загрузить запуски: {records.error.message}
          </p>
        )}
        {records.isError && !records.isFetchNextPageError && (
          <button
            type="button"
            className="quiet-button"
            disabled={records.isFetching}
            onClick={() => void records.refetch()}
          >
            Повторить загрузку
          </button>
        )}
        {records.isSuccess && !runs.length && (
          <p>В журнале нет попыток{scenarioID ? ' для этого сценария' : ''}.</p>
        )}
        {runs.length > 0 && (
          <ul className="run-cards" aria-label="Попытки генерации">
            {runs.map((run) => (
              <li key={run.id} className="run-card">
                <h2>
                  <Link to={runHref(run.id, scenarioID)}>{run.name || 'Попытка без названия'}</Link>
                </h2>
                <span className="run-status">{stateLabel(run.status)}</span>
                <p>
                  Задание <code>{run.id}</code>
                  {run.attempt !== undefined ? ` · попытка ${run.attempt}` : ''}
                </p>
                <p>
                  {run.scenario_id
                    ? `Сценарий №${run.scenario_id}${run.scenario_name ? ` · ${run.scenario_name}` : ''}`
                    : 'Сценарий не зафиксирован'}{' '}
                  · {levelLabel(run.layer)}
                </p>
                <p>
                  Запуск: {actorLabel(run.initiator)} · <Time value={run.created_at} />
                </p>
                {run.continuation_of && (
                  <p>
                    Продолжение{' '}
                    <Link to={runHref(run.continuation_of, scenarioID)}>{run.continuation_of}</Link>
                  </p>
                )}
              </li>
            ))}
          </ul>
        )}
        {(records.hasNextPage || records.isFetchNextPageError) && (
          <button
            type="button"
            className="quiet-button"
            disabled={records.isFetchingNextPage}
            onClick={() => void records.fetchNextPage()}
          >
            {records.isFetchingNextPage
              ? 'Загружаем…'
              : records.isFetchNextPageError
                ? 'Повторить загрузку следующих попыток'
                : 'Показать более ранние попытки'}
          </button>
        )}
      </section>
    </div>
  )
}

function RunDetails({ id, user }: { id: string; user: User }) {
  const [params] = useSearchParams()
  const scenarioFilter = positiveID(params.get('scenario_id') ?? '')
  const listHref = scenarioFilter ? `/runs?scenario_id=${scenarioFilter}` : '/runs'
  const detail = useQuery({
    queryKey: ['run', user.id, id],
    queryFn: ({ signal }) => getRun(id, signal),
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.run.status === 'queued' || query.state.data?.run.status === 'running'
        ? 3500
        : false,
  })
  const [history, setHistory] = useState<{ runID: string; events: RunEvent[]; next?: string }>()
  const matchingHistory = history?.runID === id ? history : undefined
  const olderCursor = matchingHistory ? matchingHistory.next : detail.data?.next_events_before
  const older = useMutation({
    mutationFn: ({ runID, cursor }: { runID: string; cursor: string }) =>
      getRun(runID, undefined, cursor),
    onSuccess: (page, { runID }) => {
      setHistory((previous) => ({
        runID,
        events: [...page.events, ...(previous?.runID === runID ? previous.events : [])],
        next: page.next_events_before,
      }))
    },
  })
  const run = detail.data?.run
  const events = [
    ...new Map<string, RunEvent>(
      [...(matchingHistory?.events ?? []), ...(detail.data?.events ?? [])].map((event) => [
        event.id,
        event,
      ]),
    ).values(),
  ].sort((a, b) => Date.parse(a.at) - Date.parse(b.at) || a.id.localeCompare(b.id))
  const ownScenario = run ? scenarioOwner(run) : false

  return (
    <div className="runs-page">
      <SectionHeading title={run?.name || 'Попытка генерации'}>
        <Link to={listHref}>К списку запусков</Link>
      </SectionHeading>
      {detail.isPending && <p role="status">Загружаем попытку и события…</p>}
      {detail.isError && (
        <section className="runs-panel">
          <p className="error" role="alert">
            Не удалось открыть попытку: {detail.error.message}
          </p>
          <button
            type="button"
            className="quiet-button"
            disabled={detail.isFetching}
            onClick={() => void detail.refetch()}
          >
            Повторить загрузку попытки
          </button>
        </section>
      )}
      {run && (
        <>
          <section className="runs-panel" aria-labelledby="run-details-title">
            <h2 id="run-details-title">
              Попытка <span className="run-status">{stateLabel(run.status)}</span>
            </h2>
            <dl className="run-facts">
              <Fact label="Задание">
                <code>{run.id}</code>
              </Fact>
              <Fact label="Номер попытки">{numberLabel(run.attempt)}</Fact>
              <Fact label="Сценарий">
                {run.scenario_id
                  ? `№${run.scenario_id}${run.scenario_name ? ` · ${run.scenario_name}` : ''}`
                  : unknown}
              </Fact>
              <Fact label="Слой">{levelLabel(run.layer)}</Fact>
              <Fact label="Владелец сценария">{actorLabel(run.owner)}</Fact>
              <Fact label="Кто запустил">{actorLabel(run.initiator)}</Fact>
              <Fact label="Кто остановил">{actorLabel(run.stopper)}</Fact>
              <Fact label="Создано">
                <Time value={run.created_at} />
              </Fact>
              <Fact label="Старт">
                <Time value={run.started_at} />
              </Fact>
              <Fact label="Завершение">
                <Time value={run.finished_at} />
              </Fact>
              <Fact label="Время поиска">{durationLabel(run)}</Fact>
              <Fact label="Предыдущая попытка">
                {run.continuation_of ? (
                  <Link to={runHref(run.continuation_of, scenarioFilter)}>
                    {run.continuation_of}
                  </Link>
                ) : (
                  'Связь не зафиксирована'
                )}
              </Fact>
            </dl>
          </section>
          <Inputs run={run} />
          <section className="runs-panel" aria-labelledby="run-result-title">
            <h2 id="run-result-title">Результат</h2>
            <dl className="run-facts">
              <Fact label="Версия">
                {run.result_version_id ? `№${run.result_version_id}` : unknown}
              </Fact>
              <Fact label="Утверждение версии">{approvalLabel(run.approval_state)}</Fact>
              <Fact label="Публикация">
                {events.some(
                  (event) => event.kind === 'published' || event.kind === 'schedule_published',
                )
                  ? 'Есть отдельная запись о публикации в хронологии'
                  : 'Отдельной записи о публикации в этом журнале нет'}
              </Fact>
              {run.outcome && (
                <>
                  <Fact label="Размещено">
                    {numberLabel(run.outcome.placed)} из {numberLabel(run.outcome.lessons)}
                  </Fact>
                  <Fact label="Жёстких конфликтов">{numberLabel(run.outcome.hard_violations)}</Fact>
                  <Fact label="Штраф мягких критериев">
                    {numberLabel(run.outcome.soft_penalty)}
                  </Fact>
                  <Fact label="Готовность проверки">
                    {run.outcome.ready === true
                      ? 'Готов'
                      : run.outcome.ready === false
                        ? 'Требует проверки'
                        : unknown}
                  </Fact>
                </>
              )}
            </dl>
            {!run.outcome && <p>Метрики результата не зафиксированы.</p>}
            <nav className="run-links" aria-label="Ссылки на результат попытки">
              {run.schedule_id && (
                <Link to={savedHref(run.schedule_id)}>Открыть результат только для просмотра</Link>
              )}
              {run.parent_schedule_id && (
                <Link to={savedHref(run.parent_schedule_id)}>Открыть исходное расписание</Link>
              )}
              {ownScenario && run.scenario_id && (
                <>
                  <Link
                    to={reviewHref(run.scenario_id, {
                      scheduleID: run.schedule_id,
                      versionID: run.result_version_id,
                      anchor: 'scenario-history-title',
                    })}
                  >
                    История, ответвление и восстановление
                  </Link>
                  <Link to={reviewHref(run.scenario_id, { anchor: 'compare-versions' })}>
                    Сравнить сохранённые версии
                  </Link>
                </>
              )}
            </nav>
            {run.scenario_id && !ownScenario && (
              <p>
                Для сценария другого владельца журнал и расписания доступны только для просмотра.
                Изменения и ответвление здесь недоступны.
              </p>
            )}
          </section>
          <section className="runs-panel" aria-labelledby="run-timeline-title">
            <h2 id="run-timeline-title">Хронология действий</h2>
            <p>
              Время показано в часовом поясе браузера. Технические опросы и промежуточные сохранения
              поиска не показаны как действия пользователя.
            </p>
            {detail.data?.events_truncated && !detail.data.next_events_before && (
              <p className="warning" role="status">
                Показаны только последние события: более ранние записи не вошли в ответ.
              </p>
            )}
            {olderCursor && (
              <button
                type="button"
                className="quiet-button"
                disabled={older.isPending}
                onClick={() => older.mutate({ runID: id, cursor: olderCursor })}
              >
                {older.isPending ? 'Загружаем ранние события…' : 'Показать более ранние события'}
              </button>
            )}
            {older.isError && (
              <p className="error" role="alert">
                Ранние события недоступны: {older.error.message}
              </p>
            )}
            {events.length ? (
              <ol className="run-timeline">
                {events.map((event) => (
                  <TimelineEvent
                    key={event.id}
                    event={event}
                    run={run}
                    ownScenario={ownScenario}
                    scenarioFilter={scenarioFilter}
                  />
                ))}
              </ol>
            ) : (
              <p>События этой попытки не зафиксированы.</p>
            )}
          </section>
        </>
      )}
    </div>
  )
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <dt>{label}</dt>
      <dd>{children}</dd>
    </div>
  )
}

function Inputs({ run }: { run: Run }) {
  return (
    <section className="runs-panel" id="run-inputs" aria-labelledby="run-inputs-title">
      <h2 id="run-inputs-title">Исходные данные попытки</h2>
      <p>
        Показаны только сведения из снимка запуска. Текущие данные и профиль не подставляются за
        старые значения.
      </p>
      <dl className="run-facts">
        <Fact label="Версия набора">
          {run.dataset
            ? `№${run.dataset.id}${run.dataset.name ? ` · ${run.dataset.name}` : ''}`
            : unknown}
        </Fact>
        <Fact label="Учебный период">{run.dataset?.academic_period || unknown}</Fact>
        <Fact label="Профиль">
          {run.weight_profile_name ||
            (run.weight_profile_id
              ? `№${run.weight_profile_id}, название не зафиксировано`
              : unknown)}
        </Fact>
        <Fact label="Начальное зерно">
          {run.seed_exact && /^\d+$/.test(run.seed_exact) ? (
            <code>{run.seed_exact}</code>
          ) : Number.isSafeInteger(run.seed) ? (
            numberLabel(run.seed)
          ) : (
            unknown
          )}
        </Fact>
        {run.dataset?.summary && (
          <>
            <Fact label="Групп">{numberLabel(run.dataset.summary.groups)}</Fact>
            <Fact label="Преподавателей">{numberLabel(run.dataset.summary.teachers)}</Fact>
            <Fact label="Аудиторий">{numberLabel(run.dataset.summary.rooms)}</Fact>
            <Fact label="Позиций нагрузки">
              {numberLabel(run.dataset.summary.curriculum_items)}
            </Fact>
            <Fact label="Занятий в снимке">{numberLabel(run.dataset.summary.lessons)}</Fact>
          </>
        )}
      </dl>
      {run.dataset && !run.dataset.summary && <p>Состав нагрузки этого снимка не зафиксирован.</p>}
      <h3>Эффективные веса</h3>
      {run.effective_weights === undefined || run.effective_weights === null ? (
        <p>Веса этой попытки не зафиксированы.</p>
      ) : Object.keys(run.effective_weights).length ? (
        <dl className="run-facts">
          {Object.entries(run.effective_weights)
            .sort(([a], [b]) =>
              (criterionLabels.get(a) ?? a).localeCompare(criterionLabels.get(b) ?? b, 'ru'),
            )
            .map(([key, weight]) => (
              <Fact key={key} label={criterionLabels.get(key) ?? key}>
                {numberLabel(weight)}
              </Fact>
            ))}
        </dl>
      ) : (
        <p>Сохранён пустой набор весов.</p>
      )}
    </section>
  )
}

function TimelineEvent({
  event,
  run,
  ownScenario,
  scenarioFilter,
}: {
  event: RunEvent
  run: Run
  ownScenario: boolean
  scenarioFilter?: number
}) {
  const inScenario = Boolean(
    ownScenario && run.scenario_id && (!event.scenario_id || event.scenario_id === run.scenario_id),
  )
  const compare = Boolean(
    inScenario &&
    event.before_version_id &&
    event.after_version_id &&
    event.before_version_id !== event.after_version_id,
  )
  const previewJobID =
    typeof event.details?.preview_job_id === 'string' &&
    /^[0-9a-f]{32}$/.test(event.details.preview_job_id)
      ? event.details.preview_job_id
      : undefined
  const previewRevision =
    typeof event.details?.best_revision === 'string' &&
    /^[0-9a-f]{64}$/.test(event.details.best_revision)
      ? event.details.best_revision
      : undefined
  const label = eventLabels[event.kind] ?? 'Действие без знакомого типа'
  return (
    <li>
      <h3>{label}</h3>
      <p>
        <Time value={event.at} /> · {actorLabel(event.actor)}
      </p>
      {event.before_version_id !== undefined || event.after_version_id !== undefined ? (
        <p>
          Версия: {event.before_version_id ? `№${event.before_version_id}` : unknown} →{' '}
          {event.after_version_id ? `№${event.after_version_id}` : unknown}.
        </p>
      ) : null}
      {event.draft_revision !== undefined && <p>Ревизия черновика: {event.draft_revision}.</p>}
      {typeof event.details?.change_count === 'number' && (
        <p>Изменений: {numberLabel(event.details.change_count)}.</p>
      )}
      {typeof event.details?.restored_from_version_id === 'number' && (
        <p>Восстановлено из версии №{event.details.restored_from_version_id}.</p>
      )}
      <div className="run-links">
        {event.before_schedule_id && (
          <Link to={savedHref(event.before_schedule_id)}>Расписание до действия</Link>
        )}
        {event.after_schedule_id && (
          <Link to={savedHref(event.after_schedule_id)}>Расписание после действия</Link>
        )}
        {compare && (
          <Link
            to={reviewHref(run.scenario_id!, {
              left: event.before_version_id,
              right: event.after_version_id,
              anchor: 'compare-versions',
            })}
          >
            Сравнить версии до и после
          </Link>
        )}
        {inScenario && previewJobID && previewRevision && (
          <Link
            to={reviewHref(run.scenario_id!, {
              previewJobID,
              previewRevision,
              versionID: event.after_version_id,
            })}
          >
            Открыть закреплённый предпросмотр
          </Link>
        )}
        {event.job_id && event.job_id !== run.id && (
          <Link to={runHref(event.job_id, scenarioFilter)}>Открыть связанную попытку</Link>
        )}
      </div>
    </li>
  )
}
