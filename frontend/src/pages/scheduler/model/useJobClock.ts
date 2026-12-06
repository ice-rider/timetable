import { useEffect, useState } from 'react'
import type { GenerationJob } from '@/entities/generation-job'
import { parseElapsedSeconds } from './duration.ts'

export function useJobClock(job: GenerationJob, updatedAt: number, busy: boolean) {
  const [clock, setClock] = useState<number | null>(null)
  useEffect(() => {
    if (!busy) return
    const timer = window.setInterval(() => setClock(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [busy])
  const elapsedSeconds =
    (parseElapsedSeconds(job.elapsed) ?? 0) +
    (busy && updatedAt && clock !== null ? Math.max(0, (clock - updatedAt) / 1000) : 0)
  const remainingSeconds = Math.max(0, job.budget_seconds - elapsedSeconds)
  return { elapsedSeconds, remainingSeconds }
}
