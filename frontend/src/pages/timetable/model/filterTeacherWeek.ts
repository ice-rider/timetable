import type { EntityWeek } from './schedule.ts'

export type FilterKey = 'all' | 'lecture' | 'practice' | 'lab' | 'violations'

export function filterTeacherWeek(
  week: EntityWeek,
  filters: Set<FilterKey>,
  violatedLessons: Set<number>,
  selectedLessonIds: Set<number> | null,
): EntityWeek {
  if (
    (!selectedLessonIds || selectedLessonIds.size === 0) &&
    (filters.size === 0 || filters.has('all'))
  ) {
    return week
  }

  const lessons = week.lessons.filter((lesson) => {
    if (selectedLessonIds && !selectedLessonIds.has(lesson.id)) return false
    return (
      filters.has('all') ||
      filters.size === 0 ||
      (filters.has('lecture') && lesson.lesson_type === 'lecture') ||
      (filters.has('practice') && lesson.lesson_type === 'practice') ||
      (filters.has('lab') && lesson.lesson_type === 'lab') ||
      (filters.has('violations') && violatedLessons.has(lesson.id))
    )
  })
  const grid = new Map<string, typeof lessons>()
  for (const lesson of lessons) {
    const key = `${lesson.day}-${lesson.period}`
    const cell = grid.get(key)
    if (cell) cell.push(lesson)
    else grid.set(key, [lesson])
  }
  const ids = new Set(lessons.map((lesson) => lesson.id))

  return {
    ...week,
    lessons,
    grid,
    violations: week.violations.filter((violation) =>
      violation.lesson_ids.some((id) => ids.has(id)),
    ),
  }
}
