import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { blankDataset } from '@/entities/dataset'
import { SourceImports } from './SourceImports'

describe('SourceImports', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('continues calendar import after one calendar fails and reports both results', async () => {
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(Response.json({ error: { message: 'calendar rejected' } }, { status: 422 }))
      .mockResolvedValueOnce(Response.json({ ok: true }))
    vi.stubGlobal('fetch', fetchMock)
    const queryClient = new QueryClient()
    render(<QueryClientProvider client={queryClient}><SourceImports onImported={vi.fn()} canManage /></QueryClientProvider>)

    const file = new File([JSON.stringify([{ key: 'bad', weeks: [] }, { key: 'good', weeks: [] }])], 'calendars.json', { type: 'application/json' })
    fireEvent.change(screen.getByLabelText('JSON календарей групп'), { target: { files: [file] } })
    fireEvent.click(screen.getByRole('button', { name: 'Загрузить календари' }))

    expect(await screen.findByText('bad: ошибка — calendar rejected')).toBeInTheDocument()
    expect(screen.getByText('good: сохранён')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(fetchMock.mock.calls[0]![0]).toBe('/api/group-calendars/bad')
    expect(fetchMock.mock.calls[1]![0]).toBe('/api/group-calendars/good')
  })

  it('keeps another source usable after a workbook preview fails', async () => {
    const fetchMock = vi.fn((input: RequestInfo | URL) => {
      const path = String(input)
      if (path === '/api/dataset/workload/preview') {
        return Promise.resolve(Response.json({ error: { message: 'workbook rejected' } }, { status: 422 }))
      }
      if (path.startsWith('/api/group-calendars/')) return Promise.resolve(Response.json({ ok: true }))
      return Promise.resolve(Response.json({ error: { message: `Unexpected ${path}` } }, { status: 404 }))
    })
    vi.stubGlobal('fetch', fetchMock)
    const queryClient = new QueryClient()
    render(<QueryClientProvider client={queryClient}><SourceImports onImported={vi.fn()} canManage /></QueryClientProvider>)

    const base = new File([JSON.stringify(blankDataset('Synthetic base'))], 'base.json', { type: 'application/json' })
    fireEvent.change(screen.getByLabelText('Учебная нагрузка: базовый JSON набора'), { target: { files: [base] } })
    expect(await screen.findByText('Базовый набор загружен: Synthetic base')).toBeInTheDocument()
    const workbook = new File(['bad book'], 'workload.xlsm')
    fireEvent.change(screen.getByLabelText('Учебная нагрузка: книга источника'), { target: { files: [workbook] } })
    fireEvent.click(screen.getAllByRole('button', { name: 'Предпросмотр' })[0]!)
    expect(await screen.findByText('workbook rejected')).toBeInTheDocument()

    const calendar = new File([JSON.stringify({ key: 'spring', weeks: [] })], 'calendar.json', { type: 'application/json' })
    fireEvent.change(screen.getByLabelText('JSON календарей групп'), { target: { files: [calendar] } })
    fireEvent.click(screen.getByRole('button', { name: 'Загрузить календари' }))
    expect(await screen.findByText('spring: сохранён')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('filters employment findings and links each source row to manual correction and recheck', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(Response.json({
      dataset: null,
      findings: [
        { sheet: 'Staff', row: 7, code: 'teacher_unmatched', message: 'Преподаватель не найден.', status: 'unresolved' },
        { sheet: 'Staff', row: 8, code: 'manual_availability_precedence', message: 'Сохранены ручные ограничения.', status: 'warning' },
      ],
      can_replace: false,
      replacement_impact: { schedules_to_archive: 0, description: 'No schedules to archive.' },
    })))
    vi.stubGlobal('fetch', fetchMock)
    const queryClient = new QueryClient()
    render(<QueryClientProvider client={queryClient}><SourceImports onImported={vi.fn()} canManage /></QueryClientProvider>)

    const base = new File([JSON.stringify(blankDataset('Employment base'))], 'base.json', { type: 'application/json' })
    fireEvent.change(screen.getByLabelText('Совместители и доступность: базовый JSON набора'), { target: { files: [base] } })
    expect(await screen.findByText('Базовый набор загружен: Employment base')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Совместители и доступность: книга источника'), { target: { files: [new File(['book'], 'staff.xlsx')] } })
    expect(await screen.findByText('Выбран: staff.xlsx')).toBeInTheDocument()
    const previewButton = screen.getByRole('button', { name: 'Предпросмотр занятости' })
    expect(previewButton).toBeEnabled()
    fireEvent.click(previewButton)
    await waitFor(() => expect(fetchMock).toHaveBeenCalledOnce())

    const findings = await screen.findByRole('list', { name: 'Сверка записей занятости' })
    expect(within(findings).getByText(/Преподаватель не найден/)).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Сверка записей занятости: фильтр замечаний'), { target: { value: 'error' } })
    expect(within(findings).getByText(/Преподаватель не найден/)).toBeInTheDocument()
    expect(within(findings).queryByText(/Сохранены ручные ограничения/)).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Staff, строка 7' })).toHaveAttribute('href', '#source-row-employment-7-0')
    expect(screen.getByRole('link', { name: 'открыть редактор набора' })).toHaveAttribute('href', '#dataset-editor')
    fireEvent.click(screen.getByRole('button', { name: 'Повторить проверку файла' }))
    await within(findings).findByText(/Преподаватель не найден/)
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('shows replacement impact before activation and keeps schedules in history', async () => {
    const dataset = blankDataset('Synthetic replacement')
    const requests: { path: string; method?: string }[] = []
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input)
      requests.push({ path, method: init?.method })
      if (path === '/api/dataset/workload/preview') return Promise.resolve(Response.json({ dataset, rows: [], can_replace: true }))
      if (path === '/api/dataset/replacement-impact') return Promise.resolve(Response.json({ schedules_to_archive: 2, description: 'Предыдущие расписания сохраняются.' }))
      if (path === '/api/dataset') return Promise.resolve(Response.json({ dataset_version_id: 3, periods: 0, buildings: 0, room_types: 0, rooms: 0, groups: 0, teachers: 0, disciplines: 0, curriculum_items: 0, lessons: 0 }))
      return Promise.resolve(Response.json({ error: { message: `Unexpected ${path}` } }, { status: 404 }))
    })
    vi.stubGlobal('fetch', fetchMock)
    const confirm = vi.fn((_message: string) => true)
    vi.stubGlobal('confirm', confirm)
    const onImported = vi.fn()
    const queryClient = new QueryClient()
    render(<QueryClientProvider client={queryClient}><SourceImports onImported={onImported} canManage /></QueryClientProvider>)

    fireEvent.change(screen.getByLabelText('Учебная нагрузка: базовый JSON набора'), { target: { files: [new File([JSON.stringify(dataset)], 'base.json')] } })
    expect(await screen.findByText('Базовый набор загружен: Synthetic replacement')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Учебная нагрузка: книга источника'), { target: { files: [new File(['book'], 'workload.xlsm')] } })
    fireEvent.click(screen.getAllByRole('button', { name: 'Предпросмотр' })[0]!)
    fireEvent.click(await screen.findByRole('button', { name: 'Заменить активную версию' }))
    await waitFor(() => expect(onImported).toHaveBeenCalledOnce())

    expect(confirm).toHaveBeenCalledOnce()
    expect(confirm.mock.calls[0]![0]).toContain('расписаний: 2')
    expect(confirm.mock.calls[0]![0]).toContain('Этапы пересчёта по этим данным не определяются')
    expect(requests.some((request) => request.path === '/api/dataset' && request.method === 'POST')).toBe(true)
    expect(requests.some((request) => /delete|archive/.test(request.path))).toBe(false)
  })

  it('previews VUC weekdays, surfaces exact-match findings, and activates only the reviewed version', async () => {
    const dataset = blankDataset('Synthetic VUC')
    dataset.groups = [
      { key: 'G-01', course: 1, size: 20 },
      { key: 'G-02', course: 1, size: 18 },
    ]
    const requests: string[] = []
    const fetchMock = vi.fn((input: RequestInfo | URL) => {
      const path = String(input)
      requests.push(path)
      if (path === '/api/dataset/vuc-days/preview') return Promise.resolve(Response.json({
        dataset: { ...dataset, groups: [
          { ...dataset.groups[0]!, vuc_day: 'MO', vuc_day_note: 'Пн (первая смена)' },
          { ...dataset.groups[1]!, vuc_day: 'TH', vuc_day_note: 'Четверг (уточнение)' },
        ] },
        findings: [{ sheet: 'VUC', row: 2, code: 'group_unmatched', message: 'Точное сопоставление группы.', status: 'warning' }],
        can_replace: true,
        replacement_impact: { schedules_to_archive: 1, description: 'Предыдущие расписания сохраняются.' },
      }))
      if (path === '/api/dataset/replacement-impact') return Promise.resolve(Response.json({ schedules_to_archive: 1, description: 'Предыдущие расписания сохраняются.' }))
      if (path === '/api/dataset') return Promise.resolve(Response.json({ dataset_version_id: 8, periods: 0, buildings: 0, room_types: 0, rooms: 0, groups: 2, teachers: 0, disciplines: 0, curriculum_items: 0, lessons: 0 }))
      return Promise.resolve(Response.json({ error: { message: `Unexpected ${path}` } }, { status: 404 }))
    })
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal('confirm', vi.fn(() => true))
    const onImported = vi.fn()
    const queryClient = new QueryClient()
    render(<QueryClientProvider client={queryClient}><SourceImports onImported={onImported} canManage /></QueryClientProvider>)

    fireEvent.change(screen.getByLabelText('Индивидуальные дни ВУЦ: базовый JSON набора'), { target: { files: [new File([JSON.stringify(dataset)], 'base.json')] } })
    expect(await screen.findByText('Базовый набор загружен: Synthetic VUC')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Индивидуальные дни ВУЦ: книга источника'), { target: { files: [new File(['synthetic'], 'vuc.xlsx')] } })
    fireEvent.click(screen.getByRole('button', { name: 'Предпросмотр дней ВУЦ' }))
    expect(await screen.findByText(/Предпросмотр дней ВУЦ готов/)).toBeInTheDocument()
    expect(screen.getByRole('list', { name: 'Сверка дней ВУЦ' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Заменить активную версию' }))
    await waitFor(() => expect(onImported).toHaveBeenCalledOnce())
    expect(requests).toContain('/api/dataset/vuc-days/preview')
    expect(requests).toContain('/api/dataset')
  })

  it('loads the latest immutable source and protects the preview from concurrent replacement', async () => {
    const dataset = blankDataset('Synthetic active dataset')
    const requests: { path: string; body?: Record<string, unknown> }[] = []
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input)
      requests.push({ path, ...(init?.body ? { body: JSON.parse(String(init.body)) as Record<string, unknown> } : {}) })
      if (path === '/api/dataset/active-source') return Promise.resolve(Response.json({ dataset, dataset_version_id: 17, academic_period: 'Synthetic period' }))
      if (path === '/api/dataset/employment/preview') return Promise.resolve(Response.json({ dataset, findings: [], can_replace: true, replacement_impact: { schedules_to_archive: 0, description: 'Preserved' } }))
      if (path === '/api/dataset/replacement-impact') return Promise.resolve(Response.json({ active_dataset_version_id: 18, schedules_to_archive: 0, description: 'Preserved' }))
      if (path === '/api/dataset') return Promise.resolve(Response.json({ error: { code: 'dataset_changed', message: 'Активный набор изменился.' } }, { status: 409 }))
      return Promise.resolve(Response.json({}, { status: 404 }))
    })
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal('confirm', vi.fn(() => true))
    const onImported = vi.fn()
    render(<QueryClientProvider client={new QueryClient()}><SourceImports onImported={onImported} canManage /></QueryClientProvider>)
    const card = screen.getByRole('article', { name: 'Совместители и доступность' })
    fireEvent.click(within(card).getByRole('button', { name: 'Использовать активную версию' }))
    await within(card).findByText('Активная версия 17 выбрана как базовый набор.')
    fireEvent.change(within(card).getByLabelText('Совместители и доступность: книга источника'), { target: { files: [new File(['book'], 'employment.xlsx')] } })
    fireEvent.click(within(card).getByRole('button', { name: 'Предпросмотр занятости' }))
    fireEvent.click(await within(card).findByRole('button', { name: 'Заменить активную версию' }))
    await within(card).findByText('Активный набор изменился.')
    expect(requests.find((request) => request.path === '/api/dataset')?.body?.expected_dataset_version_id).toBe(17)
    expect(onImported).not.toHaveBeenCalled()
  })

})
