import { ApiError, getJSON, putJSON } from '@/shared/api'

export interface HistorySource {
  id: number
  name: string
  source_version: string
  dataset_version_id: number
  created_at: string
}

export interface HistoryCandidate {
  id?: string
  activity_id?: string
  group?: string
  discipline?: string
  kind?: string
  audience?: string
  teachers?: string[]
  room?: string
}

export interface HistoricalEntry {
  id?: string
  format?: string
  date?: string
  day?: string
  period?: number
  start_time?: string
  end_time?: string
  date_label?: string
  week_label?: string
  parity?: string
  group?: string
  audience?: string
  discipline?: string
  kind?: string
  teachers?: string[]
  room?: string
  source_ref?: { sheet?: string; row?: number; column?: string }
  source_refs?: Array<{ sheet?: string; row?: number; column?: string }>
}

export interface HistoryMatch {
  id: number
  historical_id: string
  historical: HistoricalEntry
  activity_id?: string | null
  state: 'proposed' | 'confirmed' | 'unmatched' | 'stale'
  confidence: number
  manual: boolean
  dataset_version_id: number
  provenance: Record<string, unknown>
  candidates?: HistoryCandidate[]
}

export interface HistoryImportResult {
  source_id: number
  dataset_version_id: number
  entries: number
  report?: {
    sheets?: Array<{
      sheet: string
      format: string
      status: string
      parsed: number
      skipped: number
      ambiguities?: string[]
    }>
    entries?: unknown[]
  } | null
}

async function uploadError(response: Response): Promise<never> {
  const body = (await response.json().catch(() => undefined)) as
    { error?: { code?: string; message?: string } } | undefined
  throw new ApiError(
    body?.error?.message ?? `Ошибка запроса: HTTP ${response.status}`,
    response.status,
    body?.error?.code ?? 'http_error',
  )
}

export async function uploadHistoryWorkbook(file: File, name: string, sourceVersion: string) {
  const body = new FormData()
  body.append('file', file)
  body.append('name', name)
  body.append('source_version', sourceVersion)
  let response = await fetch('/api/history/workbook', {
    method: 'POST',
    body,
    credentials: 'same-origin',
  })
  if (response.status === 401) {
    const refreshed = await fetch('/api/auth/refresh', {
      method: 'POST',
      credentials: 'same-origin',
    })
    if (refreshed.ok)
      response = await fetch('/api/history/workbook', {
        method: 'POST',
        body,
        credentials: 'same-origin',
      })
  }
  if (!response.ok) return uploadError(response)
  return (await response.json()) as HistoryImportResult
}

export function historyCandidateID(candidate: HistoryCandidate): string {
  return candidate.activity_id ?? candidate.id ?? ''
}

export const listHistorySources = (signal?: AbortSignal) =>
  getJSON<HistorySource[]>('/api/history/sources', signal)
export const listHistoryMatches = (sourceID: number, signal?: AbortSignal) =>
  getJSON<HistoryMatch[]>(`/api/history/sources/${sourceID}/matches`, signal)
export const saveHistoryDecision = (
  matchID: number,
  body: { state: 'confirmed'; activity_id: string } | { state: 'unmatched' },
) =>
  putJSON<{
    id: number
    state: string
    activity_id?: string | null
    dataset_version_id: number
    manual: boolean
  }>(`/api/history/matches/${matchID}`, body)
