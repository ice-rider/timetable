import { lessonAudience, type Schedule } from '@/entities/schedule'

const DAYS: Record<string, string> = {
  MO: 'mon',
  TU: 'tue',
  WE: 'wed',
  TH: 'thu',
  FR: 'fri',
  SA: 'sat',
  SU: 'sun',
}

function uniqueTeachers(lesson: Schedule['lessons'][number]): string[] {
  const values = lesson.teacher_names?.length
    ? lesson.teacher_names
    : lesson.teacher
      ? [lesson.teacher]
      : []
  return [...new Set(values.map((name) => name.trim()).filter(Boolean))]
}

function uniqueAudience(lesson: Schedule['lessons'][number]) {
  const members = lessonAudience(lesson)
  const seen = new Set<string>()
  return members.filter((member) => {
    const key = `${member.group}\u0000${member.division ?? ''}\u0000${member.part ?? ''}`
    if (seen.has(key)) return false
    seen.add(key)
    return true
  })
}

export function serializeSchedule(schedule: Schedule, placedOnly = false): string {
  const unplaced = schedule.lessons.filter((lesson) => !lesson.placed)
  if (unplaced.length > 0 && !placedOnly) {
    throw new Error(
      `Нельзя экспортировать полное расписание: не размещено занятий — ${unplaced.length}.`,
    )
  }

  const lessons = placedOnly ? schedule.lessons.filter((lesson) => lesson.placed) : schedule.lessons

  const teachingWeeks = schedule.teaching_weeks
  const hasTeachingCalendar = Boolean(teachingWeeks?.length)
  if (lessons.length === 0) throw new Error('Нельзя экспортировать пустое расписание.')
  if (schedule.periods_per_day > 16) throw new Error('TTX поддерживает не более 16 пар в день.')
  const declaredPeriods = new Set(schedule.periods.map((period) => period.number))
  const ids = new Set<number>()
  for (const lesson of lessons) {
    if (!Number.isInteger(lesson.id) || lesson.id < 1) throw new Error('У занятия некорректный ID.')
    if (ids.has(lesson.id))
      throw new Error(`Повторяется ID занятия ${lesson.id}; исправьте расписание перед экспортом.`)
    ids.add(lesson.id)
    if (
      !DAYS[lesson.day ?? ''] ||
      !Number.isInteger(lesson.period) ||
      !lesson.period ||
      lesson.period > 16
    ) {
      throw new Error(`У занятия «${lesson.discipline}» некорректный день или номер пары.`)
    }
    if (declaredPeriods.size && !declaredPeriods.has(lesson.period)) {
      throw new Error(
        `Для занятия «${lesson.discipline}» в расписании не задано время пары ${lesson.period}.`,
      )
    }
    if (lesson.parity && !['every', 'odd', 'even'].includes(lesson.parity)) {
      throw new Error(`У занятия «${lesson.discipline}» неизвестная чётность недели.`)
    }
    if (
      uniqueAudience(lesson).length === 0 ||
      uniqueAudience(lesson).some((member) => !member.group.trim())
    ) {
      throw new Error(`У занятия «${lesson.discipline}» не указана группа или подгруппа.`)
    }
  }
  if (
    !hasTeachingCalendar &&
    lessons.some(
      (lesson) =>
        (lesson.weeks?.length ?? 0) > 0 || lesson.alternating_with || (lesson.duration ?? 1) > 1,
    )
  ) {
    throw new Error(
      'В расписании есть точные недели или чередующиеся блоки; для TTX/1 они не представимы. Укажите календарь обучения для экспорта TTX/2.',
    )
  }
  if (hasTeachingCalendar && lessons.some((lesson) => !lesson.duration || !lesson.weeks?.length)) {
    throw new Error(
      'Для экспорта TTX/2 у каждого занятия должны быть указаны длительность и недели проведения.',
    )
  }
  if (hasTeachingCalendar) {
    const calendarWeeks = teachingWeeks ?? []
    const calendar = new Set(calendarWeeks)
    if (
      calendar.size !== calendarWeeks.length ||
      calendarWeeks.some((week) => !Number.isInteger(week) || week < 1 || week > 52)
    ) {
      throw new Error('Календарь TTX/2 содержит повторные или некорректные номера недель.')
    }
    for (const lesson of lessons) {
      const startPeriod = lesson.period
      const duration = lesson.duration
      if (
        typeof startPeriod !== 'number' ||
        !Number.isInteger(startPeriod) ||
        !startPeriod ||
        typeof duration !== 'number' ||
        !Number.isInteger(duration) ||
        duration < 1 ||
        duration > 16 ||
        startPeriod + duration - 1 > 16
      ) {
        throw new Error(`У занятия «${lesson.discipline}» некорректна длительность блока.`)
      }
      const weeks = lesson.weeks!
      if (new Set(weeks).size !== weeks.length || weeks.some((week) => !calendar.has(week))) {
        throw new Error(
          `Недели занятия «${lesson.discipline}» повторяются или отсутствуют в календаре.`,
        )
      }
      for (let period = startPeriod; period < startPeriod + duration; period++) {
        if (declaredPeriods.size && !declaredPeriods.has(period)) {
          throw new Error(
            `Для блока занятия «${lesson.discipline}» не задано время пары ${period}.`,
          )
        }
      }
    }
    const byID = new Map<number, Schedule['lessons'][number]>()
    for (const lesson of lessons) byID.set(lesson.id, lesson)
    for (const lesson of lessons) {
      const partnerID = lesson.alternating_with
      if (!partnerID) continue
      const partner = byID.get(partnerID)
      if (
        !partner ||
        partner.alternating_with !== lesson.id ||
        partner.day !== lesson.day ||
        partner.period !== lesson.period ||
        partner.duration !== lesson.duration ||
        lesson.weeks!.some((week) => partner.weeks!.includes(week))
      ) {
        throw new Error(
          `Связанный блок занятия «${lesson.discipline}» не образует корректную пару.`,
        )
      }
    }
  }
  for (const lesson of lessons) {
    const count = uniqueTeachers(lesson).length
    const expectedMode = count <= 1 ? 'single' : lesson.kind === 'lab' ? 'reserved_all' : 'joint'
    if (lesson.teacher_mode && lesson.teacher_mode !== expectedMode) {
      throw new Error(
        `У занятия «${lesson.discipline}» режим преподавателей не совпадает с составом команды; исправьте данные перед экспортом.`,
      )
    }
  }
  const groups = new Set(
    lessons.flatMap((lesson) => uniqueAudience(lesson).map(({ group }) => group)),
  )
  const teachers = new Set(lessons.flatMap(uniqueTeachers))
  const placeFor = (lesson: Schedule['lessons'][number]) => {
    if (lesson.location_kind === 'online') return 'online'
    if (lesson.location_kind === 'external')
      return lesson.place?.trim() ? `external:${lesson.place.trim()}` : 'external'
    if (lesson.location_kind === 'shared_facility')
      return lesson.place?.trim() ? `shared_facility:${lesson.place.trim()}` : 'shared_facility'
    return undefined
  }
  const rooms = new Set(
    lessons.flatMap((lesson) => (lesson.room && !placeFor(lesson) ? [lesson.room] : [])),
  )
  const places = new Map<string, string>()
  for (const lesson of lessons) {
    const key = placeFor(lesson)
    if (key)
      places.set(key, key === 'online' ? 'Онлайн' : key.replace(/^(external|shared_facility):/, ''))
  }
  const records = [
    {
      kind: 'source',
      id: `schedule-${schedule.id}`,
      format: hasTeachingCalendar ? 'ttx/2' : 'ttx/1',
      ...(hasTeachingCalendar ? { teaching_weeks: teachingWeeks } : {}),
      adapter: 'timetable-generator',
      file: `schedule-${schedule.id}.ttx`,
      title:
        placedOnly && unplaced.length ? `${schedule.name} · частичный просмотр` : schedule.name,
    },
    ...schedule.periods.map((period) => ({
      kind: 'period',
      n: period.number,
      start: period.starts_at,
      end: period.ends_at,
    })),
    ...[...groups].map((key) => ({ kind: 'group', key, size: null })),
    ...[...teachers].map((key) => ({ kind: 'teacher', key })),
    ...[...rooms].map((key) => ({
      kind: 'room',
      key,
      building: '',
      type: '',
      title: key,
      capacity: null,
    })),
    ...[...places].map(([key, title]) => ({ kind: 'place', key, title, virtual: true })),
    ...lessons.map((lesson) => {
      const day = lesson.day ? DAYS[lesson.day] : undefined
      if (!day || !lesson.period) {
        throw new Error(`У занятия «${lesson.discipline}» отсутствует день или номер пары.`)
      }

      return {
        kind: 'lesson',
        id: lesson.id,
        refs: [],
        audience: uniqueAudience(lesson).map(({ group, part, division }) => ({
          group,
          subgroup: part ?? null,
          ...(division ? { division } : {}),
        })),
        day,
        period: lesson.period,
        parity: lesson.parity ?? 'every',
        ...(hasTeachingCalendar ? { weeks: lesson.weeks, duration: lesson.duration } : {}),
        ...(lesson.alternating_with ? { alternating_with: lesson.alternating_with } : {}),
        lesson_type: lesson.kind,
        discipline: lesson.discipline,
        teachers: uniqueTeachers(lesson),
        ...(lesson.room && !placeFor(lesson) ? { room: lesson.room } : {}),
        ...(placeFor(lesson) ? { place: placeFor(lesson) } : {}),
      }
    }),
  ]

  return `${records.map((record) => JSON.stringify(record)).join('\n')}\n`
}

export function downloadSchedule(schedule: Schedule): void {
  const blob = new Blob([serializeSchedule(schedule)], {
    type: 'application/x-ndjson;charset=utf-8',
  })
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = `schedule-${schedule.id}.ttx`
  anchor.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 0)
}
