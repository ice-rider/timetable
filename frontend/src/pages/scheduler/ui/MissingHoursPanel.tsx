import { useMemo, useState } from 'react'
import type {
  MissingDiagnosticItem,
  MissingDiagnostics,
  MissingReasonCode,
  Schedule,
} from '@/entities/schedule'
import './MissingHoursPanel.css'

const REASONS: Record<
  MissingReasonCode,
  { label: string; kind: 'static' | 'observed' | 'unknown' }
> = {
  room_domain_empty: { label: 'Нет подходящей аудитории', kind: 'static' },
  slot_domain_empty: { label: 'Нет допустимой пары', kind: 'static' },
  blocked_observed: { label: 'Занято в этом варианте', kind: 'observed' },
  search_cutoff: { label: 'Поиск остановился', kind: 'observed' },
  missing_room: { label: 'Не назначена аудитория', kind: 'observed' },
  external_pe_reconciliation: {
    label: 'Внешняя ОФП есть: часы требуют сверки и не зачтены; вторая пара не создаётся',
    kind: 'observed',
  },
  series_shortfall: { label: 'Недобор по нагрузке курса', kind: 'unknown' },
  unknown: { label: 'Причина не зафиксирована', kind: 'unknown' },
}

const LAYERS: Record<NonNullable<Schedule['layer']>, string> = {
  full_time: 'V1 · очная',
  full_time_part_time: 'V2 · очная и очно-заочная',
  all_forms: 'V3 · все формы',
}

const LESSON_KINDS: Record<string, string> = {
  lecture: 'Лекция',
  practice: 'Практика',
  lab: 'Лабораторная',
  seminar: 'Семинар',
  consultation: 'Консультация',
  physical_education: 'Физкультура',
  exam: 'Экзамен',
  curator: 'Кураторский час',
  internship: 'Практика',
}

const PAGE_SIZE = 24
const format = new Intl.NumberFormat('ru-RU')

function audienceLabel(item: MissingDiagnosticItem) {
  return (item.audience_members ?? []).map(({ group, division, part }) =>
    part == null ? group : `${group}, подгруппа ${part}${division ? ` (${division})` : ''}`,
  )
}

function searchable(value: string) {
  return value.normalize('NFKC').toLocaleLowerCase('ru-RU').replace(/ё/g, 'е')
}

function DiagnosticRow({ item }: { item: MissingDiagnosticItem }) {
  const reason = REASONS[item.reason_code] ?? REASONS.unknown
  const audience = audienceLabel(item)
  const teachers = item.teacher_names?.filter(Boolean) ?? []
  const source =
    item.source_status === 'recorded' && item.source_file
      ? `${item.source_file}${item.source_row ? `, строка ${item.source_row}` : ''}`
      : 'Исходный файл и строка не зафиксированы'
  return (
    <li className="missing-entry">
      <div className="missing-entry__heading">
        <div>
          <p className="missing-entry__subject">{item.discipline || 'Дисциплина не указана'}</p>
          <p className="missing-entry__kind">
            {LESSON_KINDS[item.kind] ?? (item.kind || 'Вид занятия не указан')}
            {item.scope === 'series'
              ? ' · нагрузка курса'
              : item.lesson_id
                ? ` · блок №${item.lesson_id}`
                : ' · учебный блок'}
          </p>
        </div>
        <strong className="missing-entry__hours">{format.format(item.missing_hours)} ак. ч.</strong>
      </div>
      <dl className="missing-entry__meta">
        <div>
          <dt>{audience.length > 1 ? 'Группы / подгруппы' : 'Группа / подгруппа'}</dt>
          <dd>{audience.join('; ') || 'Не указана'}</dd>
        </div>
        <div>
          <dt>Преподаватель</dt>
          <dd>{teachers.join(', ') || 'Не указан'}</dd>
        </div>
      </dl>
      <div className="missing-entry__reason" data-kind={reason.kind}>
        <b>{reason.label}</b>
        {item.reason && item.reason !== reason.label && <p>{item.reason}</p>}
      </div>
      <p className="missing-entry__source">{source}</p>
    </li>
  )
}

interface Props {
  breakdown?: MissingDiagnostics
  missingHours?: number
  layer?: Schedule['layer']
  calendarsConfirmed?: boolean
  warnings?: string[]
  violations?: Schedule['violations']
  preview?: boolean
}

export function MissingHoursPanel({
  breakdown,
  missingHours,
  layer,
  calendarsConfirmed,
  warnings,
  violations,
  preview,
}: Props) {
  const [filter, setFilter] = useState<MissingReasonCode | 'all'>('all')
  const [query, setQuery] = useState('')
  const [limit, setLimit] = useState(PAGE_SIZE)
  const items = useMemo(() => breakdown?.items ?? [], [breakdown])
  const filtered = useMemo(() => {
    const needle = searchable(query.trim())
    return items.filter((item) => {
      if (filter !== 'all' && item.reason_code !== filter) return false
      if (!needle) return true
      const haystack = [
        item.discipline,
        item.kind,
        LESSON_KINDS[item.kind],
        ...audienceLabel(item),
        ...(item.teacher_names ?? []),
        item.lesson_id,
      ]
      return searchable(haystack.filter(Boolean).join(' ')).includes(needle)
    })
  }, [items, query, filter])
  const total = missingHours ?? breakdown?.total_hours
  const identified = items.reduce((n, item) => n + item.missing_hours, 0)
  const discrepancy = typeof total === 'number' ? total - identified : 0
  const resolvedLayer = breakdown?.layer ?? layer
  const layerLabel = resolvedLayer ? LAYERS[resolvedLayer] : ''
  const categories = Object.keys(REASONS).filter((key) =>
    items.some((item) => item.reason_code === key),
  ) as MissingReasonCode[]
  const distinctWarnings = [...new Set(warnings ?? [])]
  const otherViolations =
    violations?.filter((violation) => !breakdown || violation.rule !== 'H7') ?? []
  const otherCount = distinctWarnings.length + otherViolations.length
  const hasIssues = Boolean(otherCount || calendarsConfirmed === false)

  if (!hasIssues && (total === undefined || total === 0) && items.length === 0) return null

  return (
    <section
      id={preview ? undefined : 'missing-hours-panel'}
      className="panel missing-panel"
      aria-label="Диагностика расчёта"
    >
      <div className="missing-panel__header">
        <div>
          <span className="eyebrow">ДИАГНОСТИКА РАСЧЁТА</span>
          <h3>
            {total && total > 0
              ? `Не удалось разместить ${format.format(total)} ак. ч.`
              : total === 0
                ? 'Недобора часов нет'
                : 'Проверка расписания'}
          </h3>
          <p>
            {preview ? 'По этому предпросмотру' : 'По этому варианту расписания'}
            {layerLabel && ` · ${layerLabel}`}
          </p>
        </div>
        {!!breakdown && (
          <span className="missing-panel__count">
            Строк детализации: {format.format(items.length)}
          </span>
        )}
      </div>
      {calendarsConfirmed === false && (
        <p className="warning">
          Календари групп не подтверждены. Это черновик, его пока нельзя утверждать.
        </p>
      )}
      {!breakdown && (total ?? 0) > 0 && (
        <p className="missing-panel__notice">
          Сохранён общий недобор. Детализация по занятиям и причинам для этого варианта недоступна.
        </p>
      )}
      {breakdown && discrepancy > 0 && (
        <p className="missing-panel__notice">
          {format.format(discrepancy)} ак. ч. из общего недобора не удалось связать с отдельными
          строками нагрузки.
        </p>
      )}
      {breakdown && discrepancy < 0 && (
        <p className="missing-panel__notice">
          Сумма строк не совпадает с общей оценкой. Общее число выше взято из расчёта, а не из
          списка.
        </p>
      )}
      {items.length > 0 && (
        <>
          <div className="missing-panel__filters">
            <label>
              Поиск по группе, предмету или преподавателю
              <input
                type="search"
                placeholder="Например, математика"
                value={query}
                onChange={(event) => {
                  setQuery(event.target.value)
                  setLimit(PAGE_SIZE)
                }}
              />
            </label>
            <label>
              Причина
              <select
                value={filter}
                onChange={(event) => {
                  setFilter(event.target.value as MissingReasonCode | 'all')
                  setLimit(PAGE_SIZE)
                }}
              >
                <option value="all">Все причины</option>
                {categories.map((key) => (
                  <option key={key} value={key}>
                    {REASONS[key].label}
                  </option>
                ))}
              </select>
            </label>
          </div>
          <p role="status" className="missing-panel__result">
            {filtered.length === 0
              ? 'По этим условиям ничего не найдено.'
              : `Показано ${format.format(Math.min(limit, filtered.length))} из ${format.format(filtered.length)}`}
          </p>
          {filtered.length > 0 && (
            <ul className="missing-panel__list">
              {filtered.slice(0, limit).map((item) => (
                <DiagnosticRow
                  key={`${item.scope}-${item.lesson_id ?? item.item_id}`}
                  item={item}
                />
              ))}
            </ul>
          )}
          {filtered.length > limit && (
            <button
              type="button"
              className="quiet-button"
              onClick={() => setLimit((size) => size + PAGE_SIZE)}
            >
              Показать ещё {Math.min(PAGE_SIZE, filtered.length - limit)}
            </button>
          )}
        </>
      )}
      {otherCount > 0 && (
        <details className="missing-panel__warnings">
          <summary>Другие предупреждения и ограничения ({otherCount})</summary>
          <ul>
            {distinctWarnings.map((warning, index) => (
              <li key={`w${index}`}>{warning}</li>
            ))}
            {otherViolations.map((violation, index) => (
              <li key={`v${index}`}>{violation.message}</li>
            ))}
          </ul>
        </details>
      )}
    </section>
  )
}
