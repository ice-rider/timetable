import { readDataset } from '@/entities/dataset'
import { workbookFitsBudget } from './workbookBudget'
import { hasCompoundFileSignature, hasLegacyWorkbook } from './legacyExcel'

export type ImportSource =
  | 'workload'
  | 'rooms'
  | 'councils'
  | 'employment'
  | 'external-windows'
  | 'vuc'
  | 'ofp'
  | 'calendar'
  | 'history'

const workbookSources: ImportSource[] = [
  'workload',
  'rooms',
  'councils',
  'employment',
  'vuc',
  'ofp',
]
const jsonSources: ImportSource[] = ['external-windows', 'calendar']
export type Classification = {
  options: ImportSource[]
  matches: ImportSource[]
  error?: string
  format?: 'JSON' | 'Excel' | 'Excel XLS'
  destination?: 'dataset' | 'history'
  evidence?: string
  manualHint?: string
  showHistory?: boolean
}
const normalize = (value: string) => value.toLocaleLowerCase('ru').replace(/ё/g, 'е').trim()
const objectValue = (value: unknown): value is Record<string, unknown> =>
  !!value && typeof value === 'object' && !Array.isArray(value)
const isZip = (head: Uint8Array) =>
  head[0] === 0x50 &&
  head[1] === 0x4b &&
  ((head[2] === 3 && head[3] === 4) || (head[2] === 5 && head[3] === 6))

export async function classifySource(file: File): Promise<Classification> {
  if (file.size === 0 || file.size > 20 * 1024 * 1024)
    return {
      options: [],
      matches: [],
      error: 'Размер файла должен быть больше нуля и не превышать 20 МиБ.',
    }
  const head = new Uint8Array(await file.slice(0, 4096).arrayBuffer())
  const first = new TextDecoder().decode(head).trimStart()[0]
  if (first === '{' || first === '[' || (!first && head.length === 4096)) {
    try {
      const data: unknown = JSON.parse((await file.text()).replace(/^\uFEFF/, ''))
      if (objectValue(data) && data.format === 'timetable-dataset') {
        if (data.version !== 2)
          return {
            options: [],
            matches: [],
            format: 'JSON',
            error:
              'Эта версия набора не поддерживается. Нужен JSON формата timetable-dataset, версия 2.',
          }
        try {
          const dataset = readDataset(data)
          return {
            options: [],
            matches: [],
            format: 'JSON',
            destination: 'dataset',
            evidence: `Группы: ${dataset.groups.length} · Аудитории: ${dataset.rooms.length} · Строки нагрузки: ${dataset.curriculum_items.length}`,
          }
        } catch {
          return {
            options: [],
            matches: [],
            format: 'JSON',
            error: 'В готовом наборе отсутствуют обязательные данные или поля заполнены неверно.',
          }
        }
      }
      const entries: unknown[] = Array.isArray(data) ? data : [data]
      const matches: ImportSource[] = []
      if (
        objectValue(data) &&
        Array.isArray(data.external_teacher_keys) &&
        Array.isArray(data.windows)
      )
        matches.push('external-windows')
      if (
        entries.length &&
        entries.every(
          (item) => objectValue(item) && typeof item.key === 'string' && Array.isArray(item.weeks),
        )
      )
        matches.push('calendar')
      return {
        options: jsonSources,
        matches,
        format: 'JSON',
        evidence:
          matches.length === 1
            ? matches[0] === 'calendar'
              ? 'Ключ календаря и недели'
              : 'Список внешних преподавателей и окна'
            : undefined,
      }
    } catch {
      return { options: [], matches: [], format: 'JSON', error: 'Не удалось прочитать JSON.' }
    }
  }
  if (hasCompoundFileSignature(head)) {
    if (!hasLegacyWorkbook(await file.arrayBuffer()))
      return { options: [], matches: [], error: 'Не удалось подтвердить формат книги XLS.' }
    return {
      options: workbookSources,
      matches: [],
      format: 'Excel XLS',
      showHistory: true,
      manualHint: 'Книга XLS распознана. Выберите тип вручную; данные проверит выбранный импорт.',
    }
  }
  if (!isZip(head))
    return {
      options: [],
      matches: [],
      error: 'Не удалось определить формат. Поддерживаются книги XLS, XLSX/XLSM и JSON.',
    }
  // Only workbook content provides positive hints; assignment is not validation.
  const matched = new Set<ImportSource>()
  let looksHistorical = false
  try {
    const bytes = await file.arrayBuffer()
    if (!workbookFitsBudget(bytes))
      return {
        options: [],
        matches: [],
        format: 'Excel',
        error:
          'Книга повреждена или слишком велика для проверки в браузере. Сохраните её заново или разделите на файлы.',
      }
    const { default: ExcelJS } = await import('exceljs')
    const workbook = new ExcelJS.Workbook()
    await workbook.xlsx.load(bytes)
    if (!workbook.worksheets.length) throw new Error('Empty workbook')
    for (const sheet of workbook.worksheets.slice(0, 20)) {
      for (let index = 1; index <= Math.min(sheet.rowCount, 35); index++) {
        const row = sheet.getRow(index)
        const headers = Array.from({ length: Math.min(row.cellCount, 70) }, (_, col) =>
          headerValue(row.getCell(col + 1)),
        )
        const has = (pattern: RegExp) => headers.some((cell) => pattern.test(cell))
        const group = has(/групп|^group$/u)
        const time = has(/^(?:пара|номер пары|время|period)$/u)
        const day = has(/^(?:день(?: недели)?|day)$/u)
        if (
          has(/^(?:корпус|здание|номер корпуса|building)$/u) &&
          (has(/^(?:кабинет|аудитория|номер кабинета|номер аудитории|ауд|room|room number)$/u) ||
            (has(/^название$/u) &&
              has(/^тип учебного помещения$/u) &&
              has(/^(?:вместимость|состояние)$/u)))
        )
          matched.add('rooms')
        const teacher = has(/ф\.?\s*и\.?\s*о\.?|^преподаватель$/u)
        const positions = headers.filter((cell) => /должност/u.test(cell))
        if (teacher && positions.length === 2 && has(/ставк.*основн|основн.*ставк/u))
          matched.add('employment')
        // Match the native Tandem converter; a generic timetable can also
        // list subjects, classes and lesson kinds but is not a workload export.
        if (has(/^поток$/u) && has(/^строки$/u)) matched.add('workload')
        if (teacher && has(/совет/u)) matched.add('councils')
        if (group && has(/ву[кц]/u)) matched.add('vuc')
        if (group && has(/офп|общая\s+физическая\s+подготовка/u)) matched.add('ofp')
        if (group && time && day && has(/дисциплина|предмет/u)) looksHistorical = true
      }
    }
    if (looksHistorical)
      return {
        options: workbookSources,
        matches: [],
        format: 'Excel',
        destination: 'history',
        evidence: 'Таблица расписания: группа, день, пара и дисциплина',
      }
  } catch {
    return {
      options: [],
      matches: [],
      format: 'Excel',
      error: 'Не удалось открыть книгу XLSX/XLSM. Проверьте формат и повторите загрузку.',
    }
  }
  return {
    options: workbookSources,
    matches: [...matched],
    format: 'Excel',
    evidence: matched.size ? 'По заголовкам столбцов книги' : undefined,
    showHistory: matched.size !== 1,
  }
}

// A merged proxy with an empty master can throw from ExcelJS Cell.text.
// Use typed scalar/formula values only; visual merge layout is not evidence.
function headerValue(cell: import('exceljs').Cell) {
  if (cell.isMerged && cell.master !== cell) return ''
  const value = cell.value
  if (typeof value === 'string' || typeof value === 'number') return normalize(String(value))
  if (!objectValue(value)) return ''
  if (typeof value.result === 'string') return normalize(value.result)
  if (typeof value.text === 'string') return normalize(value.text)
  if (Array.isArray(value.richText))
    return normalize(
      value.richText
        .map((part: unknown) =>
          objectValue(part) && typeof part.text === 'string' ? part.text : '',
        )
        .join(''),
    )
  return ''
}
