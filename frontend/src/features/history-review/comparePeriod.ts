import type { Schedule } from '@/entities/schedule'
import type { HistoricalEntry, HistoryMatch } from './api/history'
import { dayOf } from './historyDays'

const days = ['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU']
const weeklyFormats = new Set(['compact', 'weekly_tandem', 'ie'])
const dateMs = 86_400_000
type Cycle = 'odd' | 'even'
type Lesson = Schedule['lessons'][number]
type Slot = { day: string; first: number; duration?: number }
type Room = { building: string; departments: Set<string> }
type Pair = { lesson: Lesson; historical: HistoricalEntry; before: Slot; after: Slot }
type Count = { value: number; sample: number }
export type Metric = { id: string; label: string; unit: string; before: Count; after: Count }
export type PeriodSelection = {
  source:
    { type: 'dated'; monday: string } | { type: 'weekly'; cycle: Cycle; blankIsEvery: boolean }
  target: { type: 'dated'; week: number } | { type: 'weekly'; cycle: Cycle }
  sameNumbering: boolean
  periodMap: string
  singlePeriodWhenUnknown: boolean
  fullSource: boolean
  junior: string
  masters: string
  sharedRoomCatalogue: boolean
  rooms: string
  teacherDepartments: string
}

const norm = (value?: string) => (value ?? '').trim().toLowerCase().replace(/\s+/gu, ' ')
const list = (value: string) =>
  value
    .split(/[;,\n]/u)
    .map(norm)
    .filter(Boolean)
const supportedDuration = (value: number | undefined, first: number, gridSize: number) =>
  value !== undefined && Number.isInteger(value) && value >= 1 && first + value - 1 <= gridSize

function cycle(value?: string): 'odd' | 'even' | 'every' | undefined {
  switch (norm(value)) {
    case 'odd':
    case 'нечетная':
    case 'нечётная':
    case 'над чертой':
      return 'odd'
    case 'even':
    case 'четная':
    case 'чётная':
    case 'под чертой':
      return 'even'
    case 'every':
    case 'еженедельно':
    case 'обе':
      return 'every'
    default:
      return undefined
  }
}

function dayNumber(text: string) {
  const ms = /^\d{4}-\d{2}-\d{2}$/u.test(text) ? Date.parse(`${text}T00:00:00Z`) : NaN
  return Number.isFinite(ms) && new Date(ms).toISOString().slice(0, 10) === text
    ? ms / dateMs
    : undefined
}

function sourceDay(
  row: HistoricalEntry,
  source: PeriodSelection['source'],
): string | 'outside' | undefined {
  const label = (row.date_label ?? '').trim()
  if (source.type === 'dated') {
    // Excel dates are date-only; use the literal calendar date, not the browser timezone.
    const dated = row.date?.slice(0, 10) || label
    if (!dated) return weeklyFormats.has(row.format ?? '') ? 'outside' : undefined
    const first = dayNumber(source.monday)
    const actual = dayNumber(dated)
    if (first === undefined || actual === undefined) return undefined
    if (actual < first || actual > first + 6) return 'outside'
    const day = days[actual - first]
    if (row.day && dayOf(row.day) !== day) return undefined
    return day
  }
  if (row.date || label || row.format === 'dated') return 'outside'
  if (row.week_label || !weeklyFormats.has(row.format ?? '')) return undefined
  const when = cycle(row.parity) ?? (!row.parity && source.blankIsEvery ? 'every' : undefined)
  if (when === undefined) return undefined
  if (when !== 'every' && when !== source.cycle) return 'outside'
  return dayOf(row.day)
}

function targetIncluded(lesson: Lesson, target: PeriodSelection['target']): boolean | undefined {
  if (!lesson.placed) return undefined
  if (target.type === 'dated')
    return lesson.weeks?.length ? lesson.weeks.includes(target.week) : undefined
  if (lesson.weeks?.length) return undefined
  const when = cycle(lesson.parity)
  return when === undefined ? undefined : when === 'every' || when === target.cycle
}

const clock = (value?: string) => {
  const parts = /^(\d{1,2}):(\d{2})(?::00)?$/u.exec((value ?? '').trim())
  if (!parts) return undefined
  const h = Number(parts[1])
  const m = Number(parts[2])
  return h < 24 && m < 60 ? h * 60 + m : undefined
}

function parseMap(text: string, same: boolean, periods: Schedule['periods']) {
  const valid = new Set(periods.map((period) => period.number))
  const result = new Map<number, number>()
  const used = new Set<number>()
  if (same) valid.forEach((value) => result.set(value, value))
  else
    for (const line of text
      .trim()
      .split('\n')
      .filter((row) => row.trim())) {
      const match = /^(\d+)\s*=\s*(\d+)$/u.exec(line.trim())
      const before = Number(match?.[1])
      const after = Number(match?.[2])
      if (!match || before < 1 || !valid.has(after) || result.has(before) || used.has(after))
        return null
      result.set(before, after)
      used.add(after)
    }
  // An old period sequence reordered in the mapping would invert transitions and windows.
  const sorted = [...result].sort((a, b) => a[0] - b[0])
  if (sorted.some((entry, i) => i > 0 && entry[1] <= sorted[i - 1]![1])) return null
  return result
}

function sourceSlot(
  row: HistoricalEntry,
  day: string,
  mapping: Map<number, number>,
  schedule: Schedule,
  assumeOnePeriod: boolean,
): Slot | undefined {
  const byNumber = row.period === undefined ? undefined : mapping.get(row.period)
  const start = clock(row.start_time)
  const end = clock(row.end_time)
  // Clock times, when supplied, must agree with the explicit period alignment.
  if ((row.start_time && start === undefined) || (row.end_time && end === undefined))
    return undefined
  const matchingStarts =
    start === undefined ? [] : schedule.periods.filter((p) => clock(p.starts_at) === start)
  const matchingEnds =
    end === undefined ? [] : schedule.periods.filter((p) => clock(p.ends_at) === end)
  const startsAt = matchingStarts.length === 1 ? matchingStarts[0] : undefined
  const endsAt = matchingEnds.length === 1 ? matchingEnds[0] : undefined
  if (
    start !== undefined &&
    (!startsAt || (byNumber !== undefined && byNumber !== startsAt.number))
  )
    return undefined
  if (end !== undefined && !endsAt) return undefined
  const first = startsAt?.number ?? byNumber
  if (!first) return undefined
  if (endsAt && endsAt.number < first) return undefined
  const duration = endsAt ? endsAt.number - first + 1 : assumeOnePeriod ? 1 : undefined
  return { day, first, duration }
}

function groups(lesson: Lesson) {
  const members = lesson.audience_members?.length
    ? lesson.audience_members.map((member) => member.group)
    : (lesson.audience ?? []).map((member) =>
        member.includes(' · ') || member.includes('/') ? '' : member,
      )
  return new Set(members.map(norm).filter(Boolean))
}

function teacherNames(lesson: Lesson) {
  return new Set(
    (lesson.teacher_names?.length ? lesson.teacher_names : lesson.teacher ? [lesson.teacher] : [])
      .map(norm)
      .filter(Boolean),
  )
}

export function comparePeriod(
  matches: HistoryMatch[],
  schedule: Schedule,
  options: PeriodSelection,
) {
  const coverage = {
    totalSource: matches.length,
    outside: 0,
    knownPeriodRows: 0,
    unknownSourcePeriod: 0,
    unconfirmed: 0,
    differentDataset: 0,
    targetUnavailable: 0,
    duplicates: 0,
    ambiguous: 0,
    unknownSlot: 0,
    matched: 0,
    targetKnown: 0,
    targetUnknown: 0,
    durationsKnown: 0,
    identitiesKnown: 0,
    uncategorizedGroups: 0,
  }
  const metrics: Metric[] = []
  function metric(id: string, label: string, unit: string): Metric {
    const measure = {
      id,
      label,
      unit,
      before: { value: 0, sample: 0 },
      after: { value: 0, sample: 0 },
    }
    metrics.push(measure)
    return measure
  }
  const sourceMonday =
    options.source.type === 'dated' ? dayNumber(options.source.monday) : undefined
  if (
    options.source.type === 'dated' &&
    (sourceMonday === undefined || new Date(sourceMonday * dateMs).getUTCDay() !== 1)
  ) {
    return {
      coverage,
      metrics,
      comparable: false,
      complete: false,
      error: 'Укажите дату понедельника исторической недели.',
    }
  }
  if (
    options.target.type === 'dated' &&
    !(schedule.teaching_weeks ?? []).includes(options.target.week)
  ) {
    return {
      coverage,
      metrics,
      comparable: false,
      complete: false,
      error: 'Выберите подтверждённый номер учебной недели сохранённого варианта.',
    }
  }
  if (!options.sameNumbering && options.periodMap.trim() === '') {
    return {
      coverage,
      metrics,
      comparable: false,
      complete: false,
      error: 'Подтвердите одинаковую сетку или задайте соответствие номеров пар.',
    }
  }
  const mapping = parseMap(options.periodMap, options.sameNumbering, schedule.periods ?? [])
  if (!mapping)
    return {
      coverage,
      metrics,
      comparable: false,
      complete: false,
      error: 'Неверное соответствие пар: одна строка «старый=новый», без повторов и смены порядка.',
    }

  const oldJunior = new Set(list(options.junior))
  const masters = new Set(list(options.masters))
  if ([...oldJunior].some((name) => masters.has(name))) {
    return {
      coverage,
      metrics,
      comparable: false,
      complete: false,
      error: 'Одна и та же группа не может быть одновременно младшим курсом и магистратурой.',
    }
  }
  const roomMap = new Map<string, Room>()
  for (const line of options.rooms.split('\n').filter((row) => row.trim())) {
    const [key, building, departments, ...extra] = line.split('|')
    const room = norm(key)
    if (!room || roomMap.has(room) || building === undefined || extra.length) {
      return {
        coverage,
        metrics,
        comparable: false,
        complete: false,
        error: 'Строка справочника кабинетов: «кабинет | корпус | кафедра, кафедра»; без повторов.',
      }
    }
    roomMap.set(room, { building: norm(building), departments: new Set(list(departments ?? '')) })
  }
  const teacherDept = new Map<string, string>()
  for (const line of options.teacherDepartments.split('\n').filter((row) => row.trim())) {
    const [key, department, ...extra] = line.split('|')
    const teacher = norm(key)
    if (!teacher || !norm(department) || teacherDept.has(teacher) || extra.length) {
      return {
        coverage,
        metrics,
        comparable: false,
        complete: false,
        error: 'Строка справочника преподавателей: «имя | кафедра»; без повторов.',
      }
    }
    teacherDept.set(teacher, norm(department))
  }

  const lessons = new Map(schedule.lessons.map((lesson) => [String(lesson.id), lesson]))
  const teacherIDs = new Map<string, Set<number>>()
  for (const lesson of schedule.lessons) {
    for (const [i, name] of (lesson.teacher_names ?? []).entries()) {
      const id = lesson.teacher_ids?.[i]
      if (id === undefined) continue
      const key = norm(name)
      const ids = teacherIDs.get(key) ?? new Set<number>()
      ids.add(id)
      teacherIDs.set(key, ids)
    }
  }
  for (const lesson of schedule.lessons) {
    const inScope = targetIncluded(lesson, options.target)
    if (inScope === undefined) coverage.targetUnknown++
    if (inScope === true) coverage.targetKnown++
  }
  const byActivity = new Map<string, Map<string, Pair>>()
  for (const match of matches) {
    const row = match.historical
    const day = sourceDay(row, options.source)
    if (day === 'outside') {
      coverage.outside++
      continue
    }
    if (!day) {
      coverage.unknownSourcePeriod++
      continue
    }
    coverage.knownPeriodRows++
    if (!match.activity_id || !match.manual || match.state !== 'confirmed') {
      coverage.unconfirmed++
      continue
    }
    if (!schedule.dataset_version_id || schedule.dataset_version_id !== match.dataset_version_id) {
      coverage.differentDataset++
      continue
    }
    const lesson = lessons.get(match.activity_id)
    if (!lesson || targetIncluded(lesson, options.target) !== true) {
      coverage.targetUnavailable++
      continue
    }
    const afterDay = dayOf(lesson.day)
    const before = sourceSlot(row, day, mapping, schedule, options.singlePeriodWhenUnknown)
    if (
      !before ||
      !afterDay ||
      !lesson.period ||
      !Number.isInteger(lesson.period) ||
      lesson.period < 1 ||
      lesson.period > schedule.periods_per_day
    ) {
      coverage.unknownSlot++
      continue
    }
    const after = { day: afterDay, first: lesson.period, duration: lesson.duration ?? 1 }
    const alternatives = byActivity.get(match.activity_id) ?? new Map<string, Pair>()
    const fingerprint = JSON.stringify([
      before,
      norm(row.room),
      [...new Set((row.teachers ?? []).map(norm))].sort(),
      list(row.group ?? '').sort(),
      list(row.audience ?? '').sort(),
    ])
    if (alternatives.has(fingerprint)) coverage.duplicates++
    else alternatives.set(fingerprint, { lesson, historical: row, before, after })
    byActivity.set(match.activity_id, alternatives)
  }
  const pairs: Pair[] = []
  for (const alternatives of byActivity.values()) {
    if (alternatives.size !== 1) {
      coverage.ambiguous += alternatives.size
      continue
    }
    pairs.push(alternatives.values().next().value!)
  }
  coverage.matched = pairs.length
  const complete =
    options.fullSource &&
    schedule.calendars_confirmed === true &&
    pairs.length > 0 &&
    pairs.length === coverage.targetKnown &&
    coverage.targetUnknown === 0 &&
    coverage.unknownSourcePeriod +
      coverage.unconfirmed +
      coverage.differentDataset +
      coverage.targetUnavailable +
      coverage.ambiguous +
      coverage.unknownSlot ===
      0 &&
    pairs.every(
      ({ before, after }) =>
        days.indexOf(before.day) < schedule.days && days.indexOf(after.day) < schedule.days,
    )

  const stability = metric('time', 'Не изменились день и первая пара', 'занятий')
  const junior = metric('junior', 'Пары 1–4 у младших групп', 'групповых пар')
  const graduate = metric('masters', 'Пары 6–7 в будни у магистров', 'групповых пар в будни')
  const teacherUse = metric(
    'teacher_use',
    'Уникальные занятые пары преподавателей',
    'преподавателей',
  )
  const saturday = metric('saturday', 'Субботние занятия групп', 'групповых пар')
  const roomStability = metric(
    'same_room',
    'Кабинет совпадает между вариантами',
    'занятий в кабинетах',
  )
  const recurringRoom = metric(
    'stable_rooms',
    'Занятия в наиболее частом кабинете своего цикла',
    'занятий в циклах',
  )
  const departments = metric(
    'dept',
    'Кабинет связан с кафедрой преподавателя',
    'пар «занятие и преподаватель»',
  )
  const windowsGroups = metric('gaps_groups', 'Окна между парами групп', 'группо-дней с занятиями')
  const windowsTeachers = metric(
    'gaps_teachers',
    'Окна между парами преподавателей',
    'преподаватель-дней с занятиями',
  )
  const freeGroups = metric('free_groups', 'Свободные дни групп', 'группо-дней')
  const freeTeachers = metric('free_teachers', 'Свободные дни преподавателей', 'преподаватель-дней')
  const transitionsGroups = metric(
    'transitions_groups',
    'Переходы между корпусами групп',
    'переходов с известными корпусами',
  )
  const transitionsTeachers = metric(
    'transitions_teachers',
    'Переходы между корпусами преподавателей',
    'переходов с известными корпусами',
  )
  const roomFrequency = new Map<
    string,
    { before: Map<string, number>; after: Map<string, number> }
  >()
  type Occupancy = Map<string, Map<string, Map<number, Set<string>>>>
  const groupOccupancy: Record<'before' | 'after', Occupancy> = {
    before: new Map(),
    after: new Map(),
  }
  const teacherOccupancy: Record<'before' | 'after', Occupancy> = {
    before: new Map(),
    after: new Map(),
  }
  const track = (
    all: Occupancy,
    participant: string,
    slot: Slot,
    building: string,
    activityID: number,
  ) => {
    const table = all.get(participant) ?? new Map<string, Map<number, Set<string>>>()
    const weekDay = table.get(slot.day) ?? new Map<number, Set<string>>()
    for (let i = 0; i < slot.duration!; i++) {
      const index = slot.first + i
      const buildings = weekDay.get(index) ?? new Set<string>()
      buildings.add(JSON.stringify([activityID, building]))
      weekDay.set(index, buildings)
    }
    table.set(slot.day, weekDay)
    all.set(participant, table)
  }

  for (const { lesson, historical, before, after } of pairs) {
    const unchanged = before.day === after.day && before.first === after.first
    stability.after.value += Number(unchanged)
    stability.after.sample++
    const members = groups(lesson)
    const oldMembers = new Set(list(historical.group ?? ''))
    const groupsKnown =
      members.size > 0 &&
      oldMembers.size === members.size &&
      [...members].every((name) => oldMembers.has(name))
    const names = teacherNames(lesson)
    const oldNames = new Set((historical.teachers ?? []).map(norm).filter(Boolean))
    const teachersKnown =
      names.size > 0 &&
      oldNames.size === names.size &&
      [...names].every((name) => oldNames.has(name) && teacherIDs.get(name)?.size === 1)
    if (groupsKnown && teachersKnown) coverage.identitiesKnown++
    const beforeRoom = norm(historical.room)
    const afterRoom =
      lesson.location_kind === 'physical_room' || !lesson.location_kind ? norm(lesson.room) : ''
    const oldRoom = options.sharedRoomCatalogue
      ? beforeRoom
      : roomMap.has(beforeRoom)
        ? beforeRoom
        : ''
    const newRoom = options.sharedRoomCatalogue
      ? afterRoom
      : roomMap.has(afterRoom)
        ? afterRoom
        : ''
    if (oldRoom && newRoom) {
      roomStability.after.value += Number(oldRoom === newRoom)
      roomStability.after.sample++
      const disciplineKey = norm(lesson.discipline)
      const kind = norm(lesson.kind)
      if (groupsKnown && disciplineKey && kind) {
        for (const name of members) {
          const key = JSON.stringify([name, disciplineKey, kind])
          const rooms = roomFrequency.get(key) ?? {
            before: new Map<string, number>(),
            after: new Map<string, number>(),
          }
          rooms.before.set(oldRoom, (rooms.before.get(oldRoom) ?? 0) + 1)
          rooms.after.set(newRoom, (rooms.after.get(newRoom) ?? 0) + 1)
          roomFrequency.set(key, rooms)
        }
      }
      if (teachersKnown) {
        for (const teacher of names) {
          const dept = teacherDept.get(teacher)
          const b = roomMap.get(oldRoom)?.departments
          const a = roomMap.get(newRoom)?.departments
          if (!dept || !b?.size || !a?.size) continue
          departments.before.sample++
          departments.after.sample++
          departments.before.value += Number(b.has(dept))
          departments.after.value += Number(a.has(dept))
        }
      }
    }
    if (
      !supportedDuration(before.duration, before.first, schedule.periods_per_day) ||
      !supportedDuration(after.duration, after.first, schedule.periods_per_day)
    )
      continue
    coverage.durationsKnown++
    if (groupsKnown)
      for (const name of members) {
        if (!oldJunior.has(name) && !masters.has(name)) coverage.uncategorizedGroups++
        for (const side of ['before', 'after'] as const) {
          const slot = side === 'before' ? before : after
          const room = side === 'before' ? oldRoom : newRoom
          track(groupOccupancy[side], name, slot, roomMap.get(room)?.building ?? '', lesson.id)
          for (let index = slot.first; index < slot.first + slot.duration!; index++) {
            saturday[side].sample++
            saturday[side].value += Number(slot.day === 'SA')
            if (oldJunior.has(name)) {
              junior[side].sample++
              junior[side].value += Number(index <= 4)
            }
            if (masters.has(name) && indexInWeekday(slot.day)) {
              graduate[side].sample++
              graduate[side].value += Number(index >= 6 && index <= 7)
            }
          }
        }
      }
    if (teachersKnown)
      for (const name of names) {
        track(
          teacherOccupancy.before,
          name,
          before,
          roomMap.get(oldRoom)?.building ?? '',
          lesson.id,
        )
        track(teacherOccupancy.after, name, after, roomMap.get(newRoom)?.building ?? '', lesson.id)
      }
  }

  for (const counts of roomFrequency.values())
    for (const side of ['before', 'after'] as const) {
      const occurrences = [...counts[side].values()]
      const total = occurrences.reduce((sum, n) => sum + n, 0)
      if (total < 2) continue
      recurringRoom[side].sample += total
      recurringRoom[side].value += Math.max(...occurrences)
    }
  const allDurationKnown = coverage.durationsKnown === pairs.length
  const allIdentitiesKnown = coverage.identitiesKnown === pairs.length
  const blockMetricsReady = complete && allDurationKnown && allIdentitiesKnown
  for (const side of ['before', 'after'] as const) {
    for (const byDay of teacherOccupancy[side].values()) {
      teacherUse[side].sample++
      for (const busy of byDay.values()) teacherUse[side].value += busy.size
    }
    if (!blockMetricsReady) continue
    occupancyMetrics(
      groupOccupancy[side],
      windowsGroups[side],
      freeGroups[side],
      transitionsGroups[side],
      schedule.days,
    )
    occupancyMetrics(
      teacherOccupancy[side],
      windowsTeachers[side],
      freeTeachers[side],
      transitionsTeachers[side],
      schedule.days,
    )
  }
  return {
    coverage,
    metrics,
    comparable: pairs.length > 0,
    complete: blockMetricsReady,
    error: undefined,
  }
}

const indexInWeekday = (day: string) => days.indexOf(day) >= 0 && days.indexOf(day) < 5

function occupancyMetrics(
  all: Map<string, Map<string, Map<number, Set<string>>>>,
  gaps: Count,
  free: Count,
  transitions: Count,
  daysInGrid: number,
) {
  const activeDays = new Set(days.slice(0, daysInGrid))
  for (const byDay of all.values()) {
    free.sample += activeDays.size
    free.value += [...activeDays].filter((day) => !byDay.has(day)).length
    for (const busy of byDay.values()) {
      const periods = [...busy.keys()].sort((a, b) => a - b)
      if (!periods.length) continue
      gaps.sample++
      gaps.value += periods.at(-1)! - periods[0]! + 1 - periods.length
      let previous: [activity: number, building: string] | undefined
      for (const period of periods) {
        const occupied = busy.get(period)!
        // A missing or ambiguous room breaks the chain; don't jump over it.
        const place =
          occupied.size === 1
            ? (JSON.parse(occupied.values().next().value!) as [number, string])
            : undefined
        if (previous?.[1] && place?.[1] && previous[0] !== place[0]) {
          transitions.sample++
          transitions.value += Number(previous[1] !== place[1])
        }
        previous = place
      }
    }
  }
}
