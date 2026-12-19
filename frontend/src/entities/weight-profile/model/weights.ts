export const SOFT_CRITERIA = [
  { key: 'gaps', title: 'Окна' },
  { key: 'subgroup_gaps', title: 'Окна подгрупп' },
  { key: 'corpus_transitions', title: 'Переходы между корпусами' },
  { key: 'teacher_compactness', title: 'Учебные дни преподавателей' },
  { key: 'min_working_days', title: 'Повторы дисциплины в один день' },
  { key: 'curriculum_compactness', title: 'Одиночные пары в дне' },
  { key: 'room_stability', title: 'Смена аудиторий у дисциплины' },
  { key: 'room_capacity_waste', title: 'Пустые места (десятки)' },
  { key: 'edge_slots', title: 'Первая и последняя пара' },
  { key: 'room_count', title: 'Задействовано аудиторий' },
  { key: 'teacher_preferences', title: 'Нежелательные слоты' },
  { key: 'study_period', title: 'Время по курсу и уровню обучения' },
  { key: 'historical_preferences', title: 'Подтверждённое прошлое расписание' },
] as const

export type CriterionKey = (typeof SOFT_CRITERIA)[number]['key']

// Current backend soft.DefaultWeights().
export const DEFAULT_WEIGHTS: Record<CriterionKey, number> = {
  gaps: 10,
  subgroup_gaps: 7,
  corpus_transitions: 5,
  teacher_compactness: 1,
  min_working_days: 2,
  curriculum_compactness: 2,
  room_stability: 1,
  room_capacity_waste: 1,
  edge_slots: 2,
  room_count: 0,
  teacher_preferences: 5,
  study_period: 1,
  historical_preferences: 0.05,
}

export type Weights = Record<CriterionKey, number>

// Plain-language decoding of every soft criterion, shown next to the row "?" marker.
export const CRITERION_DESCRIPTIONS: Record<CriterionKey, string> = {
  gaps: 'Окна между занятиями группы в целом или преподавателя в пределах одного дня.',
  subgroup_gaps: 'Окна подгрупп между общими парами группы и занятиями конкретной подгруппы.',
  corpus_transitions:
    'Переходы между корпусами — смена здания между соседними занятиями в один день.',
  teacher_compactness:
    'Учебные дни преподавателей — сколько учебных дней у преподавателя за неделю (меньше — больше свободных).',
  min_working_days: 'Повторы дисциплины в один день — не хватает различных дней для повторения.',
  curriculum_compactness:
    'Одиночные пары в дне — занятие пары изолировано, если у группы нет других занятий.',
  room_stability:
    'Смена аудиторий у дисциплины — на сколько дополнительных аудиторий рассчитано занятие.',
  room_capacity_waste:
    'Пустые места (десятки) — сколько целых десятков мест не занято в занятой аудитории.',
  edge_slots: 'Первая и последняя пара — занятия стоят в первом или последнем периоде дня.',
  room_count: 'Задействовано аудиторий — сколько аудиторий вообще вовлечено в расписание.',
  teacher_preferences:
    'Нежелательные слоты — занятия попадают в нежелательные слоты преподавателя или аудитории.',
  historical_preferences:
    'Учитывает вручную подтверждённые прежние время и аудиторию. Вес 0 отключает подсказку; обязательные ограничения сохраняются.',
  study_period:
    'Время по курсу и уровню обучения — младшие очные курсы предпочитают ранние пары, четвёртый курс мягко сдвигается позже, магистратура предпочитает 6–7-ю пару или конец короткой сетки. В точном календаре учитываются фактические проведения.',
}

export function normalizeWeights(weights: Partial<Record<string, number>>): Weights {
  const out = { ...DEFAULT_WEIGHTS }
  for (const c of SOFT_CRITERIA) {
    const v = weights[c.key]
    if (typeof v === 'number' && Number.isFinite(v) && v >= 0)
      out[c.key] = normalizeCriterionWeight(c.key, v)
  }
  return out
}

export function normalizeCriterionWeight(key: CriterionKey, value: number): number {
  return Number.isFinite(value)
    ? Math.max(0, key === 'historical_preferences' ? value : Math.trunc(value))
    : 0
}
