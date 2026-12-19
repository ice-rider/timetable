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
const nameHints: Record<string, RegExp> = {
  workload: /нагрузк|workload/u,
  rooms: /аудитори|rooms|cabinet/u,
  councils: /совет|council/u,
  employment: /занятост|совместител|employment|staff/u,
  vuc: /вуц|\bvuc\b/u,
  ofp: /офп|\bofp\b/u,
}

export type Classification = { options: ImportSource[]; matches: ImportSource[]; error?: string }
const normalize = (value: string) => value.toLocaleLowerCase('ru').replace(/ё/g, 'е').trim()
const objectValue = (value: unknown): value is Record<string, unknown> =>
  !!value && typeof value === 'object' && !Array.isArray(value)

export async function classifySource(file: File): Promise<Classification> {
  const name = normalize(file.name)
  const options = /\.json$/.test(name)
    ? jsonSources
    : /\.xls[xm]$/.test(name)
      ? workbookSources
      : []
  if (!options.length)
    return { options, matches: [], error: 'Поддерживаются только XLSX, XLSM и JSON.' }
  if (file.size === 0 || file.size > 20 * 1024 * 1024)
    return {
      options: [],
      matches: [],
      error: 'Размер файла должен быть больше нуля и не превышать 20 МиБ.',
    }
  if (options === jsonSources) {
    try {
      const data: unknown = JSON.parse(await file.text())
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
      return { options, matches }
    } catch {
      return { options: [], matches: [], error: 'Не удалось прочитать JSON.' }
    }
  }
  // Filename and worksheet headers only suggest a mapping; the chosen server
  // adapter always performs the actual validation before any replacement.
  const matched = new Set(workbookSources.filter((source) => nameHints[source]?.test(name)))
  try {
    const { default: ExcelJS } = await import('exceljs')
    const workbook = new ExcelJS.Workbook()
    await workbook.xlsx.load(await file.arrayBuffer())
    for (const sheet of workbook.worksheets.slice(0, 20)) {
      for (const source of workbookSources)
        if (nameHints[source]?.test(normalize(sheet.name))) matched.add(source)
      for (let index = 1; index <= Math.min(sheet.rowCount, 35); index++) {
        const row = sheet.getRow(index)
        const headers = Array.from({ length: Math.min(row.cellCount, 70) }, (_, col) =>
          normalize(row.getCell(col + 1).text),
        )
        const has = (pattern: RegExp) => headers.some((cell) => pattern.test(cell))
        if (has(/корпус|^building$/u) && has(/аудитори|^room|^номер$/u)) matched.add('rooms')
        if (has(/ф\.?\s*и\.?\s*о\.?|преподаватель/u) && (has(/должност/u) || has(/ставк/u)))
          matched.add('employment')
        if (
          (has(/^поток$/u) && has(/^строки$/u)) ||
          (has(/дисциплина|предмет/u) && has(/группа|поток/u) && has(/лекци|лаборатор|практик/u))
        )
          matched.add('workload')
        if (has(/ф\.?\s*и\.?\s*о\.?|преподаватель/u) && has(/совет/u)) matched.add('councils')
        if (has(/групп|^group$/u) && has(/день|ву[кц]|^day$/u)) matched.add('vuc')
        if (has(/групп|^group$/u) && has(/офп/u)) matched.add('ofp')
      }
    }
  } catch {
    return {
      options: [],
      matches: [],
      error: 'Не удалось открыть книгу XLSX/XLSM. Проверьте формат и повторите загрузку.',
    }
  }
  return { options, matches: [...matched] }
}
