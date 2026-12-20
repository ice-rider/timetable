import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { blankDataset } from '@/entities/dataset'
import { SourceImports } from './SourceImports'
import { sourceDraftKey, sourceFingerprint } from './sourceDraft'

function stubFingerprint() {
  vi.stubGlobal('crypto', {
    subtle: {
      digest: async (_algorithm: string, input: ArrayBuffer) => {
        const result = new Uint8Array(32)
        const bytes = new Uint8Array(input)
        bytes.forEach((value, index) => {
          const position = index % result.length
          result[position] = (result[position] ?? 0) ^ value
        })
        return result.buffer
      },
    },
  })
}

describe('SourceImports', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
    sessionStorage.removeItem(sourceDraftKey)
  })

  it('queues picked files independently and requires an explicit assignment before saving', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(Response.json({ ok: true })))
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SourceImports onImported={vi.fn()} canManage />
      </QueryClientProvider>,
    )

    const bad = new File(['{'], 'bad.json')
    const good = new File([JSON.stringify({ key: 'fall', weeks: [1] })], 'good.json')
    fireEvent.change(screen.getByLabelText('Выбрать файлы источников'), {
      target: { files: [bad, good] },
    })
    const queue = await screen.findByRole('list', { name: 'Очередь файлов источников' })
    expect(await within(queue).findByText('Не удалось прочитать JSON.')).toBeInTheDocument()
    expect(await within(queue).findByText('Распознан: Календари групп.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Загрузить календари' })).not.toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()

    fireEvent.click(within(queue).getByRole('button', { name: 'Назначить файл' }))
    expect(within(queue).getByRole('link', { name: 'Перейти к проверке' })).toHaveAttribute(
      'href',
      '#source-calendar',
    )
    expect(fetchMock).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Загрузить календари' }))
    expect(await screen.findByText('fall: сохранён')).toBeInTheDocument()
    expect(within(queue).getByText('Не удалось прочитать JSON.')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('accepts a drop and does not apply an unknown mapping without user input', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SourceImports onImported={vi.fn()} canManage />
      </QueryClientProvider>,
    )
    const unknown = new File(['{}'], 'unknown.json')
    const duplicate = new File(['{}'], 'renamed.json')
    fireEvent.drop(screen.getByLabelText('Выбрать файлы источников').closest('label')!, {
      dataTransfer: { files: [unknown, duplicate] },
    })
    const queue = await screen.findByRole('list', { name: 'Очередь файлов источников' })
    expect(
      await within(queue).findByText('Назначение не распознано. Выберите источник вручную.'),
    ).toBeInTheDocument()
    expect(await within(queue).findByText('Повтор: этот файл уже в очереди.')).toBeInTheDocument()
    expect(within(queue).getByRole('button', { name: 'Назначить файл' })).toBeDisabled()
  })

  it('opens a portable dump only by explicit choice and does not contact the API', async () => {
    const fetchMock = vi.fn()
    const onOpenDataset = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SourceImports onImported={vi.fn()} onOpenDataset={onOpenDataset} canManage />
      </QueryClientProvider>,
    )
    const dataset = new File([JSON.stringify(blankDataset('Portable preview'))], 'renamed.bin')
    fireEvent.change(screen.getByLabelText('Выбрать файлы источников'), {
      target: { files: [dataset] },
    })
    const button = await screen.findByRole('button', { name: 'Открыть в редакторе набора' })
    expect(onOpenDataset).not.toHaveBeenCalled()
    expect(fetchMock).not.toHaveBeenCalled()
    fireEvent.click(button)
    expect(onOpenDataset).toHaveBeenCalledWith(dataset)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('restores a confirmed mapping by content after remount and can forget it', async () => {
    stubFingerprint()
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    const source = '{"key":"private-synthetic-key","weeks":[1]}'
    const mount = () =>
      render(
        <QueryClientProvider client={new QueryClient()}>
          <SourceImports onImported={vi.fn()} canManage />
        </QueryClientProvider>,
      )
    const pick = (file: File) =>
      fireEvent.change(screen.getByLabelText('Выбрать файлы источников'), {
        target: { files: [file] },
      })
    const first = mount()
    pick(new File([source], 'private-name.json'))
    fireEvent.click(await screen.findByRole('button', { name: 'Назначить файл' }))
    const saved = sessionStorage.getItem(sourceDraftKey)!
    expect(JSON.parse(saved)).toEqual([
      { source: 'calendar', fingerprint: expect.stringMatching(/^[a-f0-9]{64}$/) },
    ])
    expect(saved).not.toContain('private-name')
    expect(saved).not.toContain('private-synthetic-key')
    first.unmount()

    mount()
    expect(
      screen.getByText('Чтобы продолжить, повторно выберите файлы: Календари групп.'),
    ).toBeInTheDocument()
    pick(new File(['{}'], 'private-name.json'))
    expect(
      await screen.findByText('Назначение не распознано. Выберите источник вручную.'),
    ).toBeInTheDocument()
    expect(screen.queryByText(/Сохранённое назначение:/)).not.toBeInTheDocument()
    pick(new File([source], 'renamed.json'))
    expect(await screen.findByText(/Сохранённое назначение: Календари групп/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Загрузить календари' })).not.toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: 'Забыть сохранённые назначения' }))
    expect(sessionStorage.getItem(sourceDraftKey)).toBeNull()
    expect(screen.queryByText(/Сохранённое назначение:/)).not.toBeInTheDocument()
  })

  it('ignores malformed saved information without blocking a new assignment', async () => {
    sessionStorage.setItem(sourceDraftKey, 'invalid')
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SourceImports onImported={vi.fn()} canManage />
      </QueryClientProvider>,
    )
    expect(
      screen.queryByRole('button', { name: 'Забыть сохранённые назначения' }),
    ).not.toBeInTheDocument()
    const file = new File(['{"key":"fall","weeks":[]}'], 'current.json')
    fireEvent.change(screen.getByLabelText('Выбрать файлы источников'), {
      target: { files: [file] },
    })
    expect(await screen.findByRole('button', { name: 'Назначить файл' })).toBeEnabled()
  })

  it('warns when a reattached file was already activated in the current server version', async () => {
    stubFingerprint()
    const file = new File(['{"external_teacher_keys":[],"windows":[]}'], 'windows.json')
    const fingerprint = await sourceFingerprint(file)
    sessionStorage.setItem(
      sourceDraftKey,
      JSON.stringify([{ source: 'external-windows', fingerprint, appliedVersion: 7 }]),
    )
    const dataset = blankDataset('Synthetic active')
    const impact = {
      active_dataset_version_id: 7,
      schedules_to_archive: 0,
      description: 'Расписания сохранятся.',
    }
    const fetchMock = vi.fn((input: RequestInfo | URL) => {
      const path = String(input)
      if (path === '/api/dataset/active-source')
        return Promise.resolve(
          Response.json({ dataset, dataset_version_id: 7, academic_period: 'fall' }),
        )
      if (path === '/api/dataset/external-windows/preview')
        return Promise.resolve(
          Response.json({ dataset, can_replace: true, findings: [], replacement_impact: impact }),
        )
      if (path === '/api/dataset/replacement-impact') return Promise.resolve(Response.json(impact))
      return Promise.reject(new Error(`Unexpected ${path}`))
    })
    vi.stubGlobal('fetch', fetchMock)
    const confirm = vi.fn((_message: string) => false)
    vi.stubGlobal('confirm', confirm)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SourceImports onImported={vi.fn()} canManage />
      </QueryClientProvider>,
    )
    fireEvent.change(screen.getByLabelText('Выбрать файлы источников'), {
      target: { files: [file] },
    })
    fireEvent.click(await screen.findByRole('button', { name: 'Назначить файл' }))
    const card = within(screen.getByRole('article', { name: 'Окна внешних совместителей' }))
    fireEvent.click(card.getByRole('button', { name: 'Использовать активную версию' }))
    await waitFor(() =>
      expect(card.getByRole('button', { name: 'Предпросмотр индивидуальных окон' })).toBeEnabled(),
    )
    fireEvent.click(card.getByRole('button', { name: 'Предпросмотр индивидуальных окон' }))
    fireEvent.click(await card.findByRole('button', { name: 'Заменить активную версию' }))
    await waitFor(() =>
      expect(confirm).toHaveBeenCalledWith(
        expect.stringContaining('уже активирован в текущей версии 7'),
      ),
    )
    expect(fetchMock.mock.calls.some(([path]) => path === '/api/dataset')).toBe(false)
  })

  it('keeps manual assignment usable when session storage cannot write', async () => {
    stubFingerprint()
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('Storage disabled')
    })
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SourceImports onImported={vi.fn()} canManage />
      </QueryClientProvider>,
    )
    const file = new File(['{"key":"fall","weeks":[]}'], 'current.json')
    fireEvent.change(screen.getByLabelText('Выбрать файлы источников'), {
      target: { files: [file] },
    })
    fireEvent.click(await screen.findByRole('button', { name: 'Назначить файл' }))
    expect(await screen.findByText(/Восстановление назначений недоступно/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Загрузить календари' })).toBeEnabled()
  })

  it('continues calendar import after one calendar fails and reports both results', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        Response.json({ error: { message: 'calendar rejected' } }, { status: 422 }),
      )
      .mockResolvedValueOnce(Response.json({ ok: true }))
    vi.stubGlobal('fetch', fetchMock)
    const queryClient = new QueryClient()
    render(
      <QueryClientProvider client={queryClient}>
        <SourceImports onImported={vi.fn()} canManage />
      </QueryClientProvider>,
    )

    const file = new File(
      [
        JSON.stringify([
          { key: 'bad', weeks: [] },
          { key: 'good', weeks: [] },
        ]),
      ],
      'calendars.json',
      { type: 'application/json' },
    )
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
        return Promise.resolve(
          Response.json({ error: { message: 'workbook rejected' } }, { status: 422 }),
        )
      }
      if (path.startsWith('/api/group-calendars/'))
        return Promise.resolve(Response.json({ ok: true }))
      return Promise.resolve(
        Response.json({ error: { message: `Unexpected ${path}` } }, { status: 404 }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    const queryClient = new QueryClient()
    render(
      <QueryClientProvider client={queryClient}>
        <SourceImports onImported={vi.fn()} canManage />
      </QueryClientProvider>,
    )

    const base = new File([JSON.stringify(blankDataset('Synthetic base'))], 'base.json', {
      type: 'application/json',
    })
    fireEvent.change(screen.getByLabelText('Учебная нагрузка: базовый JSON набора'), {
      target: { files: [base] },
    })
    expect(await screen.findByText('Базовый набор загружен: Synthetic base')).toBeInTheDocument()
    const workbook = new File(['bad book'], 'workload.xlsm')
    fireEvent.change(screen.getByLabelText('Учебная нагрузка: книга источника'), {
      target: { files: [workbook] },
    })
    fireEvent.click(screen.getAllByRole('button', { name: 'Предпросмотр' })[0]!)
    expect(await screen.findByText('workbook rejected')).toBeInTheDocument()

    const calendar = new File([JSON.stringify({ key: 'spring', weeks: [] })], 'calendar.json', {
      type: 'application/json',
    })
    fireEvent.change(screen.getByLabelText('JSON календарей групп'), {
      target: { files: [calendar] },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Загрузить календари' }))
    expect(await screen.findByText('spring: сохранён')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('filters employment findings and links each source row to manual correction and recheck', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        Response.json({
          dataset: null,
          findings: [
            {
              sheet: 'Staff',
              row: 7,
              code: 'teacher_unmatched',
              message: 'Преподаватель не найден.',
              status: 'unresolved',
            },
            {
              sheet: 'Staff',
              row: 8,
              code: 'manual_availability_precedence',
              message: 'Сохранены ручные ограничения.',
              status: 'warning',
            },
          ],
          can_replace: false,
          replacement_impact: { schedules_to_archive: 0, description: 'No schedules to archive.' },
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const queryClient = new QueryClient()
    render(
      <QueryClientProvider client={queryClient}>
        <SourceImports onImported={vi.fn()} canManage />
      </QueryClientProvider>,
    )

    const base = new File([JSON.stringify(blankDataset('Employment base'))], 'base.json', {
      type: 'application/json',
    })
    fireEvent.change(screen.getByLabelText('Совместители и доступность: базовый JSON набора'), {
      target: { files: [base] },
    })
    expect(await screen.findByText('Базовый набор загружен: Employment base')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Совместители и доступность: книга источника'), {
      target: { files: [new File(['book'], 'staff.xlsx')] },
    })
    expect(await screen.findByText('Выбран: staff.xlsx')).toBeInTheDocument()
    const previewButton = screen.getByRole('button', { name: 'Предпросмотр занятости' })
    expect(previewButton).toBeEnabled()
    fireEvent.click(previewButton)
    await waitFor(() => expect(fetchMock).toHaveBeenCalledOnce())

    const findings = await screen.findByRole('list', { name: 'Сверка записей занятости' })
    expect(within(findings).getByText(/Преподаватель не найден/)).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Сверка записей занятости: фильтр замечаний'), {
      target: { value: 'error' },
    })
    expect(within(findings).getByText(/Преподаватель не найден/)).toBeInTheDocument()
    expect(within(findings).queryByText(/Сохранены ручные ограничения/)).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Staff, строка 7' })).toHaveAttribute(
      'href',
      '#source-row-employment-7-0',
    )
    expect(screen.getByRole('link', { name: 'открыть редактор набора' })).toHaveAttribute(
      'href',
      '#dataset-editor',
    )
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
      if (path === '/api/dataset/workload/preview')
        return Promise.resolve(Response.json({ dataset, rows: [], can_replace: true }))
      if (path === '/api/dataset/replacement-impact')
        return Promise.resolve(
          Response.json({
            schedules_to_archive: 2,
            description: 'Предыдущие расписания сохраняются.',
          }),
        )
      if (path === '/api/dataset')
        return Promise.resolve(
          Response.json({
            dataset_version_id: 3,
            periods: 0,
            buildings: 0,
            room_types: 0,
            rooms: 0,
            groups: 0,
            teachers: 0,
            disciplines: 0,
            curriculum_items: 0,
            lessons: 0,
          }),
        )
      return Promise.resolve(
        Response.json({ error: { message: `Unexpected ${path}` } }, { status: 404 }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    const confirm = vi.fn((_message: string) => true)
    vi.stubGlobal('confirm', confirm)
    const onImported = vi.fn()
    const queryClient = new QueryClient()
    render(
      <QueryClientProvider client={queryClient}>
        <SourceImports onImported={onImported} canManage />
      </QueryClientProvider>,
    )

    fireEvent.change(screen.getByLabelText('Учебная нагрузка: базовый JSON набора'), {
      target: { files: [new File([JSON.stringify(dataset)], 'base.json')] },
    })
    expect(
      await screen.findByText('Базовый набор загружен: Synthetic replacement'),
    ).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Учебная нагрузка: книга источника'), {
      target: { files: [new File(['book'], 'workload.xlsm')] },
    })
    fireEvent.click(screen.getAllByRole('button', { name: 'Предпросмотр' })[0]!)
    fireEvent.click(await screen.findByRole('button', { name: 'Заменить активную версию' }))
    await waitFor(() => expect(onImported).toHaveBeenCalledOnce())

    expect(confirm).toHaveBeenCalledOnce()
    expect(confirm.mock.calls[0]![0]).toContain('расписаний: 2')
    expect(confirm.mock.calls[0]![0]).toContain('Этапы пересчёта по этим данным не определяются')
    expect(
      requests.some((request) => request.path === '/api/dataset' && request.method === 'POST'),
    ).toBe(true)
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
      if (path === '/api/dataset/vuc-days/preview')
        return Promise.resolve(
          Response.json({
            dataset: {
              ...dataset,
              groups: [
                { ...dataset.groups[0]!, vuc_day: 'MO', vuc_day_note: 'Пн (первая смена)' },
                { ...dataset.groups[1]!, vuc_day: 'TH', vuc_day_note: 'Четверг (уточнение)' },
              ],
            },
            findings: [
              {
                sheet: 'VUC',
                row: 2,
                code: 'group_unmatched',
                message: 'Точное сопоставление группы.',
                status: 'warning',
              },
            ],
            can_replace: true,
            replacement_impact: {
              schedules_to_archive: 1,
              description: 'Предыдущие расписания сохраняются.',
            },
          }),
        )
      if (path === '/api/dataset/replacement-impact')
        return Promise.resolve(
          Response.json({
            schedules_to_archive: 1,
            description: 'Предыдущие расписания сохраняются.',
          }),
        )
      if (path === '/api/dataset')
        return Promise.resolve(
          Response.json({
            dataset_version_id: 8,
            periods: 0,
            buildings: 0,
            room_types: 0,
            rooms: 0,
            groups: 2,
            teachers: 0,
            disciplines: 0,
            curriculum_items: 0,
            lessons: 0,
          }),
        )
      return Promise.resolve(
        Response.json({ error: { message: `Unexpected ${path}` } }, { status: 404 }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal(
      'confirm',
      vi.fn(() => true),
    )
    const onImported = vi.fn()
    const queryClient = new QueryClient()
    render(
      <QueryClientProvider client={queryClient}>
        <SourceImports onImported={onImported} canManage />
      </QueryClientProvider>,
    )

    fireEvent.change(screen.getByLabelText('Индивидуальные дни ВУЦ: базовый JSON набора'), {
      target: { files: [new File([JSON.stringify(dataset)], 'base.json')] },
    })
    expect(await screen.findByText('Базовый набор загружен: Synthetic VUC')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Индивидуальные дни ВУЦ: книга источника'), {
      target: { files: [new File(['synthetic'], 'vuc.xlsx')] },
    })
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
      requests.push({
        path,
        ...(init?.body ? { body: JSON.parse(String(init.body)) as Record<string, unknown> } : {}),
      })
      if (path === '/api/dataset/active-source')
        return Promise.resolve(
          Response.json({ dataset, dataset_version_id: 17, academic_period: 'Synthetic period' }),
        )
      if (path === '/api/dataset/employment/preview')
        return Promise.resolve(
          Response.json({
            dataset,
            findings: [],
            can_replace: true,
            replacement_impact: { schedules_to_archive: 0, description: 'Preserved' },
          }),
        )
      if (path === '/api/dataset/replacement-impact')
        return Promise.resolve(
          Response.json({
            active_dataset_version_id: 17,
            schedules_to_archive: 0,
            description: 'Preserved',
          }),
        )
      if (path === '/api/dataset')
        return Promise.resolve(
          Response.json(
            { error: { code: 'dataset_changed', message: 'Активный набор изменился.' } },
            { status: 409 },
          ),
        )
      return Promise.resolve(Response.json({}, { status: 404 }))
    })
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal(
      'confirm',
      vi.fn(() => true),
    )
    const onImported = vi.fn()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SourceImports onImported={onImported} canManage />
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Настроить источники вручную' }))
    const card = screen.getByRole('article', { name: 'Совместители и доступность' })
    fireEvent.click(within(card).getByRole('button', { name: 'Использовать активную версию' }))
    await within(card).findByText('Активная версия 17 выбрана как базовый набор.')
    fireEvent.change(within(card).getByLabelText('Совместители и доступность: книга источника'), {
      target: { files: [new File(['book'], 'employment.xlsx')] },
    })
    fireEvent.click(within(card).getByRole('button', { name: 'Предпросмотр занятости' }))
    fireEvent.click(await within(card).findByRole('button', { name: 'Заменить активную версию' }))
    await within(card).findByText('Активный набор изменился.')
    expect(
      requests.find((request) => request.path === '/api/dataset')?.body
        ?.expected_dataset_version_id,
    ).toBe(17)
    expect(onImported).not.toHaveBeenCalled()
  })
})
