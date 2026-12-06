import { useCallback, useState } from 'react'
import { uploadReview, type ReviewReport } from '@/entities/review-report'
import { mergeReports } from './merge.ts'
import type { MergedModel } from './types.ts'

export interface UploadError {
  file: string
  message: string
}

export type UploadPhase =
  | { kind: 'idle' }
  | { kind: 'uploading'; done: number; total: number; errors: UploadError[] }
  | { kind: 'ready'; model: MergedModel; errors: UploadError[] }
  | { kind: 'error'; message: string; errors: UploadError[] }

export function useTimetableUpload() {
  const [phase, setPhase] = useState<UploadPhase>({ kind: 'idle' })

  const uploadFiles = useCallback(async (files: File[]) => {
    setPhase({ kind: 'uploading', done: 0, total: files.length, errors: [] })
    const reports: ReviewReport[] = []
    const errors: UploadError[] = []

    for (const [index, file] of files.entries()) {
      try {
        reports.push(await uploadReview(file))
      } catch (error) {
        const message = error instanceof Error ? error.message : String(error)
        errors.push({ file: file.name, message })
      }
      setPhase({
        kind: 'uploading',
        done: index + 1,
        total: files.length,
        errors: [...errors],
      })
    }

    if (reports.length === 0) {
      setPhase({ kind: 'error', message: 'Ни один файл не загрузился', errors })
      return
    }

    try {
      setPhase({ kind: 'ready', model: mergeReports(reports), errors })
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error)
      setPhase({ kind: 'error', message: `Не удалось объединить отчёты: ${message}`, errors })
    }
  }, [])

  return {
    phase,
    uploadFiles,
    reset: () => setPhase({ kind: 'idle' }),
  }
}
