import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { RunsPage } from './RunsPage'
import { type Run, type RunDetail } from './api'

const admin = { id: 8, role: 'admin', login: 'dispatcher', display_name: 'Диспетчер' }
const attempt: Run = {
  id: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
  name: 'Первая попытка',
  status: 'cancelled',
  scenario_id: 17,
  scenario_name: 'Пилот',
  layer: 'full_time',
  owner: { type: 'human', id: '8', display_name: 'Диспетчер' },
  can_manage: true,
  time_mode: 'duration',
  duration_seconds: 30,
  created_at: '2026-09-01T10:00:00Z',
  approval_state: 'draft',
}
const continuation: Run = {
  ...attempt,
  id: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
  name: 'Следующая попытка',
  status: 'completed',
  continuation_of: attempt.id,
  initiator: { type: 'agent', id: '4', display_name: 'Локальный агент' },
  dataset: {
    id: 42,
    name: 'Снимок осени',
    academic_period: '2026-осень',
    summary: { groups: 5, teachers: 7, rooms: 9, curriculum_items: 19, lessons: 32 },
  },
  effective_weights: { gaps: 0, corpus_transitions: 3 },
  seed_exact: '18446744073709551615',
  schedule_id: 56,
  result_version_id: 3,
  approval_state: 'approved',
  outcome: { placed: 32, lessons: 32, hard_violations: 0, soft_penalty: 12, ready: true },
}

function mount(path: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/runs" element={<RunsPage />} />
          <Route path="/runs/:runID" element={<RunsPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('generation journal', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('keeps continuation as a separate attempt and requests additional records by cursor', async () => {
    const request = vi.fn(async (url: RequestInfo | URL) => {
      if (url === '/api/auth/me') return Response.json(admin)
      if (url === '/api/runs?limit=50&scenario_id=17')
        return Response.json({ runs: [continuation], next_before: continuation.id })
      if (url === `/api/runs?limit=50&scenario_id=17&before=${continuation.id}`)
        return Response.json({ runs: [attempt] })
      throw new Error(`Unexpected request ${String(url)}`)
    })
    vi.stubGlobal('fetch', request)
    mount('/runs?scenario_id=17')
    const list = await screen.findByRole('list', { name: 'Попытки генерации' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(1)
    const newer = within(list).getByRole('link', { name: continuation.name })
    expect(newer).toHaveAttribute('href', `/runs/${continuation.id}?scenario_id=17`)
    fireEvent.click(screen.getByRole('button', { name: 'Показать более ранние попытки' }))
    expect(await within(list).findByRole('link', { name: attempt.name })).toBeInTheDocument()
    expect(within(list).getAllByRole('listitem')).toHaveLength(2)
    expect(within(list).getByRole('link', { name: attempt.id })).toHaveAttribute(
      'href',
      `/runs/${attempt.id}?scenario_id=17`,
    )
  })

  it('shows frozen input, an explicit zero weight and actual actors without implying publication', async () => {
    const detail: RunDetail = {
      run: continuation,
      events: [
        { id: 'first', kind: 'started', at: '2026-09-01T10:30:00Z', actor: continuation.initiator },
        {
          id: 'second',
          kind: 'manual_commit',
          at: '2026-09-01T10:40:00Z',
          actor: attempt.owner,
          before_version_id: 2,
          after_version_id: 3,
          before_schedule_id: 55,
          after_schedule_id: 56,
        },
        { id: 'third', kind: 'approved', at: '2026-09-01T10:50:00Z', actor: attempt.owner },
      ],
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: RequestInfo | URL) => {
        if (url === '/api/auth/me') return Response.json(admin)
        if (url === `/api/runs/${continuation.id}`) return Response.json(detail)
        throw new Error(`Unexpected request ${String(url)}`)
      }),
    )
    mount(`/runs/${continuation.id}`)
    expect(await screen.findByRole('heading', { name: continuation.name })).toBeInTheDocument()
    const inputs = screen.getByRole('region', { name: 'Исходные данные попытки' })
    expect(within(inputs).getByText('№42 · Снимок осени')).toBeInTheDocument()
    expect(within(inputs).getByText('18446744073709551615')).toBeInTheDocument()
    expect(within(inputs).getByText('Окна').nextElementSibling).toHaveTextContent(/^0$/)
    const timeline = screen.getByRole('region', { name: 'Хронология действий' })
    expect(within(timeline).getByText(/ИИ-агент · Локальный агент/)).toBeInTheDocument()
    expect(
      within(timeline)
        .getAllByRole('heading')
        .map((heading) => heading.textContent),
    ).toEqual([
      'Хронология действий',
      'Расчёт начат',
      'Черновик зафиксирован новой версией',
      'Утверждено (не публикация)',
    ])
    expect(screen.getByText('Отдельной записи о публикации в этом журнале нет')).toBeInTheDocument()
    expect(
      within(timeline).getByRole('link', { name: 'Сравнить версии до и после' }),
    ).toHaveAttribute(
      'href',
      '/make-timetable/review?scenario_id=17&compare_left=2&compare_right=3#compare-versions',
    )
  })

  it("keeps older or another owner's runs read-only and does not infer a missing initiator", async () => {
    const other = { ...attempt, can_manage: false, schedule_id: 56 }
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: RequestInfo | URL) =>
        Response.json(url === '/api/auth/me' ? admin : { run: other, events: [] }),
      ),
    )
    mount(`/runs/${other.id}`)
    expect(await screen.findByRole('heading', { name: other.name })).toBeInTheDocument()
    expect(screen.getByText('Кто запустил').nextElementSibling).toHaveTextContent(
      'Не зафиксировано',
    )
    expect(screen.getByText('Веса этой попытки не зафиксированы.')).toBeInTheDocument()
    expect(
      screen.queryByRole('link', { name: /История, ответвление и восстановление/ }),
    ).not.toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Открыть результат только для просмотра' }),
    ).toHaveAttribute('href', '/vizualize-timetable?schedule_id=56')
  })

  it('does not request protected journal data for a non-admin role', async () => {
    const request = vi.fn(async (url: RequestInfo | URL) => {
      if (url === '/api/auth/me') return Response.json({ ...admin, role: 'teacher' })
      throw new Error('Forbidden journal request from a teacher session')
    })
    vi.stubGlobal('fetch', request)
    mount('/runs')
    expect(
      await screen.findByRole('heading', { name: 'Журнал доступен администраторам' }),
    ).toBeInTheDocument()
    expect(request.mock.calls.map(([url]) => url)).toEqual(['/api/auth/me'])
  })
})
