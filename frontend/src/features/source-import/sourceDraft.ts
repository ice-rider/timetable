import type { ImportSource } from './classifySources'

export const sourceDraftKey = 'timetable.source-import.assignments.v1'
export type RememberedSource = {
  source: ImportSource
  fingerprint: string
  appliedVersion?: number
}
const sourceTypes = new Set<string>([
  'workload',
  'rooms',
  'councils',
  'employment',
  'external-windows',
  'vuc',
  'ofp',
  'calendar',
])

export function readSourceDraft(): RememberedSource[] {
  try {
    const parsed: unknown = JSON.parse(sessionStorage.getItem(sourceDraftKey) ?? '[]')
    if (!Array.isArray(parsed)) return []
    const clean = new Map<string, RememberedSource>()
    for (const record of parsed) {
      if (
        !record ||
        typeof record.source !== 'string' ||
        !sourceTypes.has(record.source) ||
        typeof record.fingerprint !== 'string' ||
        !/^[a-f0-9]{64}$/.test(record.fingerprint)
      )
        continue
      const { source, fingerprint, appliedVersion } = record as RememberedSource
      clean.set(source, {
        source,
        fingerprint,
        ...(Number.isSafeInteger(appliedVersion) && appliedVersion! > 0 ? { appliedVersion } : {}),
      })
    }
    return [...clean.values()]
  } catch {
    return []
  }
}

export function saveSourceDraft(records: RememberedSource[]): boolean {
  try {
    if (records.length) sessionStorage.setItem(sourceDraftKey, JSON.stringify(records))
    else sessionStorage.removeItem(sourceDraftKey)
    return true
  } catch {
    return false
  }
}

export async function sourceFingerprint(file: File): Promise<string | undefined> {
  try {
    if (!globalThis.crypto?.subtle) return undefined
    const hash = new Uint8Array(
      await globalThis.crypto.subtle.digest('SHA-256', await file.arrayBuffer()),
    )
    return Array.from(hash, (byte) => byte.toString(16).padStart(2, '0')).join('')
  } catch {
    return undefined
  }
}
