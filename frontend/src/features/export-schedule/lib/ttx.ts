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

export function serializeSchedule(schedule: Schedule, placedOnly = false): string {
  const unplaced = schedule.lessons.filter((lesson) => !lesson.placed)
  if (unplaced.length > 0 && !placedOnly) {
    throw new Error(`Нельзя экспортировать полное расписание: не размещено занятий — ${unplaced.length}.`)
  }

  const lessons = placedOnly ? schedule.lessons.filter((lesson) => lesson.placed) : schedule.lessons

  const teachingWeeks = schedule.teaching_weeks
  const groups = new Set(
    lessons.flatMap((lesson) => lessonAudience(lesson).map(({ group }) => group)),
  )
  const teachers = new Set(
    lessons.flatMap((lesson) => (lesson.teacher ? [lesson.teacher] : [])),
  )
  const rooms = new Set(lessons.flatMap((lesson) => (lesson.room ? [lesson.room] : [])))
  const records = [
    {
      kind: 'source',
      id: `schedule-${schedule.id}`,
      format: teachingWeeks ? 'ttx/2' : 'ttx/1',
      ...(teachingWeeks ? { teaching_weeks: teachingWeeks } : {}),
      adapter: 'timetable-generator',
      file: `schedule-${schedule.id}.ttx`,
      title: placedOnly && unplaced.length ? `${schedule.name} · частичный просмотр` : schedule.name,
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
    ...lessons.map((lesson) => {
      const day = lesson.day ? DAYS[lesson.day] : undefined
      if (!day || !lesson.period) {
        throw new Error(`У занятия «${lesson.discipline}» отсутствует день или номер пары.`)
      }

      return {
        kind: 'lesson',
        id: lesson.id,
        refs: [],
        audience: lessonAudience(lesson).map(({ group, part, division }) => ({
          group,
          subgroup: part ?? null,
          ...(division ? { division } : {}),
        })),
        day,
        period: lesson.period,
        parity: lesson.parity ?? 'every',
        ...(teachingWeeks ? { weeks: lesson.weeks, duration: lesson.duration } : {}),
        ...(lesson.alternating_with ? { alternating_with: lesson.alternating_with } : {}),
        lesson_type: lesson.kind,
        discipline: lesson.discipline,
        teachers: lesson.teacher ? [lesson.teacher] : [],
        ...(lesson.room ? { room: lesson.room } : {}),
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
