import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Schedule } from '@/entities/schedule'
import { MoveLesson } from './MoveLesson.tsx'

const lesson = {
  id: 11,
  day: 'MO',
  period: 1,
  duration: 2,
  discipline: 'Алгебра',
  parity: 'every',
} as const
const schedule = {
  id: 7,
  days: 2,
  periods_per_day: 3,
  periods: [1, 2, 3].map((number) => ({ number, starts_at: '08:00', ends_at: '09:30' })),
  lessons: [lesson],
} as unknown as Schedule

function respond(body: unknown) {
  return Promise.resolve(
    new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } }),
  )
}

function open(blocked: boolean) {
  const moved = vi.fn()
  const previewed = vi.fn()
  const draft = { scenario_id: 3, base_schedule_id: 7, revision: 4, changes: [], stale: false }
  vi.stubGlobal(
    'fetch',
    vi.fn((path: string, request?: RequestInit) => {
      if (path.endsWith('/draft/evaluate')) {
        previewed(JSON.parse(request?.body as string))
        return respond({
          valid: !blocked,
          revision: 4,
          layer_revision: 9,
          before: [{ lesson_id: 11, placed: true, day: 'MO', period: 1, duration: 2 }],
          after: [{ lesson_id: 11, placed: true, day: 'TU', period: 2, duration: 2 }],
          before_soft_penalty: 30,
          after_soft_penalty: 20,
          evaluation: {
            violations: blocked
              ? [{ rule: 'H1', strictness: 'hard', message: 'Преподаватель уже занят' }]
              : [],
            soft_delta: { subgroup_gaps: -1 },
          },
        })
      }
      if (path.endsWith('/draft/move')) {
        moved(JSON.parse(request?.body as string))
        return respond({
          draft: {
            ...draft,
            revision: 5,
            changes: [{ lesson_id: 11, slot: { day: 'TU', period: 2 } }],
          },
        })
      }
      return respond(draft)
    }),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MoveLesson
        schedule={schedule}
        lesson={schedule.lessons[0]!}
        onClose={() => {}}
        onSaved={async () => {}}
        draftEnabled
        scenarioID={3}
        layerRevision={9}
        initialTarget={{ day: 'TU', period: 2 }}
      />
    </QueryClientProvider>,
  )
  return { moved, previewed }
}

afterEach(() => vi.unstubAllGlobals())

describe('native lesson relocation', () => {
  it('previews exact revisions without writing and saves only after explicit confirmation', async () => {
    const { moved, previewed } = open(false)
    await screen.findByText('Черновик · ревизия 4 · изменений: 0')
    fireEvent.click(screen.getByRole('button', { name: 'Проверить перенос' }))
    expect(await screen.findByText('Перенос допустим')).toBeInTheDocument()
    expect(screen.getByText(/Понедельник, 1–2 → Вторник, 2–3/)).toBeInTheDocument()
    expect(screen.getByText(/Окна подгрупп -1/)).toBeInTheDocument()
    expect(previewed).toHaveBeenCalledWith({
      scenario_id: 3,
      revision: 4,
      layer_revision: 9,
      changes: [{ lesson_id: 11, slot: { day: 'TU', period: 2, parity: 'every' } }],
    })
    expect(moved).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Подтвердить перенос в черновик' }))
    expect(await screen.findByText(/Перенос сохранён в черновике/)).toBeInTheDocument()
    expect(moved).toHaveBeenCalledExactlyOnceWith(previewed.mock.calls[0]?.[0])
  })
  it('shows the native teacher conflict and clears stale checks on slot edit', async () => {
    const { moved } = open(true)
    await screen.findByText('Черновик · ревизия 4 · изменений: 0')
    fireEvent.click(screen.getByRole('button', { name: 'Проверить перенос' }))
    expect(await screen.findByText('Преподаватель уже занят')).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Подтвердить перенос в черновик' }),
    ).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Проверить перенос' })).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Первая пара'), { target: { value: '1' } })
    expect(screen.queryByText('Преподаватель уже занят')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Проверить перенос' })).toBeEnabled()
    expect(moved).not.toHaveBeenCalled()
  })
})
