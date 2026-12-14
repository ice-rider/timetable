import { useState, type ChangeEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { importDataset, readDataset, type PortableDataset, type DatasetImportCounts } from '@/entities/dataset'
import { ApiError, getJSON, postJSON, putJSON } from '@/shared/api'

type Source = 'workload' | 'rooms' | 'councils' | 'employment' | 'ofp' | 'calendar' | 'history'
type ImportCounts = Pick<DatasetImportCounts, 'groups' | 'teachers' | 'rooms' | 'lessons'>

type PreviewRow = { sheet?: string; row: number; status?: string; code?: string; codes?: string[] }
type CouncilFinding = { sheet?: string; row: number; status: string; slots: number }
type GroupCalendarInput = { key: string; [field: string]: unknown }
type SourceFinding = { sheet?: string; row: number; code: string; message: string; status: string }
type ReplacementImpact = { active_dataset_version_id?: number; schedules_to_archive: number; description: string }
type RoomPreview = { dataset: PortableDataset | null; findings: SourceFinding[]; source_buildings: string[]; source_room_types: string[]; can_replace: boolean; rooms_added?: number; rooms_updated?: number; replacement_impact: ReplacementImpact }
type EmploymentPreview = { dataset: PortableDataset | null; findings: SourceFinding[]; can_replace: boolean; replacement_impact: ReplacementImpact }

function SourceFindingList({ source, title, findings, disabled, onRecheck }: {
  source: 'rooms' | 'employment'
  title: string
  findings: SourceFinding[]
  disabled: boolean
  onRecheck: () => void
}) {
  const [filter, setFilter] = useState('all')
  const rows = findings.filter((finding) => filter === 'all' || (filter === 'error' ? finding.status === 'unresolved' : finding.status !== 'unresolved'))
  return <div>
    <label>Фильтр замечаний <select aria-label={`${title}: фильтр замечаний`} value={filter} onChange={(event) => setFilter(event.target.value)}><option value="all">Все</option><option value="warning">Требуют внимания</option><option value="error">Ошибки</option></select></label>
    <ul aria-label={title}>{rows.map((finding, index) => {
      const id = `source-row-${source}-${finding.row}-${index}`
      return <li id={id} key={`${finding.sheet}-${finding.row}-${finding.code}-${index}`}>
        <a href={`#${id}`}>{finding.sheet ? `${finding.sheet}, ` : ''}строка {finding.row}</a> · {finding.status} · {finding.message} · <a href="#dataset-editor">открыть редактор набора</a>{' '}
        <button type="button" disabled={disabled} onClick={onRecheck}>Повторить проверку файла</button>
      </li>
    })}</ul>
  </div>
}

const SOURCES: { id: Source; title: string; description: string; mode: 'workbook' | 'dataset' | 'existing' | 'unavailable'; jump?: string }[] = [
  { id: 'workload', title: 'Учебная нагрузка', description: 'Проверка книги и строк до замены активной версии данных.', mode: 'workbook' },
  { id: 'rooms', title: 'Аудитории', description: 'Разбор книги аудиторий с явным сопоставлением корпусов и типов с базовым набором.', mode: 'workbook' },
  { id: 'councils', title: 'Советы', description: 'Импорт книги состава совета и применяемых к нему дат и пар.', mode: 'workbook' },
  { id: 'employment', title: 'Совместители и доступность', description: 'Сверка книги занятости и предпросмотр окон, которые можно записать в доступность преподавателя.', mode: 'workbook' },
  { id: 'ofp', title: 'ОФП', description: 'Предпросмотр книги и замечаний. Результат применяется только после подтверждения замены набора.', mode: 'workbook' },
  { id: 'calendar', title: 'Календари групп', description: 'Загрузка JSON со списком календарей через API групповых календарей.', mode: 'dataset' },
  { id: 'history', title: 'История расписаний', description: 'Загрузка исторических книг и ручная сверка совпадений.', mode: 'existing', jump: 'history-review' },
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

function countsText(counts: ImportCounts) {
  return `${counts.groups} групп · ${counts.teachers} преподавателей · ${counts.rooms} аудиторий · ${counts.lessons} занятий`
}

export function SourceImports({ onImported, canManage }: { onImported: (counts: DatasetImportCounts) => void; canManage: boolean }) {
  const [files, setFiles] = useState<Partial<Record<Source, File>>>({})
  const [bases, setBases] = useState<Partial<Record<Source, PortableDataset>>>({})
  const [issues, setIssues] = useState<Partial<Record<Source, PreviewRow[]>>>({})
  const [messages, setMessages] = useState<Partial<Record<Source, string>>>({})
  const [period, setPeriod] = useState('')
  const [disciplines, setDisciplines] = useState<string[]>([])
  const [prepared, setPrepared] = useState<Partial<Record<Source, PortableDataset>>>({})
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
  const [roomMappings, setRoomMappings] = useState<{ buildings: Record<string, string>; types: Record<string, string> }>({ buildings: {}, types: {} })
  const [roomLabels, setRoomLabels] = useState<{ buildings: string[]; types: string[] }>({ buildings: [], types: [] })
  const [roomFindings, setRoomFindings] = useState<SourceFinding[]>([])
  const [employmentFindings, setEmploymentFindings] = useState<SourceFinding[]>([])
  const [replacementImpact, setReplacementImpact] = useState<ReplacementImpact>()
  const preview = useMutation({
    mutationFn: async ({ source, file, base }: { source: Source; file: File; base: PortableDataset }) => {
      const workbook = await workbookBytes(file)
      if (source === 'workload') {
        const types = base.room_types.map((entry) => entry.code)
        const roomTypes = { lecture: types[0], seminar: types[1] ?? types[0], lab: types[2] ?? types[0] }
        return postJSON<{ dataset: PortableDataset; rows: PreviewRow[] }>('/api/dataset/workload/preview', { workbook, base, room_types: roomTypes })
      }
      return postJSON<{ dataset: PortableDataset; issues: PreviewRow[] }>('/api/dataset/ofp/preview', {
        workbook, dataset: base, disciplines,
      })
    },
    onSuccess: (result, variables) => {
      const rows = 'rows' in result ? result.rows : result.issues
      setPrepared((current) => ({ ...current, [variables.source]: result.dataset }))
      setIssues((current) => ({ ...current, [variables.source]: rows }))
      setMessages((current) => ({ ...current, [variables.source]: `Предпросмотр готов: ${rows.length} замечаний. Активные расписания останутся сохранёнными при замене.` }))
      void getJSON<ReplacementImpact>('/api/dataset/replacement-impact').then(setReplacementImpact).catch(() => undefined)
    },
    onError: (error, variables) => setMessages((current) => ({ ...current, [variables.source]: error instanceof ApiError ? error.message : 'Предпросмотр не выполнен. Другие источники не затронуты.' })),
  })
  const replace = useMutation({
    mutationFn: async ({ source, dataset }: { source: Source; dataset: PortableDataset }) => {
      const impact = await getJSON<ReplacementImpact>('/api/dataset/replacement-impact')
      setReplacementImpact(impact)
      if (!window.confirm(`${impact.description}\nК активации подготовлено расписаний: ${impact.schedules_to_archive}. Этапы пересчёта по этим данным не определяются. Продолжить?`)) return null
      return importDataset(dataset, period || `${source} import`)
    },
    onSuccess: (counts, variables) => {
      if (!counts) return
      onImported(counts)
      setPrepared((current) => ({ ...current, [variables.source]: undefined }))
      setMessages((current) => ({ ...current, [variables.source]: `Новая версия активирована: ${countsText(counts)}. Предыдущие расписания сохранены.` }))
    },
    onError: (error, variables) => setMessages((current) => ({ ...current, [variables.source]: error instanceof ApiError ? error.message : 'Замена не выполнена; активные данные не изменены.' })),
  })
  const previewRooms = useMutation({
    mutationFn: async ({ file, base }: { file: File; base: PortableDataset }) => postJSON<RoomPreview>('/api/dataset/rooms/preview', {
      workbook: await workbookBytes(file), base,
      building_keys: roomMappings.buildings, room_type_codes: roomMappings.types,
    }),
    onSuccess: (result, variables) => {
      setRoomLabels({ buildings: result.source_buildings, types: result.source_room_types })
      setRoomMappings((current) => ({
        buildings: Object.fromEntries(result.source_buildings.map((label) => [label, current.buildings[label] ?? variables.base.buildings.find((entry) => entry.key === label || entry.name === label)?.key ?? ''])),
        types: Object.fromEntries(result.source_room_types.map((label) => [label, current.types[label] ?? variables.base.room_types.find((entry) => entry.code === label || entry.name === label)?.code ?? ''])),
      }))
      setRoomFindings(result.findings)
      setReplacementImpact(result.replacement_impact)
      setPrepared((current) => ({ ...current, rooms: result.can_replace ? result.dataset ?? undefined : undefined }))
      setMessages((current) => ({ ...current, rooms: result.can_replace
        ? `Предпросмотр: добавлено ${result.rooms_added ?? 0}, обновлено ${result.rooms_updated ?? 0}; текущих расписаний к архивированию — ${result.replacement_impact.schedules_to_archive}.`
        : 'Предпросмотр требует сопоставления или ручной сверки строк; замена пока закрыта.' }))
    },
    onError: (error) => setMessages((current) => ({ ...current, rooms: error instanceof Error ? error.message : 'Предпросмотр аудиторий не выполнен.' })),
  })
  const previewEmployment = useMutation({
    mutationFn: async ({ file, base }: { file: File; base: PortableDataset }) => postJSON<EmploymentPreview>('/api/dataset/employment/preview', {
      workbook: await workbookBytes(file), base,
    }),
    onSuccess: (result) => {
      setEmploymentFindings(result.findings)
      setReplacementImpact(result.replacement_impact)
      setPrepared((current) => ({ ...current, employment: result.can_replace ? result.dataset ?? undefined : undefined }))
      setMessages((current) => ({ ...current, employment: result.can_replace
        ? `Предпросмотр готов; к архивированию ${result.replacement_impact.schedules_to_archive} текущих расписаний.`
        : 'Есть строки, которые нельзя безопасно представить в наборе; замена закрыта до ручной сверки.' }))
    },
    onError: (error) => setMessages((current) => ({ ...current, employment: error instanceof Error ? error.message : 'Предпросмотр занятости не выполнен.' })),
  })
  const importCouncils = useMutation({
    mutationFn: async () => {
      const weeks = councilWeeks.trim() ? councilWeeks.split(',').map((part) => Number(part.trim())) : []
      const periods = councilPeriods.trim() ? councilPeriods.split(',').map((part) => Number(part.trim())) : []
      if (weeks.some((value) => !Number.isInteger(value) || value < 1 || value > 5) || periods.some((value) => !Number.isInteger(value) || value < 1 || value > 16)) {
        throw new Error('Недели месяца должны быть от 1 до 5, номера пар — от 1 до 16.')
      }
      const councils = councilNames.split('\n').map((name) => name.trim()).filter(Boolean)
      if (councils.length === 0) throw new Error('Укажите хотя бы одно название совета из книги.')
      return putJSON<CouncilFinding[]>('/api/council-availability', {
        workbook: await workbookBytes(councilFile!), source: councilSource.trim(), from: councilFrom, to: councilTo,
        meetings: councils.map((council) => ({ council, ...(councilDate ? { date: councilDate } : { weekday: Number(councilWeekday), weeks_of_month: weeks }), periods })),
      })
    },
    onSuccess: (findings) => {
      setCouncilFindings(findings)
      setMessages((current) => ({ ...current, councils: `Импорт завершён: ${findings.filter((row) => row.status === 'imported').length} преподавателей обработано; замечаний ${findings.filter((row) => row.status !== 'imported').length}.` }))
    },
    onError: (error) => setMessages((current) => ({ ...current, councils: error instanceof Error ? error.message : 'Импорт совета не выполнен.' })),
  })
  const importCalendars = useMutation({
    mutationFn: async () => {
      const parsed = JSON.parse(await calendarFile!.text()) as GroupCalendarInput[] | GroupCalendarInput
      const calendars = Array.isArray(parsed) ? parsed : [parsed]
      if (!calendars.length || calendars.some((calendar) => !calendar || typeof calendar.key !== 'string' || !calendar.key.trim())) {
        throw new Error('Ожидается календарь или массив календарей с полем key.')
      }
      const findings: string[] = []
      for (const calendar of calendars) {
        try {
          await putJSON(`/api/group-calendars/${encodeURIComponent(calendar.key)}`, calendar)
          findings.push(`${calendar.key}: сохранён`)
        } catch (error) {
          findings.push(`${calendar.key}: ошибка — ${error instanceof Error ? error.message : 'запрос не выполнен'}`)
        }
      }
      return findings
    },
    onSuccess: (findings) => {
      setCalendarFindings(findings)
      setMessages((current) => ({ ...current, calendar: `Обработано календарей: ${findings.length}; ошибок: ${findings.filter((item) => item.includes(': ошибка')).length}.` }))
    },
    onError: (error) => setMessages((current) => ({ ...current, calendar: error instanceof Error ? error.message : 'Импорт календарей не выполнен.' })),
  })

  async function chooseFile(source: Source, event: ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0]
    event.currentTarget.value = ''
    if (!file) return
    setFiles((current) => ({ ...current, [source]: file }))
    setPrepared((current) => ({ ...current, [source]: undefined }))
    setIssues((current) => ({ ...current, [source]: [] }))
    if (source === 'rooms') setRoomFindings([])
    if (source === 'employment') setEmploymentFindings([])
    setMessages((current) => ({ ...current, [source]: `Файл выбран: ${file.name}` }))
  }

  async function chooseBase(source: Source, event: ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0]
    event.currentTarget.value = ''
    if (!file) return
    setBases((current) => ({ ...current, [source]: undefined }))
    setPrepared((current) => ({ ...current, [source]: undefined }))
    setIssues((current) => ({ ...current, [source]: [] }))
    if (source === 'rooms') {
      setRoomMappings({ buildings: {}, types: {} })
      setRoomLabels({ buildings: [], types: [] })
      setRoomFindings([])
    }
    if (source === 'employment') setEmploymentFindings([])
    setMessages((current) => ({ ...current, [source]: 'Читаем базовый набор…' }))
    try {
      const base = readDataset(JSON.parse(await file.text()))
      setBases((current) => ({ ...current, [source]: base }))
      if (source === 'ofp') setDisciplines(base.disciplines.map((item) => item.key))
      setMessages((current) => ({ ...current, [source]: `Базовый набор загружен: ${base.name}` }))
    } catch (error) {
      setMessages((current) => ({ ...current, [source]: error instanceof Error ? error.message : 'Не удалось прочитать JSON набора.' }))
    }
  }

  return <section className="panel source-imports" aria-labelledby="source-imports-title">
    <span className="eyebrow">ИМПОРТ И СВЕРКА</span>
    <h2 id="source-imports-title">Источники данных</h2>
    <p>Операции выполняются отдельно. Ошибка одного файла не отменяет результаты остальных источников.</p>
    {!canManage ? <p role="status">Загрузка и замена источников доступны только администраторам.</p> : <>
    <label>Учебный период <input value={period} maxLength={120} onChange={(event) => setPeriod(event.target.value)} placeholder="2026/27 · осень" /></label>
    <div className="source-import-grid">
      {SOURCES.map((source) => {
        const file = files[source.id]
        const base = bases[source.id]
        const rows = issues[source.id] ?? []
        const previewing = preview.isPending && preview.variables?.source === source.id
        const replacing = replace.isPending && replace.variables?.source === source.id
        const busy = previewing || replacing
        return <article className="source-import-card" key={source.id} aria-labelledby={`source-${source.id}`}>
          <h3 id={`source-${source.id}`}>{source.title}</h3>
          <p>{source.description}</p>
          {['workload', 'ofp', 'rooms', 'employment'].includes(source.id) && <>
            <label>Базовый JSON набора <input type="file" accept=".json,application/json" aria-label={`${source.title}: базовый JSON набора`} onChange={(event) => void chooseBase(source.id, event)} /></label>
            <label>Книга источника <input type="file" accept=".xlsx,.xlsm" aria-label={`${source.title}: книга источника`} onChange={(event) => void chooseFile(source.id, event)} /></label>
            {source.id === 'ofp' && base && <fieldset><legend>Дисциплины ОФП</legend>{base.disciplines.map((item) => <label key={item.key}><input type="checkbox" checked={disciplines.includes(item.key)} onChange={(event) => {
              setDisciplines((current) => event.target.checked ? [...current, item.key] : current.filter((key) => key !== item.key))
              setPrepared((current) => ({ ...current, ofp: undefined }))
              setIssues((current) => ({ ...current, ofp: [] }))
              setMessages((current) => ({ ...current, ofp: 'Выбор дисциплин изменён. Выполните предпросмотр повторно.' }))
            }} /> {item.name}</label>)}</fieldset>}
            {['workload', 'ofp'].includes(source.id) && <>
              <button type="button" disabled={!file || !base || busy || (source.id === 'ofp' && disciplines.length === 0)} onClick={() => preview.mutate({ source: source.id, file: file!, base: base! })}>
                {previewing ? 'Проверяем…' : 'Предпросмотр'}
              </button>
              {prepared[source.id] && <button type="button" disabled={busy} onClick={() => replace.mutate({ source: source.id, dataset: prepared[source.id]! })}>Заменить активную версию</button>}
            </>}
            {source.id === 'rooms' && <>
              {roomLabels.buildings.map((label) => <label key={`building-${label}`}>Корпус «{label}» <select value={roomMappings.buildings[label] ?? ''} onChange={(event) => { setRoomMappings((current) => ({ ...current, buildings: { ...current.buildings, [label]: event.target.value } })); setPrepared((current) => ({ ...current, rooms: undefined })) }}><option value="">Сопоставить…</option>{base?.buildings.map((building) => <option value={building.key} key={building.key}>{building.name} ({building.key})</option>)}</select></label>)}
              {roomLabels.types.map((label) => <label key={`type-${label}`}>Тип «{label}» <select value={roomMappings.types[label] ?? ''} onChange={(event) => { setRoomMappings((current) => ({ ...current, types: { ...current.types, [label]: event.target.value } })); setPrepared((current) => ({ ...current, rooms: undefined })) }}><option value="">Сопоставить…</option>{base?.room_types.map((type) => <option value={type.code} key={type.code}>{type.name} ({type.code})</option>)}</select></label>)}
              <button type="button" disabled={!file || !base || previewRooms.isPending} onClick={() => previewRooms.mutate({ file: file!, base: base! })}>{previewRooms.isPending ? 'Проверяем…' : 'Предпросмотр аудиторий'}</button>
              {roomFindings.length > 0 && <SourceFindingList source="rooms" title="Замечания по книге аудиторий" findings={roomFindings} disabled={!file || !base || previewRooms.isPending} onRecheck={() => previewRooms.mutate({ file: file!, base: base! })} />}
              {prepared.rooms && <button type="button" onClick={() => replace.mutate({ source: 'rooms', dataset: prepared.rooms! })}>Заменить активную версию</button>}
            </>}
            {source.id === 'employment' && <>
              <button type="button" disabled={!file || !base || previewEmployment.isPending} onClick={() => previewEmployment.mutate({ file: file!, base: base! })}>{previewEmployment.isPending ? 'Проверяем…' : 'Предпросмотр занятости'}</button>
              {employmentFindings.length > 0 && <SourceFindingList source="employment" title="Сверка записей занятости" findings={employmentFindings} disabled={!file || !base || previewEmployment.isPending} onRecheck={() => previewEmployment.mutate({ file: file!, base: base! })} />}
              {prepared.employment && <button type="button" onClick={() => replace.mutate({ source: 'employment', dataset: prepared.employment! })}>Заменить активную версию</button>}
            </>}
            {file && <span>Выбран: {file.name}</span>}
          </>}
          {source.id === 'councils' && <>
            <label>Книга состава советов <input type="file" accept=".xlsx,.xlsm" aria-label="Книга состава советов" onChange={(event) => { setCouncilFile(event.currentTarget.files?.[0]); event.currentTarget.value = '' }} /></label>
            <label>Идентификатор импорта (латиница, цифры, дефис или подчёркивание) <input value={councilSource} maxLength={32} onChange={(event) => setCouncilSource(event.target.value)} /></label>
            <label>С даты <input type="date" value={councilFrom} onChange={(event) => setCouncilFrom(event.target.value)} /></label>
            <label>По дату <input type="date" value={councilTo} onChange={(event) => setCouncilTo(event.target.value)} /></label>
            <label>Названия советов из книги (по одному на строку) <textarea value={councilNames} onChange={(event) => setCouncilNames(event.target.value)} rows={3} /></label>
            <label>Дата заседания (или выберите день недели) <input type="date" value={councilDate} onChange={(event) => { setCouncilDate(event.target.value); if (event.target.value) setCouncilWeekday('') }} /></label>
            <label>День недели для повторяющихся заседаний <select value={councilWeekday} onChange={(event) => { setCouncilWeekday(event.target.value); if (event.target.value) setCouncilDate('') }}><option value="">Не выбран</option>{['Воскресенье', 'Понедельник', 'Вторник', 'Среда', 'Четверг', 'Пятница', 'Суббота'].map((day, index) => <option value={index} key={day}>{day}</option>)}</select></label>
            <label>Недели месяца (необязательно, через запятую) <input value={councilWeeks} onChange={(event) => setCouncilWeeks(event.target.value)} placeholder="например, 1,3" /></label>
            <label>Пары (необязательно, через запятую; пусто — весь день) <input value={councilPeriods} onChange={(event) => setCouncilPeriods(event.target.value)} placeholder="например, 2,3" /></label>
            <button type="button" disabled={!councilFile || !councilSource.trim() || !councilFrom || !councilTo || !councilNames.trim() || (!councilDate && councilWeekday === '') || importCouncils.isPending} onClick={() => importCouncils.mutate()}>{importCouncils.isPending ? 'Импортируем…' : 'Импортировать советы'}</button>
            {councilFindings.length > 0 && <ul aria-label="Результаты импорта совета">{councilFindings.map((finding, index) => <li key={`${finding.sheet}-${finding.row}-${index}`}>{finding.sheet ? `${finding.sheet}, ` : ''}строка {finding.row}: {finding.status}; затронуто пар — {finding.slots}</li>)}</ul>}
          </>}
          {source.id === 'calendar' && <>
            <label>JSON календаря или массива календарей <input type="file" accept=".json,application/json" aria-label="JSON календарей групп" onChange={(event) => { setCalendarFile(event.currentTarget.files?.[0]); setCalendarFindings([]); event.currentTarget.value = '' }} /></label>
            <button type="button" disabled={!calendarFile || importCalendars.isPending} onClick={() => importCalendars.mutate()}>{importCalendars.isPending ? 'Сохраняем…' : 'Загрузить календари'}</button>
            {calendarFindings.length > 0 && <ul aria-label="Результаты импорта календарей">{calendarFindings.map((finding) => <li key={finding}>{finding}</li>)}</ul>}
          </>}
          {source.mode === 'existing' && <a className="quiet-button" href={`#${source.jump}`}>Перейти к редактору</a>}
          {source.mode === 'unavailable' && <p role="status">Импорт недоступен в интерфейсе: серверного API для этого источника пока нет; данные не меняются.</p>}
          {messages[source.id] && <p role="status" aria-live="polite">{messages[source.id]}</p>}
          {replacementImpact && prepared[source.id] && <p role="status">{replacementImpact.description} Будет архивировано расписаний: {replacementImpact.schedules_to_archive}. Стадии пересчёта по источникам не определяются.</p>}
          {rows.length > 0 && <div>
            <label>Фильтр замечаний <select aria-label={`${source.title}: фильтр замечаний`} onChange={(event) => setMessages((current) => ({ ...current, [`${source.id}-filter` as Source]: event.target.value }))}><option value="all">Все</option><option value="warning">Требуют внимания</option><option value="error">Ошибки</option></select></label>
            <ul>{rows.filter((row) => {
              const filter = (messages as Record<string, string | undefined>)[`${source.id}-filter`] ?? 'all'
              return filter === 'all' || (filter === 'error' ? /error|invalid|missing|unknown/i.test(`${row.status} ${row.code} ${row.codes}`) : !/error|invalid/i.test(`${row.status} ${row.code} ${row.codes}`))
            }).map((row, index) => <li id={`source-row-${source.id}-${row.row}-${index}`} key={`${row.sheet}-${row.row}-${index}`}><a href={`#source-row-${source.id}-${row.row}-${index}`}>{row.sheet ? `${row.sheet}, ` : ''}строка {row.row}</a> · {row.status ?? row.code ?? row.codes?.join(', ') ?? 'Замечание'} · <a href="#dataset-editor">открыть редактор набора</a> <button type="button" disabled={!file || !base || busy} onClick={() => preview.mutate({ source: source.id, file: file!, base: base! })}>Повторить проверку файла</button></li>)}</ul>
          </div>}
        </article>
      })}
    </div>
    </>}
  </section>
}
