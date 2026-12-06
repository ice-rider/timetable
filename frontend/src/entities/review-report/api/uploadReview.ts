import type { ReviewReport } from '../model/types.ts'

export async function uploadReview(file: File): Promise<ReviewReport> {
  const body = new FormData()
  body.append('file', file)
  const res = await fetch('/api/review', { method: 'POST', body })
  if (!res.ok) {
    let message = `HTTP ${res.status}`
    try {
      const err = (await res.json()) as { error?: { message?: string } }
      if (err.error?.message) message = err.error.message
    } catch {
      // not JSON: keep the status
    }
    throw new Error(message)
  }
  return (await res.json()) as ReviewReport
}
