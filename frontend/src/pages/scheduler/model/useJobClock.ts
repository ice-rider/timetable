import { useEffect, useRef, useState } from 'react'
import type { GenerationJob } from '@/entities/generation-job'
import { parseElapsedSeconds } from './duration.ts'

export function useJobClock(job: GenerationJob, updatedAt: number, busy: boolean) {
  const server = parseElapsedSeconds(job.elapsed) ?? 0
  const origin = useRef<number | null>(null)
  const [tick, setTick] = useState({ id: '', seconds: 0 })

  useEffect(() => {
    origin.current = null
    if (!busy) return
    const timer = window.setInterval(() => {
      if (origin.current !== null) {
        setTick({ id: job.id, seconds: (performance.now() - origin.current) / 1000 })
      }
    }, 1000)
    return () => window.clearInterval(timer)
  }, [busy, job.id])

  useEffect(() => {
    if (!busy) return
    // A delayed poll can move the estimated start earlier, never later.
    const start = performance.now() - server * 1000
    origin.current = Math.min(origin.current ?? start, start)
  }, [busy, job.id, server, updatedAt])

  const elapsedSeconds = busy && tick.id === job.id ? Math.max(server, tick.seconds) : server
  const remainingSeconds = Math.max(0, job.budget_seconds - elapsedSeconds)
  return { elapsedSeconds, remainingSeconds }
}
