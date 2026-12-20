import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import type { GenerationJob } from '@/entities/generation-job'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SchedulerPage } from './index.ts'
import { downloadScheduleExcel } from '@/features/export-schedule'
import { useWorkspaceDataset } from './model/useWorkspaceDataset.ts'
import { useSavedSchedule } from './model/useSavedSchedule.ts'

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

function renderPage(path = '/make-timetable/review?profile_id=1') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const router = createMemoryRouter(
    [{ path: '/make-timetable/:step', element: <SchedulerPage /> }],
    { initialEntries: [path] },
  )
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return router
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
  if (path === '/api/dataset/replacement-impact')
    return jsonResponse({
      active_dataset_version_id: 1,
      schedules_to_archive: 0,
      description: 'No schedules to archive.',
    })
  if (path === '/api/weight-profiles')
    return jsonResponse([
      {
        id: 1,
        name: 'Стандартный профиль',
        weights: {},
        created_at: '2026-01-01T00:00:00Z',
        updated_at: '2026-01-01T00:00:00Z',
      },
    ])
  if (path === '/api/scenarios/1')
    return jsonResponse({
      id: 1,
      name: 'Synthetic scenario',
      dataset_version_id: 1,
      academic_period: '2026/27',
      weight_profile_id: 1,
      seed: 1,
      root_version_id: 1,
    })
  if (path === '/api/scenarios/1/layers')
    return jsonResponse({
      scenario_id: 1,
      current_layer: 'full_time',
      revision: 0,
    })
  if (path === '/api/scenarios/1/versions' || path === '/api/scenarios/1/history')
    return jsonResponse([{ id: 1, scenario_id: 1, kind: 'root' }])
  if (path === '/api/scenarios/1/draft')
    return jsonResponse({
      scenario_id: 1,
      base_version_id: 1,
      base_schedule_id: 7,
      revision: 0,
      changes: [],
      can_undo: false,
      can_redo: false,
      stale: false,
    })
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

  it('navigates through all workflow steps while preserving scenario and profile in the URL', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => Promise.resolve(workspaceResponse(String(input)))),
    )
    const router = renderPage(
      '/make-timetable/review?scenario_id=1&profile_id=1&dataset_version_id=1',
    )
    const steps = [
      ['Загрузка', 'upload'],
      ['Сверка', 'reconcile'],
      ['Правила', 'settings'],
      ['Очная форма', 'full-time'],
      ['Очно-заочная', 'part-time'],
      ['Заочная форма', 'distance'],
      ['Проверка', 'review'],
    ] as const
    const navigation = await screen.findByRole('navigation', { name: 'Этапы планирования' })
    for (const [label, step] of steps) {
      fireEvent.click(within(navigation).getByRole('button', { name: new RegExp(label) }))
      await waitFor(() => expect(router.state.location.pathname).toBe(`/make-timetable/${step}`))
      expect(router.state.location.search).toContain('scenario_id=1')
      expect(router.state.location.search).toContain('profile_id=1')
      expect(within(navigation).getByRole('button', { name: new RegExp(label) })).toHaveAttribute(
        'aria-current',
        'step',
      )
    }
  })

  it('focuses the real target of cross-step workspace shortcuts', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (path: RequestInfo | URL) => workspaceResponse(String(path))),
    )
    const router = renderPage('/make-timetable/review?scenario_id=1&profile_id=1')
    const header = await screen.findByRole('navigation', { name: 'Разделы планировщика' })
    fireEvent.click(within(header).getByRole('link', { name: 'Редактор данных' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/make-timetable/upload'))
    expect(router.state.location.hash).toBe('#dataset-editor')
    expect(document.getElementById('dataset-editor')).toHaveFocus()
    expect(router.state.location.search).toContain('scenario_id=1')

    fireEvent.click(screen.getByRole('button', { name: /Сверка/ }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/make-timetable/reconcile'))
    expect(screen.getByRole('heading', { name: 'Сверка' })).toHaveFocus()
  })

  it('retries a lost scenario creation with the same request ID', async () => {
    const ids: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (path: RequestInfo | URL, init?: RequestInit) => {
        if (path === '/api/scenarios' && init?.method === 'POST') {
          ids.push((JSON.parse(String(init.body)) as { request_id: string }).request_id)
          throw new Error('Временный сбой сети')
        }
        return workspaceResponse(String(path))
      }),
    )
    renderPage('/make-timetable/full-time?profile_id=1')
    const button = () => screen.getByRole('button', { name: 'Создать сценарий и начать V1' })
    await waitFor(() => expect(button()).toBeEnabled())
    fireEvent.click(button())
    expect(await screen.findByText('Временный сбой сети')).toBeInTheDocument()
    await waitFor(() => expect(button()).toBeEnabled())
    fireEvent.click(button())
    await waitFor(() => expect(ids).toHaveLength(2))
    expect(ids[0]).toBeTruthy()
    expect(ids[0]).toBe(ids[1])
  })

  it('selects a newly created rule profile in the URL so V1 can start without reselecting it', async () => {
    const profile = { id: 8, name: 'Пилотный профиль', weights: {}, created_at: '', updated_at: '' }
    let saved = false
    vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input)
      if (path === '/api/weight-profiles') {
        if (init?.method === 'POST') {
          saved = true
          return jsonResponse(profile, 201)
        }
        return jsonResponse(saved ? [profile] : [])
      }
      return workspaceResponse(path)
    })
    const router = renderPage('/make-timetable/settings')
    const settings = await screen.findByRole('region', { name: 'Правила' })
    fireEvent.change(within(settings).getByRole('textbox', { name: 'Название профиля' }), {
      target: { value: profile.name },
    })
    fireEvent.click(within(settings).getByRole('button', { name: 'Сохранить профиль' }))
    await waitFor(() =>
      expect(new URLSearchParams(router.state.location.search).get('profile_id')).toBe('8'),
    )
    fireEvent.click(
      within(screen.getByRole('navigation', { name: 'Этапы планирования' })).getByRole('button', {
        name: /Очная форма/,
      }),
    )
    const start = await screen.findByRole('button', { name: 'Создать сценарий и начать V1' })
    await waitFor(() => expect(start).toBeEnabled())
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

  it('keeps archived schedules readable and exportable without lesson movement', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const path = String(input)
        if (path === '/api/schedules')
          return Promise.resolve(
            jsonResponse([
              {
                id: 7,
                name: 'Архивный пример',
                created_at: '2026-01-01T00:00:00Z',
                dataset_version_id: 1,
                archived: true,
              },
            ]),
          )
        if (path === '/api/schedules/7')
          return jsonResponse({
            ...(await workspaceResponse(path).json()),
            archived: true,
            dataset_version_id: 1,
          })
        return workspaceResponse(path)
      }),
    )
    renderPage()

    expect(await screen.findByRole('button', { name: /Проверка/ })).toHaveAttribute(
      'aria-current',
      'step',
    )
    expect(
      await screen.findByRole('combobox', { name: 'Выбрать сохранённое расписание' }),
    ).toBeInTheDocument()
    expect(await screen.findByRole('status')).toHaveTextContent(/Архивное расписание/)
    expect(screen.getByRole('option', { name: /архив/i })).toBeInTheDocument()
    expect(await screen.findByText('Алгебра')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Перенести:/ })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Скачать Excel' }))
    await waitFor(() => expect(downloadScheduleExcel).toHaveBeenCalledOnce())
  })

  it('refreshes the schedule list and details after importing a dataset', async () => {
    const requests = new Map<string, number>()
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const path = String(input)
        requests.set(path, (requests.get(path) ?? 0) + 1)
        return Promise.resolve(workspaceResponse(path))
      }),
    )
    function CacheHarness() {
      const { onImported } = useWorkspaceDataset(() => {})
      useSavedSchedule(undefined, null)
      return (
        <button
          onClick={() =>
            onImported({
              dataset_version_id: 2,
              periods: 0,
              buildings: 0,
              room_types: 0,
              rooms: 0,
              groups: 1,
              subgroups: 0,
              teachers: 1,
              disciplines: 0,
              curriculum_items: 0,
              curriculum_audience: 0,
              lessons: 1,
            })
          }
        >
          Import synthetic dataset
        </button>
      )
    }
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <CacheHarness />
      </QueryClientProvider>,
    )

    await waitFor(() => {
      expect(requests.get('/api/schedules')).toBe(1)
      expect(requests.get('/api/schedules/7')).toBe(1)
    })
    fireEvent.click(screen.getByRole('button', { name: 'Import synthetic dataset' }))
    await waitFor(() => {
      expect(requests.get('/api/schedules')).toBe(2)
      expect(requests.get('/api/schedules/7')).toBe(2)
    })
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
    renderPage('/make-timetable/upload?profile_id=1')

    fireEvent.click(await screen.findByRole('button', { name: 'Загрузить демо-данные' }))

    expect(await screen.findAllByText(/Демо-данные загружены: 20 групп/)).not.toHaveLength(0)
    expect(window.confirm).toHaveBeenCalledOnce()
  })

  it('shows live preview in its layer but not beside a saved schedule', async () => {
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
    const router = renderPage('/make-timetable/full-time?profile_id=1')

    expect(await screen.findByText(/осталось около 23 сек/)).toBeInTheDocument()
    expect(
      screen.getByText(
        'Первый вариант без жёстких конфликтов найден. Продолжаем улучшать качество.',
      ),
    ).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Промежуточное расписание' })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'ГР-3' })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: /п\/г/ })).not.toBeInTheDocument()

    const navigation = screen.getByRole('navigation', { name: 'Этапы планирования' })
    fireEvent.click(within(navigation).getByRole('button', { name: /Проверка/ }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/make-timetable/review'))
    expect(
      await screen.findByRole('combobox', { name: 'Выбрать сохранённое расписание' }),
    ).toBeVisible()
    expect(screen.getByRole('region', { name: 'Состояние расчёта' })).toBeVisible()
    expect(
      screen.queryByRole('heading', { name: 'Промежуточное расписание' }),
    ).not.toBeInTheDocument()
  })
  it('pins only on explicit opening and restores the same preview from the review URL', async () => {
    const jobID = 'a'.repeat(32)
    const revision = 'b'.repeat(64)
    const previews = `/api/schedule-jobs/${jobID}/previews`
    const snapshot = {
      days: 1,
      periods_per_day: 1,
      placed: 0,
      hard_violations: 0,
      soft_penalty: 12,
      lessons: [],
    }
    const pinned = { version_id: 23, job_id: jobID, best_revision: revision, preview: snapshot }
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input)
      if (path === '/api/scenarios/1/layers')
        return jsonResponse({
          scenario_id: 1,
          current_layer: 'full_time',
          revision: 0,
          active_job_id: jobID,
        })
      if (path === `/api/schedule-jobs/${jobID}`)
        return jsonResponse({
          id: jobID,
          scenario_id: 1,
          layer: 'full_time',
          status: 'running',
          stage: 'optimization',
          progress: 10,
          lessons: 1,
          placed: 0,
          hard_violations: 0,
          soft_penalty: 12,
          steps: 2,
          elapsed: '2s',
          budget_seconds: 30,
          preview: snapshot,
          best_revision: revision,
        })
      if (path === previews && init?.method === 'POST') {
        expect(JSON.parse(String(init.body))).toEqual({ best_revision: revision })
        return jsonResponse(pinned)
      }
      if (path === `${previews}/${revision}`) return jsonResponse(pinned)
      return workspaceResponse(path)
    })
    vi.stubGlobal('fetch', fetchMock)
    const router = renderPage('/make-timetable/full-time?scenario_id=1&profile_id=1')
    const open = await screen.findByRole('button', { name: 'Открыть фиксированный предпросмотр' })
    expect(
      fetchMock.mock.calls.filter(([url, init]) => url === previews && init?.method === 'POST'),
    ).toHaveLength(0)
    fireEvent.click(open)
    expect(
      await screen.findByRole('heading', { name: 'Закреплённый предпросмотр #23' }),
    ).toBeVisible()
    const { pathname, search } = router.state.location
    expect(pathname).toBe('/make-timetable/review')
    expect(new URLSearchParams(search).get('preview_revision')).toBe(revision)
    expect(
      fetchMock.mock.calls.filter(([url, init]) => url === previews && init?.method === 'POST'),
    ).toHaveLength(1)

    // Another mounting of the same URL has a different QueryClient and pulls
    // the immutable snapshot, not the current best revision from polling.
    localStorage.clear()
    renderPage(`${pathname}${search}`)
    await waitFor(() => {
      expect(
        screen.getAllByRole('heading', { name: 'Закреплённый предпросмотр #23' }),
      ).toHaveLength(2)
      expect(
        fetchMock.mock.calls.some(
          ([url, init]) => url === `${previews}/${revision}` && !init?.method,
        ),
      ).toBe(true)
    })
    expect(
      fetchMock.mock.calls.filter(([url, init]) => url === previews && init?.method === 'POST'),
    ).toHaveLength(1)
  })

  it('restores a previously saved layer job without local storage', async () => {
    const jobID = 'c'.repeat(32)
    vi.stubGlobal('fetch', async (input: RequestInfo | URL) => {
      const path = String(input)
      if (path === '/api/scenarios/1/layers')
        return jsonResponse({
          scenario_id: 1,
          current_layer: 'full_time',
          revision: 0,
          parent_schedule_id: 7,
          result_job_id: jobID,
        })
      if (path === `/api/schedule-jobs/${jobID}`)
        return jsonResponse({
          id: jobID,
          scenario_id: 1,
          layer: 'full_time',
          status: 'completed',
          stage: 'completed',
          progress: 100,
          lessons: 1,
          placed: 1,
          hard_violations: 0,
          soft_penalty: 0,
          steps: 1,
          elapsed: '1s',
          budget_seconds: 1,
          schedule_id: 7,
        })
      return workspaceResponse(path)
    })
    expect(localStorage.getItem('timetable-generation-job')).toBeNull()
    renderPage('/make-timetable/full-time?scenario_id=1&profile_id=1')
    expect(
      await screen.findByRole('button', { name: 'Продолжить текущий слой · 30 секунд' }),
    ).toBeEnabled()
    expect(
      screen.getByRole('button', { name: 'Зафиксировать слой и перейти дальше' }),
    ).toBeEnabled()
  })

  it('does not fetch or display a remembered job from another scenario', async () => {
    const foreignJobID = 'd'.repeat(32)
    localStorage.setItem('timetable-generation-job', foreignJobID)
    localStorage.setItem('timetable-generation-job-scenario', '99')
    const request = vi.fn(async (input: RequestInfo | URL) => workspaceResponse(String(input)))
    vi.stubGlobal('fetch', request)
    renderPage('/make-timetable/full-time?scenario_id=1&profile_id=1')
    const start = await screen.findByRole('button', { name: 'Начать слой · Очная форма' })
    await waitFor(() => expect(start).toBeEnabled())
    expect(request.mock.calls.some(([input]) => String(input).includes(foreignJobID))).toBe(false)
    expect(screen.queryByRole('button', { name: 'Остановить и сохранить' })).not.toBeInTheDocument()
  })

  it('runs an unlimited calculation under one server job until the user stops it', async () => {
    const job: GenerationJob = {
      id: 'one-server-job',
      status: 'running',
      stage: 'optimization',
      progress: 20,
      lessons: 1,
      placed: 1,
      hard_violations: 0,
      soft_penalty: 12,
      steps: 10,
      elapsed: '5m0s',
      time_mode: 'until_stopped',
      budget_seconds: 0,
    }
    localStorage.setItem('timetable-generation-job', job.id)
    const posts: string[] = []
    vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input)
      if (init?.method === 'POST') posts.push(path)
      if (path === `/api/schedule-jobs/${job.id}/stop`)
        return jsonResponse({ ...job, status: 'cancelled', stage: 'completed' })
      if (path === `/api/schedule-jobs/${job.id}`) return jsonResponse(job)
      return workspaceResponse(path)
    })
    renderPage('/make-timetable/full-time?profile_id=1')

    expect(await screen.findByText('Прошло 5 мин 00 сек · до остановки')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Остановить и сохранить' })).toBeInTheDocument()
    expect(posts).toEqual([])
    fireEvent.click(screen.getByRole('button', { name: 'Остановить и сохранить' }))
    await waitFor(() => expect(posts).toEqual([`/api/schedule-jobs/${job.id}/stop`]))
    expect(localStorage.getItem('timetable-generation-job')).toBe(job.id)
  })

  it('offers custom whole minutes and sends the selected duration in seconds', async () => {
    const requests: { path: string; init?: RequestInit }[] = []
    vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input)
      if (init?.method === 'POST') requests.push({ path, init })
      if (path === '/api/schedule-jobs')
        return jsonResponse({
          id: 'custom-duration',
          status: 'running',
          stage: 'optimization',
          progress: 0,
          lessons: 1,
          placed: 0,
          hard_violations: 0,
          soft_penalty: 1,
          steps: 0,
          elapsed: '0s',
          time_mode: 'duration',
          duration_seconds: 900,
          budget_seconds: 900,
        })
      if (path === '/api/schedule-jobs/custom-duration')
        return jsonResponse({
          id: 'custom-duration',
          status: 'running',
          stage: 'optimization',
          progress: 0,
          lessons: 1,
          placed: 0,
          hard_violations: 0,
          soft_penalty: 1,
          steps: 0,
          elapsed: '0s',
          time_mode: 'duration',
          duration_seconds: 900,
          budget_seconds: 900,
        })
      return workspaceResponse(path)
    })
    renderPage('/make-timetable/full-time?scenario_id=1&profile_id=1')

    const startButton = await screen.findByRole('button', { name: /Начать слой · Очная форма/ })
    fireEvent.change(await screen.findByLabelText('Лимит времени'), { target: { value: 'custom' } })
    const minutesInput = screen.getByLabelText('Минуты (целое число)')
    await waitFor(() => expect(startButton).toBeEnabled())
    for (const invalid of ['', '0', '1.5', '35791395']) {
      fireEvent.change(minutesInput, { target: { value: invalid } })
      expect(startButton).toBeDisabled()
    }
    fireEvent.change(minutesInput, { target: { value: '15' } })
    expect(startButton).toBeEnabled()
    fireEvent.click(startButton)
    await waitFor(() => expect(requests).toHaveLength(1))
    expect(JSON.parse(String(requests[0]?.init?.body))).toMatchObject({
      time_mode: 'duration',
      duration_seconds: 900,
    })
  })

  it('starts until-stopped mode without a client-side time limit', async () => {
    let requestBody: Record<string, unknown> | undefined
    vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input)
      if (path === '/api/schedule-jobs' && init?.method === 'POST') {
        requestBody = JSON.parse(String(init.body)) as Record<string, unknown>
        return jsonResponse({
          id: 'unlimited-job',
          status: 'running',
          stage: 'optimization',
          progress: 0,
          lessons: 1,
          placed: 0,
          hard_violations: 0,
          soft_penalty: 1,
          steps: 0,
          elapsed: '0s',
          time_mode: 'until_stopped',
          budget_seconds: 0,
        })
      }
      if (path === '/api/schedule-jobs/unlimited-job')
        return jsonResponse({
          id: 'unlimited-job',
          status: 'running',
          stage: 'optimization',
          progress: 0,
          lessons: 1,
          placed: 0,
          hard_violations: 0,
          soft_penalty: 1,
          steps: 0,
          elapsed: '0s',
          time_mode: 'until_stopped',
          budget_seconds: 0,
        })
      return workspaceResponse(path)
    })
    renderPage('/make-timetable/full-time?scenario_id=1&profile_id=1')

    const startButton = await screen.findByRole('button', { name: /Начать слой · Очная форма/ })
    fireEvent.change(await screen.findByLabelText('Лимит времени'), { target: { value: 'custom' } })
    fireEvent.change(screen.getByLabelText('Минуты (целое число)'), { target: { value: '' } })
    const unlimitedMode = await screen.findByRole('radio', { name: 'Работать до остановки' })
    fireEvent.click(unlimitedMode)
    await waitFor(() => expect(startButton).toBeEnabled())
    fireEvent.click(startButton)
    await waitFor(() => expect(requestBody).toBeDefined())
    expect(requestBody).toMatchObject({ time_mode: 'until_stopped' })
    expect(requestBody).not.toHaveProperty('duration_seconds')
    expect(requestBody).not.toHaveProperty('budget_seconds')
  })
})
