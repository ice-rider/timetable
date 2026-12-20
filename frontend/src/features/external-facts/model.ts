import type { ExternalFact } from './ExternalFacts'

export type ScheduleExternalFact = {
  kind: 'ofp' | 'vuc'
  day: string
  date?: string
  start_minute?: number
  end_minute?: number
  room_display?: string
  group_ids: number[]
  group_labels: string[]
  weeks?: number[]
  weekly_source?: boolean
}

export type PortableExternalPE = {
  source_id: string
  sheet: string
  source_row: number
  group: string
  division?: string
  part?: number
  day: number
  declared_period: number
  start_minute: number
  end_minute: number
  weeks?: number[]
  teachers?: string[]
}

export function sourceClock(minutes?: number): string | undefined {
  if (minutes === undefined || !Number.isInteger(minutes) || minutes < 0 || minutes > 1440)
    return undefined
  return `${String(Math.floor(minutes / 60)).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`
}

export function externalScheduleRows(
  facts: ScheduleExternalFact[],
  group?: string | null,
  week?: number,
): ExternalFact[] {
  return facts.flatMap((fact) => {
    if (week && fact.weeks?.length && !fact.weeks.includes(week)) return []
    if (group && !fact.group_labels.includes(group)) return []
    return [
      {
        label: fact.kind === 'vuc' ? 'ВУЦ' : 'ОФП',
        group: group || fact.group_labels.join(', '),
        weekday: fact.day,
        date: fact.date,
        start: fact.kind === 'ofp' ? sourceClock(fact.start_minute) : undefined,
        end: fact.kind === 'ofp' ? sourceClock(fact.end_minute) : undefined,
        place: fact.kind === 'ofp' ? fact.room_display || 'Зал' : undefined,
        weekly: fact.weekly_source,
        reason:
          fact.kind === 'vuc'
            ? 'Весь день; время не задано'
            : fact.weekly_source
              ? 'Точные даты источник не задаёт'
              : undefined,
      },
    ]
  })
}

export function portablePERows(events: PortableExternalPE[], offGrid: Set<string>): ExternalFact[] {
  const days = ['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU']
  return events.map((event) => ({
    label: 'ОФП',
    group: [event.group, event.part ? `п/г ${event.part}` : undefined].filter(Boolean).join(' · '),
    weekday: days[event.day],
    start: sourceClock(event.start_minute),
    end: sourceClock(event.end_minute),
    place: 'Зал',
    weekly: !event.weeks?.length,
    offGrid: offGrid.has(`${event.sheet}:${event.source_row}`),
    reason: event.weeks?.length
      ? `Учебные недели: ${event.weeks.join(', ')}`
      : 'Точные даты источник не задаёт',
  }))
}
