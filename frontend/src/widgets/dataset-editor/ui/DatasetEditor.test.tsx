import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { blankDataset, importDataset } from '@/entities/dataset'
import { DatasetEditor } from '../index.ts'

describe('DatasetEditor', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('creates reference data and imports curriculum measured in semester hours', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({ dataset_version_id: 2, groups: 1, teachers: 1, rooms: 1, lessons: 1 }),
        {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal(
      'confirm',
      vi.fn(() => true),
    )
    const onImported = vi.fn()
    render(<DatasetEditor onImported={onImported} />)
    const form = (title: string) =>
      within(screen.getByRole('heading', { name: title }).closest('form') as HTMLFormElement)

    fireEvent.change(screen.getByLabelText('Шифр группы'), { target: { value: 'Б26-071-1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Добавить группу' }))

    fireEvent.click(screen.getByRole('button', { name: /Преподаватели/ }))
    fireEvent.change(form('Добавить преподавателя').getByLabelText('Фамилия, имя, отчество'), {
      target: { value: 'Иванов Иван Иванович' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Добавить преподавателя' }))

    fireEvent.click(screen.getByRole('button', { name: /Дисциплины/ }))
    fireEvent.change(form('Добавить дисциплину').getByLabelText('Название дисциплины'), {
      target: { value: 'Математика' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Добавить дисциплину' }))

    fireEvent.click(screen.getByRole('button', { name: /Аудитории/ }))
    fireEvent.change(form('Корпус').getByLabelText('Название корпуса'), {
      target: { value: 'Корпус 1' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Добавить корпус' }))
    expect(form('Аудитория').getByLabelText('Корпус')).toHaveValue('building-1')
    fireEvent.change(form('Аудитория').getByLabelText('Номер аудитории'), {
      target: { value: '1-101' },
    })
    const room = form('Аудитория')
    expect(room.getByRole('spinbutton', { name: 'Вместимость' })).toHaveValue(null)
    expect(room.getByLabelText('Статус аудитории')).toHaveValue('unknown')
    fireEvent.click(screen.getByRole('button', { name: 'Добавить аудиторию' }))
    expect(room.getByLabelText('Номер аудитории')).toHaveValue('1-101')
    fireEvent.change(room.getByRole('spinbutton', { name: 'Вместимость' }), {
      target: { value: '48' },
    })
    fireEvent.change(room.getByLabelText('Статус аудитории'), { target: { value: 'available' } })
    fireEvent.click(screen.getByRole('button', { name: 'Добавить аудиторию' }))
    expect(room.getByRole('spinbutton', { name: 'Вместимость' })).toHaveValue(null)
    expect(room.getByLabelText('Статус аудитории')).toHaveValue('unknown')

    fireEvent.click(screen.getByRole('button', { name: /Учебная нагрузка/ }))
    fireEvent.change(screen.getByLabelText('Дисциплина'), { target: { value: 'discipline-1' } })
    fireEvent.change(screen.getByLabelText('Группа'), { target: { value: 'Б26-071-1' } })
    fireEvent.change(screen.getByLabelText('Преподаватель'), {
      target: { value: 'teacher-1' },
    })
    fireEvent.change(screen.getByLabelText('Часов за семестр'), { target: { value: '36' } })
    fireEvent.change(screen.getByLabelText('Учебный период (необязательно)'), {
      target: { value: ' 2026/27 · осень ' },
    })
    expect(screen.getByText('1 пара в неделю')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Добавить нагрузку' }))
    fireEvent.click(screen.getByRole('button', { name: 'Проверить и загрузить набор' }))

    await waitFor(() => expect(onImported).toHaveBeenCalledOnce())
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/dataset',
      expect.objectContaining({
        method: 'POST',
        body: expect.stringContaining('"semester_hours":36'),
      }),
    )
    const requestBody = JSON.parse(String(fetchMock.mock.calls[0]?.[1]?.body))
    expect(requestBody.dataset).toMatchObject({
      format: 'timetable-dataset',
      version: 2,
      semester_weeks: 18,
      groups: [{ key: 'Б26-071-1' }],
      rooms: [{ name: '1-101', capacity: 48, source_status: 'available' }],
      curriculum_items: [
        {
          discipline: 'discipline-1',
          kind: 'lecture',
          teacher: 'teacher-1',
          semester_hours: 36,
          audience: [{ group: 'Б26-071-1' }],
        },
      ],
    })
    expect(requestBody.academic_period).toBe('2026/27 · осень')
    expect(onImported).toHaveBeenCalledWith(
      expect.objectContaining({ dataset_version_id: expect.any(Number) }),
    )
    expect(screen.getByText('36', { selector: '.dataset-summary-card strong' })).toBeInTheDocument()
  })

  it('loads a queued portable file as an editable draft without activating it', async () => {
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    const onImported = vi.fn()
    const dataset = blankDataset('Queued draft')
    dataset.groups = [{ key: 'QUEUE-01', course: 2, size: 11 }]
    render(
      <DatasetEditor
        onImported={onImported}
        queuedFile={new File([JSON.stringify(dataset)], 'opaque-data')}
      />,
    )
    const card = screen.getByText('учебных групп').parentElement!
    await waitFor(() => expect(within(card).getByText('1')).toBeInTheDocument())
    expect(fetchMock).not.toHaveBeenCalled()
    expect(onImported).not.toHaveBeenCalled()
  })

  it('bounds a large preview, finds rows off-page, and imports all untouched rows', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValue(
        Response.json({ dataset_version_id: 4, groups: 2, teachers: 1, rooms: 1, lessons: 52 }),
      )
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal(
      'confirm',
      vi.fn(() => true),
    )
    const dataset = blankDataset('Synthetic paged workload')
    dataset.groups = [
      { key: 'Cohort-A', course: 1, size: 15 },
      { key: 'Cohort-Z', course: 1, size: 15 },
    ]
    dataset.buildings = [{ key: 'b', name: 'Synthetic building' }]
    dataset.rooms = [
      { key: 'r', name: 'Synthetic room', building: 'b', type: 'lecture', capacity: 60 },
    ]
    dataset.disciplines = [{ key: 'd', name: 'Synthetic subject' }]
    dataset.teachers = [{ key: 't', full_name: 'Synthetic teacher' }]
    dataset.curriculum_items = Array.from({ length: 53 }, (_, index) => ({
      discipline: 'd',
      teacher: 't',
      kind: 'lecture',
      room_type: 'lecture',
      semester_hours: index + 10,
      audience: [{ group: index >= 50 ? 'Cohort-Z' : 'Cohort-A' }],
    }))
    const { container } = render(
      <DatasetEditor
        onImported={vi.fn()}
        queuedFile={new File([JSON.stringify(dataset)], 'synthetic-set.json')}
      />,
    )

    expect(await screen.findByText('1–24 из 53')).toBeInTheDocument()
    expect(container.querySelectorAll('.load-row')).toHaveLength(24)
    fireEvent.click(screen.getByRole('button', { name: 'Следующая' }))
    expect(screen.getByText('25–48 из 53')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Страница'), { target: { value: '3' } })
    fireEvent.click(screen.getByRole('button', { name: 'Перейти' }))
    expect(screen.getByText('49–53 из 53')).toBeInTheDocument()
    expect(container.querySelectorAll('.load-row')).toHaveLength(5)
    fireEvent.change(screen.getByLabelText('Найти строку нагрузки'), {
      target: { value: 'cohort-z synthetic' },
    })
    expect(screen.getByText('1–3 из 3')).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()
    fireEvent.click(
      screen.getAllByRole('button', { name: 'Удалить нагрузку Synthetic subject' })[1]!,
    )
    expect(screen.getByText('1–2 из 2')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Проверить и загрузить набор' }))
    await waitFor(() => expect(fetchMock).toHaveBeenCalledOnce())
    const payload = JSON.parse(String(fetchMock.mock.calls[0]?.[1]?.body)).dataset
    expect(payload.curriculum_items).toEqual(dataset.curriculum_items.filter((_, i) => i !== 51))
    expect(payload.groups).toEqual(dataset.groups)
  })

  it('retains unfinished form values when moving between steps', () => {
    render(<DatasetEditor onImported={vi.fn()} />)

    fireEvent.change(screen.getByLabelText('Шифр группы'), { target: { value: 'TEST-01' } })
    fireEvent.click(screen.getByRole('button', { name: /Преподаватели/ }))
    fireEvent.change(screen.getByLabelText('Фамилия, имя, отчество'), {
      target: { value: 'Тестовый преподаватель' },
    })

    fireEvent.click(screen.getByRole('button', { name: /Группы/ }))
    expect(screen.getByLabelText('Шифр группы')).toHaveValue('TEST-01')
    fireEvent.click(screen.getByRole('button', { name: /Преподаватели/ }))
    expect(screen.getByLabelText('Фамилия, имя, отчество')).toHaveValue('Тестовый преподаватель')
  })

  it('omits an empty academic period for backward-compatible imports', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ dataset_version_id: 3, periods: 0 }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    await importDataset(blankDataset('Synthetic dataset'), '   ')
    const body = JSON.parse(String(fetchMock.mock.calls[0]?.[1]?.body))
    expect(body).not.toHaveProperty('academic_period')
    expect(body).toHaveProperty('dataset')
  })

  it('opens a previously saved versioned JSON dump', async () => {
    const dataset = {
      format: 'timetable-dataset',
      version: 2,
      name: 'Пробный набор',
      semester_weeks: 18,
      time_grid: { days: 6, periods_per_day: 7 },
      periods: [],
      room_types: [],
      buildings: [],
      rooms: [],
      groups: [{ key: 'Б26-071-1', course: 1, size: 25 }],
      subgroups: [],
      teachers: [],
      disciplines: [],
      curriculum_items: [],
    }
    const file = new File([''], 'dataset.json', { type: 'application/json' })
    Object.defineProperty(file, 'text', {
      value: () => Promise.resolve(JSON.stringify(dataset)),
    })
    render(<DatasetEditor onImported={vi.fn()} />)

    fireEvent.change(screen.getByLabelText('Выбрать JSON-дамп'), {
      target: { files: [file] },
    })

    expect(await screen.findAllByText('Б26-071-1')).toHaveLength(1)
    expect(screen.getByRole('button', { name: /Учебная нагрузка/ })).toHaveAttribute(
      'aria-current',
      'step',
    )
  })
})
