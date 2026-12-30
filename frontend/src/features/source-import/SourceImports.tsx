import { useState, type ChangeEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Link } from 'react-router'
import {
  importDataset,
  readDataset,
  type PortableDataset,
  type DatasetImportCounts,
} from '@/entities/dataset'
import { ApiError, getJSON, postJSON, putJSON } from '@/shared/api'

import { BulkSourceUpload } from './BulkSourceUpload'
import { portablePERows } from '@/features/external-facts/model'
import { ExternalFacts } from '@/features/external-facts/ExternalFacts'
import type { ImportSource as Source } from './classifySources'
type PreparedDataset = { dataset: PortableDataset; baseVersion?: number }
type PreviewInput = { file: File; base: PortableDataset; baseVersion?: number }
type ActiveSource = {
  dataset: PortableDataset
  dataset_version_id: number
  academic_period: string
}
type ImportCounts = Pick<DatasetImportCounts, 'groups' | 'teachers' | 'rooms' | 'lessons'>

type PreviewRow = {
  sheet?: string
  row: number
  status?: string
  code?: string
  codes?: string[]
  blocking?: boolean
}
type CouncilFinding = { sheet?: string; row: number; status: string; slots: number }
type GroupCalendarInput = { key: string; [field: string]: unknown }
type SourceFinding = {
  sheet?: string
  row: number
  code: string
  message: string
  status: string
  source_group?: string
  source_day?: string
}
type ReplacementImpact = {
  active_dataset_version_id?: number
  schedules_to_archive: number
  description: string
}
type RoomPreview = {
  room_source_counts?: {
    rows: number
    eligible: number
    excluded: number
    warnings: Record<string, number>
  }
  dataset: PortableDataset | null
  findings: SourceFinding[]
  source_buildings: string[]
  source_room_types: string[]
  can_replace: boolean
  rooms_added?: number
  rooms_updated?: number
  replacement_impact: ReplacementImpact
}
type EmploymentPreview = {
  dataset: PortableDataset | null
  findings: SourceFinding[]
  can_replace: boolean
  replacement_impact: ReplacementImpact
}
type VUCCorrection = { sheet: string; row: number; group?: string; day?: string; exclude?: boolean }
type VUCPreview = {
  dataset: PortableDataset | null
  findings: SourceFinding[]
  can_replace: boolean
  replacement_impact: ReplacementImpact
}
type ExternalWindowsPreview = VUCPreview
type ExternalWindowsFile = {
  source: string
  source_version: string
  external_teacher_keys: string[]
  windows: { teacher: string; day: number; start: string; end: string }[]
}

function EditorLink({ href }: { href?: string }) {
  return href ? (
    <Link to={href}>открыть редактор набора</Link>
  ) : (
    <a href="#dataset-editor">открыть редактор набора</a>
  )
}

function SourceFindingList({
  source,
  title,
  findings,
  disabled,
  onRecheck,
  datasetEditorHref,
}: {
  source: 'rooms' | 'employment' | 'external-windows' | 'vuc'
  title: string
  findings: SourceFinding[]
  disabled: boolean
  onRecheck: () => void
  datasetEditorHref?: string
}) {
  const [filter, setFilter] = useState('all')
  const rows = findings.filter(
    (finding) =>
      filter === 'all' ||
      (filter === 'error' ? finding.status === 'unresolved' : finding.status !== 'unresolved'),
  )
  return (
    <div>
      <label>
        Фильтр замечаний{' '}
        <select
          aria-label={`${title}: фильтр замечаний`}
          value={filter}
          onChange={(event) => setFilter(event.target.value)}
        >
          <option value="all">Все</option>
          <option value="warning">Требуют внимания</option>
          <option value="error">Ошибки</option>
        </select>
      </label>
      <ul aria-label={title}>
        {rows.map((finding, index) => {
          const id = `source-row-${source}-${finding.row}-${index}`
          return (
            <li id={id} key={`${finding.sheet}-${finding.row}-${finding.code}-${index}`}>
              {finding.row > 0 ? (
                <a href={`#${id}`}>
                  {finding.sheet ? `${finding.sheet}, ` : ''}строка {finding.row}
                </a>
              ) : (
                <span>{finding.source_group || 'Общая проверка'}</span>
              )}{' '}
              · {finding.status} · {finding.message} · <EditorLink href={datasetEditorHref} />{' '}
              <button type="button" disabled={disabled} onClick={onRecheck}>
                Повторить проверку файла
              </button>
            </li>
          )
        })}
      </ul>
    </div>
  )
}

const SOURCES: {
  id: Source
  title: string
  description: string
  mode: 'workbook' | 'dataset' | 'existing' | 'unavailable'
  jump?: string
}[] = [
  {
    id: 'workload',
    title: 'Учебная нагрузка',
    description: 'Проверка книги и строк до замены активной версии данных.',
    mode: 'workbook',
  },
  {
    id: 'rooms',
    title: 'Аудитории',
    description:
      'Разбор книги аудиторий с явным сопоставлением корпусов и типов с базовым набором.',
    mode: 'workbook',
  },
  {
    id: 'councils',
    title: 'Советы',
    description: 'Импорт книги состава совета и применяемых к нему дат и пар.',
    mode: 'workbook',
  },
  {
    id: 'employment',
    title: 'Совместители и доступность',
    description:
      'Сверка книги занятости и предпросмотр окон, которые можно записать в доступность преподавателя.',
    mode: 'workbook',
  },
  {
    id: 'external-windows',
    title: 'Окна внешних совместителей',
    description:
      'Полный список внешних преподавателей и их подтверждённых окон. При повторном импорте прежние окна заменяются. Каждая пара должна целиком попадать в окно.',
    mode: 'dataset',
  },
  {
    id: 'vuc',
    title: 'Индивидуальные дни ВУЦ',
    description:
      'Точно сопоставляет группы с днями ВУЦ. День целиком закрыт для обычных пар; время занятий ВУЦ источник не задаёт.',
    mode: 'workbook',
  },
  {
    id: 'ofp',
    title: 'ОФП',
    description:
      'Показывает исходное время и место ОФП перед активацией. «Зал» — внешнее место, а не аудитория для назначения.',
    mode: 'workbook',
  },
  {
    id: 'calendar',
    title: 'Календари групп',
    description: 'Загрузка JSON со списком календарей через API групповых календарей.',
    mode: 'dataset',
  },
  {
    id: 'history',
    title: 'История расписаний',
    description: 'Загрузка исторических книг и ручная сверка совпадений.',
    mode: 'existing',
    jump: 'history-review',
  },
]

function workbookBytes(file: File): Promise<string> {
  return file.arrayBuffer().then((buffer) => {
    const bytes = new Uint8Array(buffer)
    let binary = ''
    const chunkSize = 0x8000
    for (let offset = 0; offset < bytes.length; offset += chunkSize) {
      binary += String.fromCharCode(...bytes.subarray(offset, offset + chunkSize))
    }
    return btoa(binary)
  })
}

const ofpIssueLabel: Record<string, string> = {
  weekly_recurrence_unconfirmed: 'Еженедельная отметка источника; фактические даты не подтверждены',
  clock_differs_from_grid: 'Точное время отличается от сетки пар и сохранено без округления',
  unmatched_workload:
    'Внешнее занятие сохранено; соответствующая строка учебной нагрузки не найдена и требует сверки',
  unmatched_group: 'Группа из книги не найдена в активном наборе',
  outside_time_grid: 'Отметка не укладывается в сетку пар',
  invalid_time: 'Не удалось прочитать исходное время',
  ambiguous_attendance: 'Участники или строки заданы неоднозначно; требуется сверка',
}

function countsText(counts: ImportCounts) {
  return `${counts.groups} групп · ${counts.teachers} преподавателей · ${counts.rooms} аудиторий · ${counts.lessons} занятий`
}

export function SourceImports({
  onImported,
  canManage,
  datasetEditorHref,
  historyHref,
  onOpenDataset,
}: {
  onImported: (counts: DatasetImportCounts) => void
  canManage: boolean
  datasetEditorHref?: string
  historyHref?: string
  onOpenDataset?: (file: File) => void
}) {
  const [files, setFiles] = useState<Partial<Record<Source, File>>>({})
  const [appliedSources, setAppliedSources] = useState<
    Partial<Record<Source, { file: File; version: number }>>
  >({})
  const [bases, setBases] = useState<Partial<Record<Source, PortableDataset>>>({})
  const [baseVersions, setBaseVersions] = useState<Partial<Record<Source, number>>>({})
  const [issues, setIssues] = useState<Partial<Record<Source, PreviewRow[]>>>({})
  const [messages, setMessages] = useState<Partial<Record<Source, string>>>({})
  const [period, setPeriod] = useState('')
  const [ofpRows, setOFPRows] = useState<NonNullable<PortableDataset['external_pe']>>([])
  const [prepared, setPrepared] = useState<Partial<Record<Source, PreparedDataset>>>({})
  const [councilFile, setCouncilFile] = useState<File>()
  const [councilSource, setCouncilSource] = useState('council-import')
  const [councilFrom, setCouncilFrom] = useState('')
  const [councilTo, setCouncilTo] = useState('')
  const [councilNames, setCouncilNames] = useState('')
  const [councilWeekday, setCouncilWeekday] = useState('')
  const [councilDate, setCouncilDate] = useState('')
  const [councilWeeks, setCouncilWeeks] = useState('')
  const [councilPeriods, setCouncilPeriods] = useState('')
  const [councilFindings, setCouncilFindings] = useState<CouncilFinding[]>([])
  const [calendarFile, setCalendarFile] = useState<File>()
  const [calendarFindings, setCalendarFindings] = useState<string[]>([])
  const [roomMappings, setRoomMappings] = useState<{
    buildings: Record<string, string>
    types: Record<string, string>
  }>({ buildings: {}, types: {} })
  const [roomLabels, setRoomLabels] = useState<{ buildings: string[]; types: string[] }>({
    buildings: [],
    types: [],
  })
  const [roomCounts, setRoomCounts] = useState<RoomPreview['room_source_counts']>()
  const [roomFindings, setRoomFindings] = useState<SourceFinding[]>([])
  const [employmentFindings, setEmploymentFindings] = useState<SourceFinding[]>([])
  const [externalWindowFindings, setExternalWindowFindings] = useState<SourceFinding[]>([])
  const [vucFindings, setVUCFinding] = useState<SourceFinding[]>([])
  const [vucCorrections, setVUCCorrections] = useState<Record<string, VUCCorrection>>({})
  const [replacementImpact, setReplacementImpact] = useState<ReplacementImpact>()
  function startPreview(source: Source) {
    if (source === 'ofp') setOFPRows([])
    setPrepared((current) => ({ ...current, [source]: undefined }))
    setMessages((current) => ({ ...current, [source]: 'Проверяем файл…' }))
  }

  const preview = useMutation({
    onMutate: ({ source }) => startPreview(source),
    mutationFn: async ({ source, file, base }: PreviewInput & { source: Source }) => {
      const workbook = await workbookBytes(file)
      if (source === 'workload') {
        const types = base.room_types.map((entry) => entry.code)
        const roomTypes = {
          lecture: types[0],
          seminar: types[1] ?? types[0],
          lab: types[2] ?? types[0],
        }
        return postJSON<{ dataset: PortableDataset; rows: PreviewRow[]; can_replace: boolean }>(
          '/api/dataset/workload/preview',
          { workbook, base, room_types: roomTypes },
        )
      }
      return postJSON<{
        dataset: PortableDataset
        issues: PreviewRow[]
        can_replace: boolean
        preview_external_pe?: PortableDataset['external_pe']
      }>('/api/dataset/ofp/preview', {
        workbook,
        dataset: base,
      })
    },
    onSuccess: (result, variables) => {
      const rows = 'rows' in result ? result.rows : result.issues
      if ('issues' in result)
        setOFPRows(result.preview_external_pe ?? result.dataset?.external_pe ?? [])
      const canReplace = result.can_replace === true
      setPrepared((current) => ({
        ...current,
        [variables.source]: canReplace
          ? { dataset: result.dataset, baseVersion: variables.baseVersion }
          : undefined,
      }))
      setIssues((current) => ({ ...current, [variables.source]: rows }))
      setMessages((current) => ({
        ...current,
        [variables.source]: canReplace
          ? `Предпросмотр готов: ${rows.length} строк отчёта. Активные расписания останутся сохранёнными при замене.`
          : `Активация недоступна. Проверьте замечания, исправьте источник и повторите предпросмотр.`,
      }))
      void getJSON<ReplacementImpact>('/api/dataset/replacement-impact')
        .then(setReplacementImpact)
        .catch(() => undefined)
    },
    onError: (error, variables) =>
      setMessages((current) => ({
        ...current,
        [variables.source]:
          error instanceof ApiError
            ? error.message
            : 'Предпросмотр не выполнен. Другие источники не затронуты.',
      })),
  })
  const replace = useMutation({
    mutationFn: async ({ source, dataset, baseVersion }: PreparedDataset & { source: Source }) => {
      const impact = await getJSON<ReplacementImpact>('/api/dataset/replacement-impact')
      setReplacementImpact(impact)
      if (
        baseVersion !== undefined &&
        impact.active_dataset_version_id !== undefined &&
        baseVersion !== impact.active_dataset_version_id
      ) {
        throw new ApiError(
          'Активная версия набора изменилась. Выберите её как базу и повторите предпросмотр.',
          409,
          'stale_source_preview',
        )
      }
      const existing = appliedSources[source]
      const repeat =
        existing && impact.active_dataset_version_id === existing.version
          ? `Этот файл уже активирован в текущей версии ${existing.version}. Повторная активация создаст новую версию.\n`
          : ''
      if (
        !window.confirm(
          `${repeat}${impact.description}\nК активации подготовлено расписаний: ${impact.schedules_to_archive}. Этапы пересчёта по этим данным не определяются. Продолжить?`,
        )
      )
        return null
      return importDataset(
        dataset,
        period || `${source} import`,
        baseVersion ?? impact.active_dataset_version_id ?? undefined,
      )
    },
    onSuccess: (counts, variables) => {
      if (!counts) return
      const file = files[variables.source]
      if (file && counts.dataset_version_id)
        setAppliedSources((current) => ({
          ...current,
          [variables.source]: { file, version: counts.dataset_version_id },
        }))
      onImported(counts)
      setPrepared({})
      setMessages((current) => ({
        ...current,
        [variables.source]: `Новая версия активирована: ${countsText(counts)}. Предыдущие расписания сохранены.`,
      }))
    },
    onError: (error, variables) => {
      if (error instanceof ApiError && error.status === 409) {
        setPrepared((current) => ({ ...current, [variables.source]: undefined }))
      }
      setMessages((current) => ({
        ...current,
        [variables.source]:
          error instanceof ApiError
            ? error.message
            : 'Замена не выполнена; активные данные не изменены.',
      }))
    },
  })
  const previewRooms = useMutation({
    onMutate: () => startPreview('rooms'),
    mutationFn: async ({ file, base }: PreviewInput) =>
      postJSON<RoomPreview>('/api/dataset/rooms/preview', {
        workbook: await workbookBytes(file),
        base,
        building_keys: roomMappings.buildings,
        room_type_codes: roomMappings.types,
      }),
    onSuccess: (result, variables) => {
      setRoomLabels({ buildings: result.source_buildings, types: result.source_room_types })
      setRoomMappings((current) => ({
        buildings: Object.fromEntries(
          result.source_buildings.map((label) => [
            label,
            current.buildings[label] ??
              variables.base.buildings.find((entry) => entry.key === label || entry.name === label)
                ?.key ??
              '',
          ]),
        ),
        types: Object.fromEntries(
          result.source_room_types.map((label) => [
            label,
            current.types[label] ??
              variables.base.room_types.find(
                (entry) => entry.code === label || entry.name === label,
              )?.code ??
              '',
          ]),
        ),
      }))
      setRoomFindings(result.findings)
      setRoomCounts(result.room_source_counts)
      setReplacementImpact(result.replacement_impact)
      setPrepared((current) => ({
        ...current,
        rooms:
          result.can_replace && result.dataset
            ? { dataset: result.dataset, baseVersion: variables.baseVersion }
            : undefined,
      }))
      setMessages((current) => ({
        ...current,
        rooms: result.can_replace
          ? `Предпросмотр: добавлено ${result.rooms_added ?? 0}, обновлено ${result.rooms_updated ?? 0}; текущих расписаний к архивированию — ${result.replacement_impact.schedules_to_archive}.`
          : 'Предпросмотр требует сопоставления или ручной сверки строк; замена пока закрыта.',
      }))
    },
    onError: (error) =>
      setMessages((current) => ({
        ...current,
        rooms: error instanceof Error ? error.message : 'Предпросмотр аудиторий не выполнен.',
      })),
  })
  const previewEmployment = useMutation({
    onMutate: () => startPreview('employment'),
    mutationFn: async ({ file, base }: PreviewInput) =>
      postJSON<EmploymentPreview>('/api/dataset/employment/preview', {
        workbook: await workbookBytes(file),
        base,
      }),
    onSuccess: (result, variables) => {
      setEmploymentFindings(result.findings)
      setReplacementImpact(result.replacement_impact)
      setPrepared((current) => ({
        ...current,
        employment:
          result.can_replace && result.dataset
            ? { dataset: result.dataset, baseVersion: variables.baseVersion }
            : undefined,
      }))
      setMessages((current) => ({
        ...current,
        employment: result.can_replace
          ? `Предпросмотр готов; к архивированию ${result.replacement_impact.schedules_to_archive} текущих расписаний.`
          : 'Есть строки, которые нельзя безопасно представить в наборе; замена закрыта до ручной сверки.',
      }))
    },
    onError: (error) =>
      setMessages((current) => ({
        ...current,
        employment: error instanceof Error ? error.message : 'Предпросмотр занятости не выполнен.',
      })),
  })
  const previewExternalWindows = useMutation({
    onMutate: () => startPreview('external-windows'),
    mutationFn: async ({ file, base }: PreviewInput) => {
      const input = JSON.parse(await file.text()) as ExternalWindowsFile
      if (!Array.isArray(input.external_teacher_keys) || !Array.isArray(input.windows))
        throw new Error('JSON должен содержать external_teacher_keys и windows.')
      return postJSON<ExternalWindowsPreview>('/api/dataset/external-windows/preview', {
        ...input,
        base,
      })
    },
    onSuccess: (result, variables) => {
      setExternalWindowFindings(result.findings)
      setReplacementImpact(result.replacement_impact)
      setPrepared((current) => ({
        ...current,
        'external-windows':
          result.can_replace && result.dataset
            ? { dataset: result.dataset, baseVersion: variables.baseVersion }
            : undefined,
      }))
      setMessages((current) => ({
        ...current,
        'external-windows': result.can_replace
          ? `Окна сверены; к архивированию ${result.replacement_impact.schedules_to_archive} текущих расписаний.`
          : 'Есть окна без точного соответствия парам или преподавателям; замена набора заблокирована.',
      }))
    },
    onError: (error) =>
      setMessages((current) => ({
        ...current,
        'external-windows':
          error instanceof Error ? error.message : 'Предпросмотр окон не выполнен.',
      })),
  })
  const previewVUC = useMutation({
    onMutate: () => startPreview('vuc'),
    mutationFn: async ({ file, base }: PreviewInput) =>
      postJSON<VUCPreview>('/api/dataset/vuc-days/preview', {
        workbook: await workbookBytes(file),
        base,
        corrections: Object.values(vucCorrections).filter(
          (entry) => entry.exclude || entry.group || entry.day,
        ),
      }),
    onSuccess: (result, variables) => {
      setVUCFinding(result.findings)
      setReplacementImpact(result.replacement_impact)
      setPrepared((current) => ({
        ...current,
        vuc:
          result.can_replace && result.dataset
            ? { dataset: result.dataset, baseVersion: variables.baseVersion }
            : undefined,
      }))
      setMessages((current) => ({
        ...current,
        vuc: result.can_replace
          ? `Предпросмотр дней ВУЦ готов; к архивированию ${result.replacement_impact.schedules_to_archive} текущих расписаний.`
          : 'Есть неразрешённые сопоставления или дни; активная версия не изменена.',
      }))
    },
    onError: (error) =>
      setMessages((current) => ({
        ...current,
        vuc: error instanceof Error ? error.message : 'Предпросмотр дней ВУЦ не выполнен.',
      })),
  })
  const importCouncils = useMutation({
    onMutate: () => setMessages((current) => ({ ...current, councils: 'Импортируем советы…' })),
    mutationFn: async () => {
      const weeks = councilWeeks.trim()
        ? councilWeeks.split(',').map((part) => Number(part.trim()))
        : []
      const periods = councilPeriods.trim()
        ? councilPeriods.split(',').map((part) => Number(part.trim()))
        : []
      if (
        weeks.some((value) => !Number.isInteger(value) || value < 1 || value > 5) ||
        periods.some((value) => !Number.isInteger(value) || value < 1 || value > 16)
      ) {
        throw new Error('Недели месяца должны быть от 1 до 5, номера пар — от 1 до 16.')
      }
      const councils = councilNames
        .split('\n')
        .map((name) => name.trim())
        .filter(Boolean)
      if (councils.length === 0) throw new Error('Укажите хотя бы одно название совета из книги.')
      return putJSON<CouncilFinding[]>('/api/council-availability', {
        workbook: await workbookBytes(councilFile!),
        source: councilSource.trim(),
        from: councilFrom,
        to: councilTo,
        meetings: councils.map((council) => ({
          council,
          ...(councilDate
            ? { date: councilDate }
            : { weekday: Number(councilWeekday), weeks_of_month: weeks }),
          periods,
        })),
      })
    },
    onSuccess: (findings) => {
      setCouncilFindings(findings)
      setMessages((current) => ({
        ...current,
        councils: `Импорт завершён: ${findings.filter((row) => row.status === 'imported').length} преподавателей обработано; замечаний ${findings.filter((row) => row.status !== 'imported').length}.`,
      }))
    },
    onError: (error) =>
      setMessages((current) => ({
        ...current,
        councils: error instanceof Error ? error.message : 'Импорт совета не выполнен.',
      })),
  })
  const importCalendars = useMutation({
    onMutate: () => setMessages((current) => ({ ...current, calendar: 'Сохраняем календари…' })),
    mutationFn: async () => {
      const parsed = JSON.parse(await calendarFile!.text()) as
        GroupCalendarInput[] | GroupCalendarInput
      const calendars = Array.isArray(parsed) ? parsed : [parsed]
      if (
        !calendars.length ||
        calendars.some(
          (calendar) => !calendar || typeof calendar.key !== 'string' || !calendar.key.trim(),
        )
      ) {
        throw new Error('Ожидается календарь или массив календарей с полем key.')
      }
      const findings: string[] = []
      for (const calendar of calendars) {
        try {
          await putJSON(`/api/group-calendars/${encodeURIComponent(calendar.key)}`, calendar)
          findings.push(`${calendar.key}: сохранён`)
        } catch (error) {
          findings.push(
            `${calendar.key}: ошибка — ${error instanceof Error ? error.message : 'запрос не выполнен'}`,
          )
        }
      }
      return findings
    },
    onSuccess: (findings) => {
      setCalendarFindings(findings)
      setMessages((current) => ({
        ...current,
        calendar: `Обработано календарей: ${findings.length}; ошибок: ${findings.filter((item) => item.includes(': ошибка')).length}.`,
      }))
    },
    onError: (error) =>
      setMessages((current) => ({
        ...current,
        calendar: error instanceof Error ? error.message : 'Импорт календарей не выполнен.',
      })),
  })

  function assignFile(source: Source, file: File, appliedVersion?: number) {
    if (source === 'ofp') setOFPRows([])
    setAppliedSources((current) => ({
      ...current,
      [source]: appliedVersion ? { file, version: appliedVersion } : undefined,
    }))
    if (source === 'councils') {
      setCouncilFile(file)
      setCouncilFindings([])
    }
    if (source === 'calendar') {
      setCalendarFile(file)
      setCalendarFindings([])
    }
    setFiles((current) => ({ ...current, [source]: file }))
    setPrepared((current) => ({ ...current, [source]: undefined }))
    setIssues((current) => ({ ...current, [source]: [] }))
    if (source === 'rooms') {
      setRoomFindings([])
      setRoomCounts(undefined)
    }
    if (source === 'employment') setEmploymentFindings([])
    if (source === 'external-windows') setExternalWindowFindings([])
    if (source === 'vuc') {
      setVUCFinding([])
      setVUCCorrections({})
    }
    setMessages((current) => ({ ...current, [source]: `Файл выбран: ${file.name}` }))
  }

  function chooseFile(source: Source, event: ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0]
    event.currentTarget.value = ''
    if (file) assignFile(source, file)
  }

  function resetBase(source: Source) {
    setBases((current) => ({ ...current, [source]: undefined }))
    setBaseVersions((current) => ({ ...current, [source]: undefined }))
    setPrepared((current) => ({ ...current, [source]: undefined }))
    setIssues((current) => ({ ...current, [source]: [] }))
    if (source === 'rooms') {
      setRoomMappings({ buildings: {}, types: {} })
      setRoomLabels({ buildings: [], types: [] })
      setRoomFindings([])
    }
    if (source === 'employment') setEmploymentFindings([])
    if (source === 'external-windows') setExternalWindowFindings([])
    if (source === 'vuc') {
      setVUCFinding([])
      setVUCCorrections({})
    }
  }

  function selectBase(source: Source, base: PortableDataset, version?: number) {
    setBases((current) => ({ ...current, [source]: base }))
    setBaseVersions((current) => ({ ...current, [source]: version }))
    if (source === 'ofp') setOFPRows([])
    setMessages((current) => ({
      ...current,
      [source]:
        version === undefined
          ? `Базовый набор загружен: ${base.name}`
          : `Активная версия ${version} выбрана как базовый набор.`,
    }))
  }

  async function chooseBase(source: Source, event: ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0]
    event.currentTarget.value = ''
    if (!file) return
    resetBase(source)
    setMessages((current) => ({ ...current, [source]: 'Читаем базовый набор…' }))
    try {
      selectBase(source, readDataset(JSON.parse(await file.text())))
    } catch (error) {
      setMessages((current) => ({
        ...current,
        [source]: error instanceof Error ? error.message : 'Не удалось прочитать JSON набора.',
      }))
    }
  }

  function changeVUCCorrection(finding: SourceFinding, change: Partial<VUCCorrection>) {
    const key = `${finding.sheet}:${finding.row}`
    setVUCCorrections((current) => ({
      ...current,
      [key]: { sheet: finding.sheet!, row: finding.row, ...current[key], ...change },
    }))
    setPrepared((current) => ({ ...current, vuc: undefined }))
  }

  const loadActiveBase = useMutation({
    mutationFn: async (_source: Source) => getJSON<ActiveSource>('/api/dataset/active-source'),
    onMutate: (source) => resetBase(source),
    onSuccess: (result, source) => {
      selectBase(source, result.dataset, result.dataset_version_id)
      setPeriod(result.academic_period)
    },
    onError: (error, source) => setMessages((current) => ({ ...current, [source]: error.message })),
  })

  const [showOtherSources, setShowOtherSources] = useState(false)
  const haveAssignedSources = Object.values(files).some(Boolean)
  const sourceBusy =
    preview.isPending ||
    previewRooms.isPending ||
    previewEmployment.isPending ||
    previewExternalWindows.isPending ||
    previewVUC.isPending ||
    replace.isPending ||
    importCouncils.isPending ||
    importCalendars.isPending

  return (
    <section className="panel source-imports" aria-labelledby="source-imports-title">
      <span className="eyebrow">ИМПОРТ И СВЕРКА</span>
      <h2 id="source-imports-title">Файлы для расписания</h2>
      <p>Загрузите всё сразу. Если один файл не откроется, остальные можно проверить отдельно.</p>
      {!canManage ? (
        <p role="status">Загрузка и замена источников доступны только администраторам.</p>
      ) : (
        <>
          <BulkSourceUpload
            sources={SOURCES}
            currentFiles={files}
            sourceMessages={messages}
            appliedSources={appliedSources}
            onAssign={assignFile}
            onOpenDataset={onOpenDataset}
            historyHref={historyHref}
            disabled={sourceBusy}
          />
          <details className="source-import-period">
            <summary>Указать учебный период</summary>
            <label>
              Учебный период{' '}
              <input
                value={period}
                maxLength={120}
                onChange={(event) => setPeriod(event.target.value)}
                placeholder="2026/27 · осень"
              />
            </label>
          </details>
          {haveAssignedSources && (
            <h3 className="source-previews-title">Проверка назначенных файлов</h3>
          )}
          <button
            type="button"
            className="quiet-button"
            aria-expanded={showOtherSources}
            aria-controls="source-preview-cards"
            onClick={() => setShowOtherSources(!showOtherSources)}
          >
            {showOtherSources ? 'Скрыть неназначенные источники' : 'Настроить источники вручную'}
          </button>
          <div className="source-import-grid" id="source-preview-cards">
            {SOURCES.map((source) => {
              const file = files[source.id]
              const base = bases[source.id]
              const baseVersion = baseVersions[source.id]
              const rows = issues[source.id] ?? []
              const previewing = preview.isPending && preview.variables?.source === source.id
              const busy = sourceBusy || loadActiveBase.isPending
              return (
                <article
                  className="source-import-card"
                  hidden={!showOtherSources && !file && !base && !messages[source.id]}
                  key={source.id}
                  aria-labelledby={`source-${source.id}`}
                >
                  <h3 id={`source-${source.id}`}>{source.title}</h3>
                  <p>{source.description}</p>
                  {!file && source.mode !== 'existing' && (
                    <p className="muted">Добавьте файл в список выше или выберите его отдельно.</p>
                  )}
                  {['workload', 'ofp', 'rooms', 'employment', 'external-windows', 'vuc'].includes(
                    source.id,
                  ) && (
                    <>
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => loadActiveBase.mutate(source.id)}
                      >
                        Использовать активную версию
                      </button>
                      <details>
                        <summary>Выбрать другой базовый набор</summary>
                        <label>
                          Базовый JSON набора{' '}
                          <input
                            type="file"
                            accept=".json,application/json"
                            aria-label={`${source.title}: базовый JSON набора`}
                            disabled={busy}
                            onChange={(event) => void chooseBase(source.id, event)}
                          />
                        </label>
                      </details>
                      {source.id === 'external-windows' ? (
                        <details>
                          <summary>Выбрать отдельный файл</summary>
                          <label>
                            JSON подтверждённых окон{' '}
                            <input
                              type="file"
                              accept=".json,application/json"
                              aria-label="JSON подтверждённых окон внешних совместителей"
                              disabled={sourceBusy}
                              onChange={(event) => chooseFile(source.id, event)}
                            />
                          </label>
                        </details>
                      ) : (
                        <details>
                          <summary>Выбрать отдельный файл</summary>
                          <label>
                            Книга источника{' '}
                            <input
                              type="file"
                              accept=".xls,.xlsx,.xlsm"
                              aria-label={`${source.title}: книга источника`}
                              disabled={sourceBusy}
                              onChange={(event) => chooseFile(source.id, event)}
                            />
                          </label>
                        </details>
                      )}
                      {source.id === 'ofp' && (
                        <ExternalFacts
                          title="Факты из книги ОФП"
                          facts={portablePERows(
                            ofpRows,
                            new Set(
                              rows
                                .filter((row) => row.code === 'clock_differs_from_grid')
                                .map((row) => `${row.sheet}:${row.row}`),
                            ),
                          )}
                        />
                      )}
                      {['workload', 'ofp'].includes(source.id) && (
                        <>
                          <button
                            type="button"
                            disabled={!file || !base || busy}
                            onClick={() =>
                              preview.mutate({
                                source: source.id,
                                file: file!,
                                base: base!,
                                baseVersion,
                              })
                            }
                          >
                            {previewing ? 'Проверяем…' : 'Предпросмотр'}
                          </button>
                          {prepared[source.id] && (
                            <button
                              type="button"
                              disabled={busy}
                              onClick={() =>
                                replace.mutate({ source: source.id, ...prepared[source.id]! })
                              }
                            >
                              Заменить активную версию
                            </button>
                          )}
                        </>
                      )}
                      {source.id === 'rooms' && (
                        <>
                          {roomLabels.buildings.map((label) => (
                            <label key={`building-${label}`}>
                              Корпус «{label}»{' '}
                              <select
                                value={roomMappings.buildings[label] ?? ''}
                                onChange={(event) => {
                                  setRoomMappings((current) => ({
                                    ...current,
                                    buildings: {
                                      ...current.buildings,
                                      [label]: event.target.value,
                                    },
                                  }))
                                  setPrepared((current) => ({ ...current, rooms: undefined }))
                                }}
                              >
                                <option value="">Сопоставить…</option>
                                {base?.buildings.map((building) => (
                                  <option value={building.key} key={building.key}>
                                    {building.name} ({building.key})
                                  </option>
                                ))}
                              </select>
                            </label>
                          ))}
                          {roomLabels.types.map((label) => (
                            <label key={`type-${label}`}>
                              Тип «{label}»{' '}
                              <select
                                value={roomMappings.types[label] ?? ''}
                                onChange={(event) => {
                                  setRoomMappings((current) => ({
                                    ...current,
                                    types: { ...current.types, [label]: event.target.value },
                                  }))
                                  setPrepared((current) => ({ ...current, rooms: undefined }))
                                }}
                              >
                                <option value="">Сопоставить…</option>
                                {base?.room_types.map((type) => (
                                  <option value={type.code} key={type.code}>
                                    {type.name} ({type.code})
                                  </option>
                                ))}
                              </select>
                            </label>
                          ))}
                          <button
                            type="button"
                            disabled={!file || !base || busy}
                            onClick={() =>
                              previewRooms.mutate({ file: file!, base: base!, baseVersion })
                            }
                          >
                            {previewRooms.isPending ? 'Проверяем…' : 'Предпросмотр аудиторий'}
                          </button>
                          {roomCounts && (
                            <p role="status">
                              Строк в источнике: {roomCounts.rows} · пригодны для назначения:{' '}
                              {roomCounts.eligible} · исключены: {roomCounts.excluded}.
                            </p>
                          )}
                          {roomFindings.length > 0 && (
                            <SourceFindingList
                              datasetEditorHref={datasetEditorHref}
                              source="rooms"
                              title="Замечания по книге аудиторий"
                              findings={roomFindings}
                              disabled={!file || !base || busy}
                              onRecheck={() =>
                                previewRooms.mutate({ file: file!, base: base!, baseVersion })
                              }
                            />
                          )}
                          {prepared.rooms && (
                            <button
                              type="button"
                              disabled={busy}
                              onClick={() =>
                                replace.mutate({ source: 'rooms', ...prepared.rooms! })
                              }
                            >
                              Заменить активную версию
                            </button>
                          )}
                        </>
                      )}
                      {source.id === 'employment' && (
                        <>
                          <button
                            type="button"
                            disabled={!file || !base || busy}
                            onClick={() =>
                              previewEmployment.mutate({ file: file!, base: base!, baseVersion })
                            }
                          >
                            {previewEmployment.isPending ? 'Проверяем…' : 'Предпросмотр занятости'}
                          </button>
                          {employmentFindings.length > 0 && (
                            <SourceFindingList
                              datasetEditorHref={datasetEditorHref}
                              source="employment"
                              title="Сверка записей занятости"
                              findings={employmentFindings}
                              disabled={!file || !base || busy}
                              onRecheck={() =>
                                previewEmployment.mutate({ file: file!, base: base!, baseVersion })
                              }
                            />
                          )}
                          {prepared.employment && (
                            <button
                              type="button"
                              disabled={busy}
                              onClick={() =>
                                replace.mutate({ source: 'employment', ...prepared.employment! })
                              }
                            >
                              Заменить активную версию
                            </button>
                          )}
                        </>
                      )}
                      {source.id === 'external-windows' && (
                        <>
                          <button
                            type="button"
                            disabled={!file || !base || busy}
                            onClick={() =>
                              previewExternalWindows.mutate({
                                file: file!,
                                base: base!,
                                baseVersion,
                              })
                            }
                          >
                            {previewExternalWindows.isPending
                              ? 'Проверяем…'
                              : 'Предпросмотр индивидуальных окон'}
                          </button>
                          {externalWindowFindings.length > 0 && (
                            <SourceFindingList
                              datasetEditorHref={datasetEditorHref}
                              source="external-windows"
                              title="Сверка индивидуальных окон"
                              findings={externalWindowFindings}
                              disabled={!file || !base || busy}
                              onRecheck={() =>
                                previewExternalWindows.mutate({
                                  file: file!,
                                  base: base!,
                                  baseVersion,
                                })
                              }
                            />
                          )}
                          {prepared['external-windows'] && (
                            <button
                              type="button"
                              disabled={busy}
                              onClick={() =>
                                replace.mutate({
                                  source: 'external-windows',
                                  ...prepared['external-windows']!,
                                })
                              }
                            >
                              Заменить активную версию
                            </button>
                          )}
                        </>
                      )}
                      {source.id === 'vuc' && (
                        <>
                          <button
                            type="button"
                            disabled={!file || !base || busy}
                            onClick={() =>
                              previewVUC.mutate({ file: file!, base: base!, baseVersion })
                            }
                          >
                            {previewVUC.isPending ? 'Проверяем…' : 'Предпросмотр дней ВУЦ'}
                          </button>
                          {base &&
                            vucFindings.some(
                              (finding) =>
                                finding.row > 0 &&
                                (finding.status === 'unresolved' ||
                                  finding.code === 'row_corrected' ||
                                  finding.code === 'row_excluded'),
                            ) && (
                              <div>
                                <h4>Ручное сопоставление строк</h4>
                                <datalist id="vuc-group-options">
                                  {base.groups.map((group) => (
                                    <option key={group.key} value={group.key} />
                                  ))}
                                </datalist>
                                {vucFindings
                                  .filter(
                                    (finding) =>
                                      finding.row > 0 &&
                                      finding.sheet &&
                                      (finding.status === 'unresolved' ||
                                        finding.code === 'row_corrected' ||
                                        finding.code === 'row_excluded'),
                                  )
                                  .map((finding) => {
                                    const key = `${finding.sheet}:${finding.row}`
                                    const correction = vucCorrections[key]
                                    return (
                                      <fieldset key={`${key}-${finding.code}`}>
                                        <legend>
                                          {finding.sheet}, строка {finding.row}
                                        </legend>
                                        <p>
                                          {finding.source_group || 'Группа отсутствует'} ·{' '}
                                          {finding.source_day || 'День отсутствует'}
                                        </p>
                                        <label>
                                          Группа из нагрузки{' '}
                                          <input
                                            list="vuc-group-options"
                                            value={correction?.group ?? ''}
                                            disabled={correction?.exclude}
                                            onChange={(event) =>
                                              changeVUCCorrection(finding, {
                                                group: event.target.value,
                                              })
                                            }
                                          />
                                        </label>
                                        <label>
                                          Подтверждённый день{' '}
                                          <select
                                            value={correction?.day ?? ''}
                                            disabled={correction?.exclude}
                                            onChange={(event) =>
                                              changeVUCCorrection(finding, {
                                                day: event.target.value,
                                              })
                                            }
                                          >
                                            <option value="">Оставить день источника</option>
                                            {['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU'].map(
                                              (day, index) => (
                                                <option key={day} value={day}>
                                                  {
                                                    [
                                                      'Понедельник',
                                                      'Вторник',
                                                      'Среда',
                                                      'Четверг',
                                                      'Пятница',
                                                      'Суббота',
                                                      'Воскресенье',
                                                    ][index]
                                                  }
                                                </option>
                                              ),
                                            )}
                                          </select>
                                        </label>
                                        <label>
                                          <input
                                            type="checkbox"
                                            checked={!!correction?.exclude}
                                            onChange={(event) =>
                                              changeVUCCorrection(finding, {
                                                exclude: event.target.checked,
                                                group: '',
                                                day: '',
                                              })
                                            }
                                          />{' '}
                                          Исключить строку из импорта
                                        </label>
                                      </fieldset>
                                    )
                                  })}
                                <button
                                  type="button"
                                  disabled={!file || busy}
                                  onClick={() =>
                                    previewVUC.mutate({ file: file!, base, baseVersion })
                                  }
                                >
                                  Проверить ручные сопоставления
                                </button>
                              </div>
                            )}
                          {prepared.vuc && (
                            <ExternalFacts
                              title="Импортируемые дни ВУЦ"
                              facts={prepared.vuc.dataset.groups
                                .filter((group) => Boolean(group.vuc_day))
                                .map((group) => ({
                                  group: group.key,
                                  label: 'ВУЦ',
                                  weekday: group.vuc_day,
                                  reason: 'Весь день; время не задано',
                                }))}
                            />
                          )}
                          {vucFindings.length > 0 && (
                            <SourceFindingList
                              datasetEditorHref={datasetEditorHref}
                              source="vuc"
                              title="Сверка дней ВУЦ"
                              findings={vucFindings}
                              disabled={!file || !base || busy}
                              onRecheck={() =>
                                previewVUC.mutate({ file: file!, base: base!, baseVersion })
                              }
                            />
                          )}
                          {prepared.vuc && (
                            <button
                              type="button"
                              disabled={busy}
                              onClick={() => replace.mutate({ source: 'vuc', ...prepared.vuc! })}
                            >
                              Заменить активную версию
                            </button>
                          )}
                        </>
                      )}
                      {file && <span>Выбран: {file.name}</span>}
                    </>
                  )}
                  {source.id === 'councils' && (
                    <>
                      <details>
                        <summary>Выбрать отдельный файл советов</summary>
                        <label>
                          Книга состава советов{' '}
                          <input
                            type="file"
                            accept=".xls,.xlsx,.xlsm"
                            aria-label="Книга состава советов"
                            disabled={sourceBusy}
                            onChange={(event) => chooseFile('councils', event)}
                          />
                        </label>
                      </details>
                      {councilFile && <span>Выбран: {councilFile.name}</span>}
                      <label>
                        Идентификатор импорта (латиница, цифры, дефис или подчёркивание){' '}
                        <input
                          value={councilSource}
                          maxLength={32}
                          onChange={(event) => setCouncilSource(event.target.value)}
                        />
                      </label>
                      <label>
                        С даты{' '}
                        <input
                          type="date"
                          value={councilFrom}
                          onChange={(event) => setCouncilFrom(event.target.value)}
                        />
                      </label>
                      <label>
                        По дату{' '}
                        <input
                          type="date"
                          value={councilTo}
                          onChange={(event) => setCouncilTo(event.target.value)}
                        />
                      </label>
                      <label>
                        Названия советов из книги (по одному на строку){' '}
                        <textarea
                          value={councilNames}
                          onChange={(event) => setCouncilNames(event.target.value)}
                          rows={3}
                        />
                      </label>
                      <label>
                        Дата заседания (или выберите день недели){' '}
                        <input
                          type="date"
                          value={councilDate}
                          onChange={(event) => {
                            setCouncilDate(event.target.value)
                            if (event.target.value) setCouncilWeekday('')
                          }}
                        />
                      </label>
                      <label>
                        День недели для повторяющихся заседаний{' '}
                        <select
                          value={councilWeekday}
                          onChange={(event) => {
                            setCouncilWeekday(event.target.value)
                            if (event.target.value) setCouncilDate('')
                          }}
                        >
                          <option value="">Не выбран</option>
                          {[
                            'Воскресенье',
                            'Понедельник',
                            'Вторник',
                            'Среда',
                            'Четверг',
                            'Пятница',
                            'Суббота',
                          ].map((day, index) => (
                            <option value={index} key={day}>
                              {day}
                            </option>
                          ))}
                        </select>
                      </label>
                      <label>
                        Недели месяца (необязательно, через запятую){' '}
                        <input
                          value={councilWeeks}
                          onChange={(event) => setCouncilWeeks(event.target.value)}
                          placeholder="например, 1,3"
                        />
                      </label>
                      <label>
                        Пары (необязательно, через запятую; пусто — весь день){' '}
                        <input
                          value={councilPeriods}
                          onChange={(event) => setCouncilPeriods(event.target.value)}
                          placeholder="например, 2,3"
                        />
                      </label>
                      <button
                        type="button"
                        disabled={
                          !councilFile ||
                          !councilSource.trim() ||
                          !councilFrom ||
                          !councilTo ||
                          !councilNames.trim() ||
                          (!councilDate && councilWeekday === '') ||
                          importCouncils.isPending
                        }
                        onClick={() => importCouncils.mutate()}
                      >
                        {importCouncils.isPending ? 'Импортируем…' : 'Импортировать советы'}
                      </button>
                      {councilFindings.length > 0 && (
                        <ul aria-label="Результаты импорта совета">
                          {councilFindings.map((finding, index) => (
                            <li key={`${finding.sheet}-${finding.row}-${index}`}>
                              {finding.sheet ? `${finding.sheet}, ` : ''}строка {finding.row}:{' '}
                              {finding.status}; затронуто пар — {finding.slots}
                            </li>
                          ))}
                        </ul>
                      )}
                    </>
                  )}
                  {source.id === 'calendar' && (
                    <>
                      <details>
                        <summary>Выбрать отдельный файл календарей</summary>
                        <label>
                          JSON календаря или массива календарей{' '}
                          <input
                            type="file"
                            accept=".json,application/json"
                            aria-label="JSON календарей групп"
                            disabled={sourceBusy}
                            onChange={(event) => chooseFile('calendar', event)}
                          />
                        </label>
                      </details>
                      {calendarFile && <span>Выбран: {calendarFile.name}</span>}
                      <button
                        type="button"
                        disabled={!calendarFile || importCalendars.isPending}
                        onClick={() => importCalendars.mutate()}
                      >
                        {importCalendars.isPending ? 'Сохраняем…' : 'Загрузить календари'}
                      </button>
                      {calendarFindings.length > 0 && (
                        <ul aria-label="Результаты импорта календарей">
                          {calendarFindings.map((finding) => (
                            <li key={finding}>{finding}</li>
                          ))}
                        </ul>
                      )}
                    </>
                  )}
                  {source.mode === 'existing' &&
                    (historyHref ? (
                      <Link className="quiet-button" to={historyHref}>
                        Открыть проверку истории
                      </Link>
                    ) : (
                      <a className="quiet-button" href={`#${source.jump}`}>
                        Открыть проверку истории
                      </a>
                    ))}
                  {source.mode === 'unavailable' && (
                    <p role="status">
                      Импорт недоступен в интерфейсе: серверного API для этого источника пока нет;
                      данные не меняются.
                    </p>
                  )}
                  {messages[source.id] && (
                    <p role="status" aria-live="polite">
                      {messages[source.id]}
                    </p>
                  )}
                  {replacementImpact && prepared[source.id] && (
                    <p role="status">
                      {replacementImpact.description} Будет архивировано расписаний:{' '}
                      {replacementImpact.schedules_to_archive}. Стадии пересчёта по источникам не
                      определяются.
                    </p>
                  )}
                  {rows.length > 0 && (
                    <div>
                      <label>
                        Фильтр замечаний{' '}
                        <select
                          aria-label={`${source.title}: фильтр замечаний`}
                          onChange={(event) =>
                            setMessages((current) => ({
                              ...current,
                              [`${source.id}-filter` as Source]: event.target.value,
                            }))
                          }
                        >
                          <option value="all">Все</option>
                          <option value="warning">Требуют внимания</option>
                          <option value="error">Ошибки</option>
                        </select>
                      </label>
                      <ul>
                        {rows
                          .filter((row) => {
                            const filter =
                              (messages as Record<string, string | undefined>)[
                                `${source.id}-filter`
                              ] ?? 'all'
                            const blocking =
                              row.blocking ??
                              /error|invalid|missing|unknown/i.test(
                                `${row.status} ${row.code} ${row.codes}`,
                              )
                            return filter === 'all' || (filter === 'error' ? blocking : !blocking)
                          })
                          .map((row, index) => (
                            <li
                              id={`source-row-${source.id}-${row.row}-${index}`}
                              key={`${row.sheet}-${row.row}-${index}`}
                            >
                              <a href={`#source-row-${source.id}-${row.row}-${index}`}>
                                {row.sheet ? `${row.sheet}, ` : ''}строка {row.row}
                              </a>{' '}
                              · {row.blocking && 'Требует сверки · '}
                              {[
                                row.status,
                                row.code &&
                                  (source.id === 'ofp'
                                    ? (ofpIssueLabel[row.code] ?? row.code)
                                    : row.code),
                                ...(row.codes ?? []),
                              ]
                                .filter(Boolean)
                                .join(' · ') || 'Замечание'}{' '}
                              · <EditorLink href={datasetEditorHref} />{' '}
                              <button
                                type="button"
                                disabled={!file || !base || busy}
                                onClick={() =>
                                  preview.mutate({
                                    source: source.id,
                                    file: file!,
                                    base: base!,
                                    baseVersion,
                                  })
                                }
                              >
                                Повторить проверку файла
                              </button>
                            </li>
                          ))}
                      </ul>
                    </div>
                  )}
                </article>
              )
            })}
          </div>
        </>
      )}
    </section>
  )
}
