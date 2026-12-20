import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ReviewReport } from '@/entities/review-report'
import type { Schedule } from '@/entities/schedule'
import { PENDING_TTX_STORAGE_KEY } from '@/shared/lib/timetable-handoff'
import { serializeSchedule } from '@/features/export-schedule'
import { TimetablePage } from './index.ts'

const schedule: Schedule = {
  id: 3,
  name: 'План весна',
  created_at: '2026-01-01T00:00:00Z',
  days: 1,
  periods_per_day: 1,
  periods: [{ number: 1, starts_at: '08:30', ends_at: '10:00' }],
  lessons: [
    {
      id: 12,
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
  ],
  placed: 1,
  hard_violations: 0,
  soft_penalty: 12,
}

const report: ReviewReport = {
  source: { id: 'schedule-3', adapter: 'timetable-generator', file: 'schedule-3.ttx' },
  periods: [{ n: 1, start: '08:30', end: '10:00' }],
  stats: { lessons: 1, groups: 1, teachers: 1, rooms: 1, disciplines: 1, hard: 0 },
  lessons: [
    {
      id: 12,
      refs: [],
      audience: [{ group: 'ГР-1', subgroup: null }],
      day: 'mon',
      period: 1,
      parity: 'every',
      lesson_type: 'lecture',
      discipline: 'Алгебра',
      teachers: ['А. Примеров'],
      room: 'А-101',
    },
  ],
  rooms: [],
  violations: [],
  soft: [],
  soft_total: 0,
  groups: [],
  teachers: [],
  issues: [],
  notes: [],
  room_analytics: {
    rooms: [],
    week_basis: 'parity_cycle',
    equipment_shortages: [],
    other_department_use: [],
    availability_complete: false,
    equipment_data_available: false,
    department_data_available: false,
    limitations: [],
  },
}

function renderTimetable(path = '/vizualize-timetable') {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <TimetablePage />
    </MemoryRouter>,
  )
}

describe('TimetablePage', () => {
  afterEach(() => {
    sessionStorage.clear()
    vi.unstubAllGlobals()
  })

  it('loads the generated schedule through the shared TTX review flow', async () => {
    sessionStorage.setItem(PENDING_TTX_STORAGE_KEY, serializeSchedule(schedule))
    const fetchMock = vi.fn(() => Promise.resolve(Response.json(report)))
    vi.stubGlobal('fetch', fetchMock)
    renderTimetable('/vizualize-timetable?generated=1')

    expect(await screen.findAllByText('Алгебра')).not.toHaveLength(0)
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/review',
      expect.objectContaining({ method: 'POST', body: expect.any(FormData) }),
    )
    expect(sessionStorage.getItem(PENDING_TTX_STORAGE_KEY)).toBeNull()
  })

  it('reopens a saved schedule after reload without retaining its contents in tab storage', async () => {
    const request = vi.fn(async (path: RequestInfo | URL) => {
      if (path === '/api/schedules/3') return Response.json(schedule)
      if (path === '/api/review') return Response.json(report)
      throw new Error(`Unexpected request: ${String(path)}`)
    })
    vi.stubGlobal('fetch', request)
    const first = renderTimetable('/vizualize-timetable?schedule_id=3')
    expect(await screen.findAllByText('Алгебра')).not.toHaveLength(0)
    first.unmount()
    renderTimetable('/vizualize-timetable?schedule_id=3')
    expect(await screen.findAllByText('Алгебра')).not.toHaveLength(0)
    expect(request.mock.calls.map(([path]) => path)).toEqual([
      '/api/schedules/3',
      '/api/review',
      '/api/schedules/3',
      '/api/review',
    ])
    expect(sessionStorage.getItem(PENDING_TTX_STORAGE_KEY)).toBeNull()
  })

  it('keeps successfully uploaded lessons available when another file fails', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(Response.json(report))
      .mockResolvedValueOnce(
        Response.json({ error: { message: 'Файл повреждён' } }, { status: 422 }),
      )
    vi.stubGlobal('fetch', fetchMock)
    const { container } = renderTimetable()
    const input = container.querySelector('input[type=file]') as HTMLInputElement

    fireEvent.change(input, {
      target: {
        files: [new File(['ok'], 'first.ttx'), new File(['broken'], 'broken.ttx')],
      },
    })

    expect(await screen.findByText('Файл повреждён')).toBeInTheDocument()
    expect(screen.getAllByText('Алгебра').length).toBeGreaterThan(0)
    expect(fetchMock).toHaveBeenCalledTimes(2)
    fireEvent.click(screen.getByRole('button', { name: 'Группа' }))
    expect(screen.getByRole('button', { name: 'Группа' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getAllByText('Алгебра').length).toBeGreaterThan(0)
    fireEvent.click(screen.getByRole('button', { name: 'Загрузить ещё' }))
    expect(screen.getByRole('heading', { name: 'Визуализация расписания' })).toBeInTheDocument()
  })
  it('keeps subgroup labels visible and shows card week labels only for consecutive tables', async () => {
    const lesson = report.lessons[0]!
    const lessons = [
      {
        ...lesson,
        id: 13,
        parity: 'odd',
        audience: [
          { group: 'ГР-1', subgroup: 1 },
          { group: 'ГР-2', subgroup: 3 },
        ],
      },
      { ...lesson, id: 14, parity: 'even', audience: [{ group: 'ГР-1', subgroup: 2 }] },
    ]
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => Response.json({ ...report, lessons })),
    )
    sessionStorage.setItem(PENDING_TTX_STORAGE_KEY, serializeSchedule(schedule))
    const { container } = renderTimetable('/vizualize-timetable?generated=1')

    fireEvent.click(await screen.findByRole('button', { name: 'Группа' }))
    const subgroup = (label: string) =>
      screen.queryAllByText(label, { selector: '.slot-lesson-subgroup' })
    const weekLabels = () =>
      [...container.querySelectorAll('.slot-lesson-week')].map((element) => element.textContent)

    expect(subgroup('П/г 1').length).toBeGreaterThan(0)
    expect(subgroup('П/г 2').length).toBeGreaterThan(0)
    expect(subgroup('П/г 3')).toHaveLength(0)
    expect(new Set(weekLabels())).toEqual(new Set(['Над чертой', 'Под чертой']))
    fireEvent.click(screen.getByRole('button', { name: 'Подгруппа 1' }))
    expect(subgroup('П/г 1').length).toBeGreaterThan(0)
    expect(subgroup('П/г 2')).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Обе с выделением' }))
    expect(subgroup('П/г 1')[0]?.closest('.slot-lesson')).toHaveAttribute('data-subgroup', 'first')
    expect(subgroup('П/г 2')[0]?.closest('.slot-lesson')).toHaveAttribute('data-subgroup', 'second')
    fireEvent.click(screen.getByRole('button', { name: 'Обычный' }))

    fireEvent.click(screen.getByRole('button', { name: 'Над чертой' }))
    expect(subgroup('П/г 1').length).toBeGreaterThan(0)
    expect(subgroup('П/г 2')).toHaveLength(0)
    expect(weekLabels()).toHaveLength(0)

    fireEvent.click(screen.getByRole('button', { name: 'Под чертой' }))
    expect(subgroup('П/г 2').length).toBeGreaterThan(0)
    expect(weekLabels()).toHaveLength(0)

    fireEvent.click(screen.getByRole('button', { name: 'Всё вместе' }))
    expect(subgroup('П/г 1').length).toBeGreaterThan(0)
    expect(subgroup('П/г 2').length).toBeGreaterThan(0)
    expect(weekLabels()).toHaveLength(0)
  })

  it('aligns both schedules on the same day and period axes with unequal lesson counts', async () => {
    const monday = report.lessons[0]!
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        Response.json({
          ...report,
          lessons: [
            monday,
            { ...monday, id: 13, discipline: 'Вторая пара в том же слоте', parity: 'odd' },
            { ...monday, id: 14, day: 'fri', discipline: 'Физика', teachers: ['Б. Примерова'] },
          ],
        }),
      ),
    )
    const { container } = renderTimetable()
    fireEvent.change(container.querySelector('input[type=file]')!, {
      target: { files: [new File(['demo'], 'demo.ttx')] },
    })

    fireEvent.click(await screen.findByRole('button', { name: 'Сравнение' }))
    fireEvent.change(screen.getByRole('combobox', { name: 'Расписание слева' }), {
      target: { value: 'А. Примеров' },
    })
    fireEvent.change(screen.getByRole('combobox', { name: 'Расписание справа' }), {
      target: { value: 'Б. Примерова' },
    })

    const odd = within(screen.getByRole('region', { name: 'Сравнение расписаний — над чертой' }))
    expect(odd.getAllByRole('table')).toHaveLength(1)
    expect(odd.getByRole('columnheader', { name: 'Слева А. Примеров' })).toBeInTheDocument()
    expect(odd.getByRole('columnheader', { name: 'Справа Б. Примерова' })).toBeInTheDocument()
    expect(odd.getByText('Вторая пара в том же слоте')).toBeInTheDocument()
    expect(odd.queryByText('Физика')).toBeNull()

    const even = within(screen.getByRole('region', { name: 'Сравнение расписаний — под чертой' }))
    expect(even.getByText('Алгебра')).toBeInTheDocument()
    expect(even.queryByText('Вторая пара в том же слоте')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Пятница' }))
    expect(odd.getByText('Физика')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Вся неделя' }))
    expect(odd.getByRole('rowheader', { name: 'Пятница' })).toBeInTheDocument()
    expect(odd.getByText('Вторая пара в том же слоте')).toBeInTheDocument()
  })
})

it('links only a confirmed native saved version back to its matching open draft', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string) => {
      if (path === '/api/schedules/3') return Response.json(schedule)
      if (path === '/api/review') return Response.json(report)
      if (path === '/api/scenarios/9/layers')
        return Response.json({ scenario_id: 9, parent_schedule_id: 3, revision: 4 })
      if (path === '/api/scenarios/9/draft')
        return Response.json({ scenario_id: 9, base_schedule_id: 3, stale: false })
      return Response.json({}, { status: 404 })
    }),
  )
  render(
    <MemoryRouter
      initialEntries={[
        {
          pathname: '/vizualize-timetable',
          search: '?schedule_id=3',
          state: {
            nativeDraft: {
              scenarioID: 9,
              scheduleID: 3,
              layerRevision: 4,
              step: 'review',
              profileID: 2,
            },
          },
        },
      ]}
    >
      <TimetablePage />
    </MemoryRouter>,
  )
  expect(await screen.findByRole('link', { name: 'Черновик в планировщике' })).toHaveAttribute(
    'href',
    '/make-timetable/review?scenario_id=9&schedule_id=3&profile_id=2#saved-schedules',
  )
  vi.unstubAllGlobals()
})

it('does not turn a file upload into an editable schedule', async () => {
  const fetchMock = vi.fn(async () => Response.json(report))
  vi.stubGlobal('fetch', fetchMock)
  const { container } = renderTimetable()
  fireEvent.change(container.querySelector('input[type=file]')!, {
    target: { files: [new File(['ok'], 'from-disk.ttx')] },
  })
  expect(await screen.findByText(/Переносы доступны в черновике/)).toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'Черновик в планировщике' })).not.toBeInTheDocument()
  expect(fetchMock.mock.calls).toHaveLength(1)
  vi.unstubAllGlobals()
})
