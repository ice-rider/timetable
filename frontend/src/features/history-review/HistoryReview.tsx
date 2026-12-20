import { useMemo, useRef, useState, type ChangeEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  listHistoryMatches,
  listHistorySources,
  historyCandidateID,
  saveHistoryDecision,
  uploadHistoryWorkbook,
  type HistoryCandidate,
  type HistoryImportResult,
  type HistoryMatch,
  type HistorySource,
} from './api/history'
import { HistoricalComparison } from './HistoricalComparison'
import './history-review.css'

type StateFilter = 'all' | HistoryMatch['state']

function candidateLabel(candidate: HistoryCandidate) {
  const parts = [
    candidate.discipline,
    candidate.kind,
    candidate.group,
    candidate.audience && `аудитория: ${candidate.audience}`,
    candidate.teachers?.join(', '),
    candidate.room,
  ]
  return `${historyCandidateID(candidate)} · ${parts.filter(Boolean).join(' · ')}`
}

async function hashedSourceVersion(file: File, version: string) {
  const digest = await crypto.subtle.digest('SHA-256', await file.arrayBuffer())
  const hash = Array.from(new Uint8Array(digest), (byte) =>
    byte.toString(16).padStart(2, '0'),
  ).join('')
  return `${version.trim()}#sha256:${hash}`
}

function describeError(error: unknown) {
  return error instanceof Error ? error.message : 'Операция не выполнена.'
}

export function HistoryReview({ canManage }: { canManage: boolean }) {
  const client = useQueryClient()
  const [name, setName] = useState('')
  const [sourceVersion, setSourceVersion] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [selectedSourceID, setSelectedSourceID] = useState<number | null>(null)
  const [filter, setFilter] = useState<StateFilter>('all')
  const [candidates, setCandidates] = useState<Record<number, string>>({})
  const [message, setMessage] = useState('')
  const fileInput = useRef<HTMLInputElement>(null)
  const sources = useQuery({
    queryKey: ['history-sources'],
    queryFn: ({ signal }) => listHistorySources(signal),
  })
  const activeSourceID = sources.data?.some((source) => source.id === selectedSourceID)
    ? selectedSourceID
    : (sources.data?.[0]?.id ?? null)
  const matches = useQuery({
    queryKey: ['history-matches', activeSourceID],
    queryFn: ({ signal }) => listHistoryMatches(activeSourceID!, signal),
    enabled: activeSourceID !== null,
  })
  const upload = useMutation({
    mutationFn: async () =>
      uploadHistoryWorkbook(file!, name.trim(), await hashedSourceVersion(file!, sourceVersion)),
    onSuccess: async (result: HistoryImportResult) => {
      setMessage(
        `Источник загружен: ${result.entries} строк, версия набора ${result.dataset_version_id}. Сопоставления требуют ручного подтверждения.`,
      )
      setFile(null)
      if (fileInput.current) fileInput.current.value = ''
      await client.invalidateQueries({ queryKey: ['history-sources'] })
      setSelectedSourceID(result.source_id)
    },
    onError: (error) => setMessage(`Не удалось загрузить книгу: ${describeError(error)}`),
  })
  const decision = useMutation({
    mutationFn: ({ matchID, activityID }: { matchID: number; activityID?: string }) =>
      saveHistoryDecision(
        matchID,
        activityID ? { state: 'confirmed', activity_id: activityID } : { state: 'unmatched' },
      ),
    onSuccess: async (_, variables) => {
      setMessage(
        variables.activityID
          ? 'Совпадение подтверждено вручную.'
          : 'Строка отмечена как несопоставленная.',
      )
      await client.invalidateQueries({ queryKey: ['history-matches', activeSourceID] })
    },
    onError: (error) => setMessage(`Не удалось сохранить решение: ${describeError(error)}`),
  })
  const visibleMatches = useMemo(
    () => (matches.data ?? []).filter((item) => filter === 'all' || item.state === filter),
    [filter, matches.data],
  )

  function selectSource(event: ChangeEvent<HTMLSelectElement>) {
    setSelectedSourceID(event.target.value ? Number(event.target.value) : null)
  }

  return (
    <section
      id="history-review"
      className="panel history-review"
      aria-labelledby="history-review-title"
    >
      <span className="eyebrow">ПРЕДЫДУЩИЕ РАСПИСАНИЯ</span>
      <h2 id="history-review-title">Исторические совпадения</h2>
      <p>
        Книга сохраняет исходные листы и строки. Предложения не влияют на расчёт, пока вы не
        подтвердите их вручную.
      </p>

      {canManage ? (
        <form
          className="history-upload"
          onSubmit={(event) => {
            event.preventDefault()
            if (file) upload.mutate()
          }}
        >
          <h3>Загрузить книгу</h3>
          <label>
            Название источника{' '}
            <input
              required
              maxLength={200}
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
          </label>
          <label>
            Версия источника{' '}
            <input
              required
              maxLength={120}
              value={sourceVersion}
              onChange={(event) => setSourceVersion(event.target.value)}
              placeholder="например, 2025/26 осень"
            />
          </label>
          <label>
            Книга расписания{' '}
            <input
              ref={fileInput}
              required
              type="file"
              accept=".xls,.xlsx,.xlsm"
              onChange={(event) => setFile(event.currentTarget.files?.[0] ?? null)}
            />
          </label>
          <button
            type="submit"
            disabled={!file || !name.trim() || !sourceVersion.trim() || upload.isPending}
          >
            {upload.isPending ? 'Загружаем…' : 'Загрузить и разобрать'}
          </button>
        </form>
      ) : (
        <p>Загружать книги и сохранять решения может администратор.</p>
      )}

      {upload.data?.report?.sheets && (
        <div className="history-sheet-report" aria-live="polite">
          <h3>Отчёт по листам</h3>
          <ul>
            {upload.data.report.sheets.map((sheet, index) => (
              <li
                id={`history-sheet-${encodeURIComponent(sheet.sheet)}`}
                key={`${sheet.sheet}-${index}`}
              >
                <strong>{sheet.sheet}</strong> · формат: {sheet.format} · статус: {sheet.status} ·
                строк разобрано: {sheet.parsed} · пропущено: {sheet.skipped}
                {sheet.ambiguities?.length ? (
                  <ul>
                    {sheet.ambiguities.map((issue, issueIndex) => (
                      <li key={issueIndex}>{issue}</li>
                    ))}
                  </ul>
                ) : null}
              </li>
            ))}
          </ul>
        </div>
      )}

      <div className="history-browser">
        <label>
          Версия исторического источника{' '}
          <select value={activeSourceID ?? ''} onChange={selectSource}>
            <option value="">Нет загруженных источников</option>
            {(sources.data ?? []).map((source: HistorySource) => (
              <option key={source.id} value={source.id}>
                {source.name} · {source.source_version} · набор {source.dataset_version_id}
              </option>
            ))}
          </select>
        </label>
        <label>
          Состояние{' '}
          <select value={filter} onChange={(event) => setFilter(event.target.value as StateFilter)}>
            <option value="all">Все</option>
            <option value="proposed">Предложено</option>
            <option value="confirmed">Подтверждено</option>
            <option value="unmatched">Не сопоставлено</option>
            <option value="stale">Устарело</option>
          </select>
        </label>
      </div>

      {sources.isLoading && <p role="status">Загружаем источники…</p>}
      {sources.isError && (
        <p className="error" role="alert">
          Не удалось загрузить источники: {describeError(sources.error)}
        </p>
      )}
      {matches.isError && (
        <p className="error" role="alert">
          Не удалось загрузить строки: {describeError(matches.error)}
        </p>
      )}
      {matches.isLoading && <p role="status">Загружаем строки…</p>}
      {visibleMatches.length === 0 && activeSourceID !== null && !matches.isLoading && (
        <p>Для выбранного фильтра строк нет.</p>
      )}
      {matches.data && activeSourceID !== null && (
        <HistoricalComparison key={activeSourceID} matches={matches.data} />
      )}
      <div className="history-match-list">
        {visibleMatches.map((match) => (
          <HistoryMatchCard
            key={match.id}
            match={match}
            selectedCandidate={candidates[match.id]}
            pending={decision.isPending && decision.variables?.matchID === match.id}
            onSelectCandidate={(value) =>
              setCandidates((current) => ({ ...current, [match.id]: value }))
            }
            canManage={canManage}
            onDecision={(activityID) => decision.mutate({ matchID: match.id, activityID })}
          />
        ))}
      </div>
      {message && (
        <p role="status" aria-live="polite">
          {message}
        </p>
      )}
    </section>
  )
}

function HistoryMatchCard({
  match,
  selectedCandidate,
  pending,
  canManage,
  onSelectCandidate,
  onDecision,
}: {
  match: HistoryMatch
  selectedCandidate?: string
  pending: boolean
  canManage: boolean
  onSelectCandidate: (id: string) => void
  onDecision: (activityID?: string) => void
}) {
  const historical = match.historical ?? {}
  const candidates = match.candidates?.length
    ? match.candidates.filter((candidate) => historyCandidateID(candidate))
    : match.state === 'proposed' && match.activity_id
      ? [
          {
            activity_id: match.activity_id,
            group: historical.group,
            discipline: historical.discipline,
            kind: historical.kind,
            audience: historical.audience,
            teachers: historical.teachers,
            room: historical.room,
          },
        ]
      : []
  const candidateID = candidates.some(
    (candidate) => historyCandidateID(candidate) === selectedCandidate,
  )
    ? selectedCandidate!
    : candidates[0]
      ? historyCandidateID(candidates[0])
      : ''
  const refs = historical.source_refs?.length
    ? historical.source_refs
    : historical.source_ref
      ? [historical.source_ref]
      : []
  const disabled = pending
  return (
    <article className="history-match" id={`history-match-${match.id}`}>
      <div className="history-match-heading">
        <h3>{historical.discipline || 'Строка без названия дисциплины'}</h3>
        <span className={`history-state state-${match.state}`}>{match.state}</span>
      </div>
      <p>
        {refs.length
          ? refs.map((ref, index) => (
              <span key={`${ref.sheet}-${ref.row}-${ref.column}-${index}`}>
                {index > 0 ? ' · ' : ''}
                {ref.sheet ? (
                  <a href={`#history-sheet-${encodeURIComponent(ref.sheet)}`}>{ref.sheet}</a>
                ) : (
                  'Источник'
                )}
                {ref.row ? `, строка ${ref.row}` : ''}
                {ref.column ? `, столбец ${ref.column}` : ''}
              </span>
            ))
          : 'Источник без ссылки на исходную строку'}
      </p>
      <dl>
        <div>
          <dt>Группа / аудитория</dt>
          <dd>
            {historical.group || '—'} / {historical.audience || '—'}
          </dd>
        </div>
        <div>
          <dt>Вид занятия</dt>
          <dd>{historical.kind || '—'}</dd>
        </div>
        <div>
          <dt>Преподаватели</dt>
          <dd>{historical.teachers?.join(', ') || '—'}</dd>
        </div>
        <div>
          <dt>Аудитория</dt>
          <dd>{historical.room || '—'}</dd>
        </div>
        <div>
          <dt>Уверенность</dt>
          <dd>
            {Math.round(match.confidence * 100)}% ·{' '}
            {match.manual ? 'решение вручную' : 'автоматическое предложение'}
          </dd>
        </div>
        <div>
          <dt>Происхождение</dt>
          <dd>
            {Object.entries(match.provenance ?? {})
              .map(
                ([key, value]) =>
                  `${key}: ${typeof value === 'string' ? value : JSON.stringify(value)}`,
              )
              .join(' · ') || '—'}
          </dd>
        </div>
        <div>
          <dt>Версия набора</dt>
          <dd>{match.dataset_version_id}</dd>
        </div>
      </dl>
      {match.state === 'stale' && (
        <p role="status">
          Решение устарело после изменения источника или активного набора. Проверьте совпадение с
          кандидатами текущего набора и сохраните новое ручное решение.
        </p>
      )}
      {canManage && match.state !== 'confirmed' && (
        <div className="history-decision">
          {candidates.length > 0 ? (
            <label>
              Кандидат текущего набора для ручного подтверждения{' '}
              <select
                value={candidateID}
                onChange={(event) => onSelectCandidate(event.target.value)}
              >
                {candidates.map((candidate) => (
                  <option key={historyCandidateID(candidate)} value={historyCandidateID(candidate)}>
                    {candidateLabel(candidate)}
                  </option>
                ))}
              </select>
            </label>
          ) : (
            <p>Кандидатов нет. Строку можно оставить несопоставленной.</p>
          )}
          <button
            type="button"
            disabled={disabled || !candidateID}
            onClick={() => onDecision(candidateID || undefined)}
          >
            {pending ? 'Сохраняем…' : 'Подтвердить выбранное совпадение'}
          </button>
          <button type="button" disabled={disabled} onClick={() => onDecision()}>
            {pending ? 'Сохраняем…' : 'Отметить как несопоставленное'}
          </button>
        </div>
      )}
    </article>
  )
}
