import { act, renderHook } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { GenerationJob } from '@/entities/generation-job'
import { useJobClock } from './useJobClock'

afterEach(() => {
  vi.useRealTimers()
})

it('keeps elapsed monotonic when polling repeats the server elapsed value', () => {
  vi.useFakeTimers()
  vi.setSystemTime(1000000)
  const job: GenerationJob = {
    id: 'long',
    status: 'running',
    stage: 'optimization',
    progress: 50,
    lessons: 1,
    placed: 1,
    hard_violations: 0,
    soft_penalty: 1,
    steps: 10,
    elapsed: '4m59s',
    budget_seconds: 600,
  }
  const { result, rerender } = renderHook(
    (updatedAt: number) => useJobClock(job, updatedAt, true),
    { initialProps: Date.now() },
  )
  act(() => vi.advanceTimersByTime(1000))
  expect(result.current.elapsedSeconds).toBe(300)
  rerender(Date.now())
  expect(result.current.elapsedSeconds).toBe(300)
  act(() => vi.advanceTimersByTime(1000))
  expect(result.current.elapsedSeconds).toBe(301)
  rerender(Date.now())
  expect(result.current.elapsedSeconds).toBe(301)
  act(() => vi.advanceTimersByTime(1000))
  expect(result.current.elapsedSeconds).toBe(302)
})
