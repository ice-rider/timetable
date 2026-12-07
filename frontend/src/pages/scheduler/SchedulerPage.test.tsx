import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import type { GenerationJob } from '@/entities/generation-job'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SchedulerPage } from './index.ts'
import { downloadScheduleExcel } from '@/features/export-schedule'

vi.mock('@/features/export-schedule', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/features/export-schedule')>()),
  downloadScheduleExcel: vi.fn().mockResolvedValue(undefined),
}))

const user = {
  id: 1,
  login: 'dispatcher',
  role: 'admin',
  display_name: 'Диспетчер',
}

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <MemoryRouter initialEntries={['/make-timetable']}>
      <QueryClientProvider client={queryClient}>
        <SchedulerPage />
      </QueryClientProvider>
    </MemoryRouter>,
  )
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function workspaceResponse(path: string): Response {
  if (path === '/api/auth/me') return jsonResponse(user)
  if (path === '/api/demo/dataset') return jsonResponse({ enabled: false })
  if (path === '/api/groups') return jsonResponse([{ id: 1 }])
  if (path === '/api/teachers') return jsonResponse([{ id: 1 }])
  if (path === '/api/rooms') return jsonResponse([{ id: 1 }])
  if (path === '/api/curriculum-items') return jsonResponse([{ lessons: [{ id: 1 }] }])
  if (path === '/api/schedules')
    return jsonResponse([{ id: 7, name: 'План весна', created_at: '2026-01-01T00:00:00Z' }])
  if (path === '/api/schedules/7')
    return jsonResponse({
      id: 7,
      name: 'План весна',
      created_at: '2026-01-01T00:00:00Z',
      days: 2,
      periods_per_day: 2,
      periods: [{ number: 1, starts_at: '08:00', ends_at: '09:30' }],
      lessons: [
        {
          id: 1,
          placed: true,
          day: 'MO',
          period: 1,
          parity: 'every',
          discipline: 'Алгебра',
          kind: 'lecture',
          teacher: 'А. Примеров',
          audience: ['ГР-1'],
          room: 'А-101',
        },
        {
          id: 2,
          placed: true,
          day: 'TU',
          period: 1,
          parity: 'odd',
          discipline: 'История',
          kind: 'seminar',
          teacher: 'И. Примеров',
          audience: ['ГР-1 · п/г 1'],
          audience_members: [{ group: 'ГР-1', division: 'seminar', part: 1 }],
          room: 'А-102',
        },
        {
          id: 3,
          placed: true,
          day: 'TU',
          period: 1,
          parity: 'odd',
          discipline: 'Практикум',
          kind: 'seminar',
          teacher: 'У. Примеров',
          audience: ['ГР-1 · п/г 2'],
          room: 'А-103',
        },
        {
          id: 4,
          placed: true,
          day: 'TU',
          period: 2,
          parity: 'every',
          discipline: 'География',
          kind: 'seminar',
          teacher: 'И. Примеров',
          audience: ['ГР-2'],
          room: 'А-102',
        },
      ],
      placed: 4,
      hard_violations: 0,
      soft_penalty: 12,
    })
  return jsonResponse({ error: { code: 'not_found', message: `No mock for ${path}` } }, 404)
}

describe('SchedulerPage', () => {
  afterEach(() => {
    localStorage.clear()
    vi.unstubAllGlobals()
  })

  it('authenticates an administrator and opens the workspace', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input)
        if (path === '/api/auth/me' && !init?.method) return Promise.resolve(jsonResponse({}, 401))
        if (path === '/api/auth/refresh') return Promise.resolve(jsonResponse({}, 401))
        if (path === '/api/auth/login')
          return Promise.resolve(jsonResponse({ user, access_token: 'token', expires_at: '' }))
        return Promise.resolve(workspaceResponse(path))
      }),
    )
    renderPage()

    fireEvent.change(await screen.findByLabelText('Логин'), { target: { value: 'dispatcher' } })
    fireEvent.change(screen.getByLabelText('Пароль'), { target: { value: 'password' } })
    fireEvent.click(screen.getByRole('button', { name: 'Войти' }))

    expect(
      await screen.findByRole('heading', { name: 'Планирование расписания' }),
    ).toBeInTheDocument()
    expect(await screen.findByText('занятие в плане')).toBeInTheDocument()
  })

  it('filters a saved timetable by group, including its subgroups, and week', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => Promise.resolve(workspaceResponse(String(input)))),
    )
    renderPage()

    expect(await screen.findByText('Алгебра')).toBeInTheDocument()
    const groupFilter = screen.getByRole('combobox', { name: 'Фильтр расписания' })
    expect(screen.getAllByRole('option', { name: 'ГР-1' })).toHaveLength(1)
    expect(screen.queryByRole('option', { name: /п\/г/ })).not.toBeInTheDocument()
    fireEvent.change(groupFilter, { target: { value: 'ГР-1' } })
    expect(screen.getByText('Алгебра')).toBeInTheDocument()
    expect(screen.getByText('История')).toBeInTheDocument()
    expect(screen.getByText('Практикум')).toBeInTheDocument()
    expect(screen.getByText('П/г 1')).toBeVisible()
    expect(screen.getByText('П/г 2')).toBeVisible()
    expect(
      screen.queryByText('Над чертой', { selector: '.slot-lesson-week' }),
    ).not.toBeInTheDocument()
    expect(screen.queryByText('География')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Подгруппа 1' }))
    expect(screen.getByText('Алгебра')).toBeVisible()
    expect(screen.queryByText('Практикум')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Подгруппа 2' }))
    expect(screen.getByText('Практикум')).toBeVisible()
    expect(screen.queryByText('История')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Обе с выделением' }))
    expect(screen.getByText('История').closest('.slot-lesson')).toHaveAttribute(
      'data-subgroup',
      'first',
    )
    expect(screen.getByText('Практикум').closest('.slot-lesson')).toHaveAttribute(
      'data-subgroup',
      'second',
    )
    expect(screen.getByText('Алгебра').closest('.slot-lesson')).not.toHaveAttribute('data-subgroup')
    fireEvent.click(screen.getByRole('button', { name: 'Скачать Excel' }))
    await waitFor(() => expect(downloadScheduleExcel).toHaveBeenCalledOnce())
    fireEvent.click(screen.getByRole('button', { name: 'Под чертой' }))

    await waitFor(() => expect(screen.queryByText('История')).not.toBeInTheDocument())
    expect(screen.getByText('Алгебра')).toBeInTheDocument()
  })

  it('loads the synthetic dataset after explicit confirmation', async () => {
    vi.stubGlobal(
      'confirm',
      vi.fn(() => true),
    )
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input)
        if (path === '/api/demo/dataset' && init?.method === 'POST')
          return Promise.resolve(
            jsonResponse({
              groups: 20,
              teachers: 40,
              lessons: 411,
            }),
          )
        if (path === '/api/demo/dataset') return Promise.resolve(jsonResponse({ enabled: true }))
        return Promise.resolve(workspaceResponse(path))
      }),
    )
    renderPage()

    fireEvent.click(await screen.findByRole('button', { name: 'Загрузить демо-данные' }))

    expect(await screen.findByText(/Демо-данные загружены: 20 групп/)).toBeInTheDocument()
    expect(window.confirm).toHaveBeenCalledOnce()
  })

  it('shows the remaining-time estimate and live best schedule preview', async () => {
    const jobID = 'a'.repeat(32)
    localStorage.setItem('timetable-generation-job', jobID)
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const path = String(input)
        if (path === `/api/schedule-jobs/${jobID}`) {
          return Promise.resolve(
            jsonResponse({
              id: jobID,
              status: 'running',
              stage: 'optimization',
              progress: 40,
              lessons: 2,
              placed: 2,
              hard_violations: 0,
              soft_penalty: 12,
              steps: 512,
              elapsed: '7s',
              budget_seconds: 30,
              preview: {
                days: 2,
                periods_per_day: 2,
                lessons: [
                  {
                    id: 1,
                    placed: true,
                    day: 'MO',
                    period: 1,
                    parity: 'every',
                    discipline: 'Алгебра',
                    kind: 'lecture',
                    teacher: 'А. Примеров',
                    audience: ['ГР-3 · п/г 1'],
                    room: 'А-101',
                  },
                  {
                    id: 2,
                    placed: true,
                    day: 'TU',
                    period: 1,
                    parity: 'odd',
                    discipline: 'История',
                    kind: 'seminar',
                    teacher: 'И. Примеров',
                    audience: ['ГР-1'],
                    room: 'А-102',
                  },
                ],
                placed: 2,
                hard_violations: 0,
                soft_penalty: 12,
              },
            }),
          )
        }
        return Promise.resolve(workspaceResponse(path))
      }),
    )
    renderPage()

    expect(await screen.findByText(/осталось около 23 сек/)).toBeInTheDocument()
    expect(
      screen.getByText(
        'Первый вариант без жёстких конфликтов найден. Продолжаем улучшать качество.',
      ),
    ).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Промежуточное расписание' })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'ГР-3' })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: /п\/г/ })).not.toBeInTheDocument()
  })
  it('continues an unfinished unlimited job and remembers the next checkpoint', async () => {
    const checkpoint: GenerationJob = {
      id: 'checkpoint',
      status: 'completed',
      stage: 'completed',
      progress: 100,
      lessons: 1,
      placed: 1,
      hard_violations: 0,
      soft_penalty: 12,
      steps: 10,
      elapsed: '5m0s',
      budget_seconds: 300,
      schedule_id: 7,
    }
    const next: GenerationJob = {
      ...checkpoint,
      id: 'continued',
      status: 'running',
      stage: 'optimization',
      progress: 10,
      elapsed: '30s',
      schedule_id: undefined,
    }
    localStorage.setItem('timetable-generation-job', checkpoint.id)
    localStorage.setItem('timetable-generation-unlimited', '1')
    const continueJob = vi.fn((_init?: RequestInit) => jsonResponse(next))
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input)
        if (path === '/api/schedule-jobs/checkpoint')
          return Promise.resolve(jsonResponse(checkpoint))
        if (path === '/api/schedule-jobs/checkpoint/continue')
          return Promise.resolve(continueJob(init))
        if (path === '/api/schedule-jobs/continued') return Promise.resolve(jsonResponse(next))
        return Promise.resolve(workspaceResponse(path))
      }),
    )
    renderPage()

    expect(await screen.findByText('ЗАДАЧА · continue')).toBeInTheDocument()
    expect(continueJob).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ budget_seconds: 300, stop_when_zero: true }),
      }),
    )
    expect(localStorage.getItem('timetable-generation-job')).toBe(next.id)
    expect(localStorage.getItem('timetable-generation-unlimited')).toBe('1')
  })
})
