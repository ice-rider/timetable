import type { PortableDataset } from '../model/types.ts'

export function projectHours(hours: number, semesterWeeks: number) {
  const units = Math.round(hours / semesterWeeks)
  const weeklyCount = Math.floor(units / 2)
  const biweeklyCount = units % 2
  return {
    weeklyCount,
    biweeklyCount,
    scheduledHours: (2 * weeklyCount + biweeklyCount) * semesterWeeks,
  }
}

export function summarizeHours(items: PortableDataset['curriculum_items'], semesterWeeks: number) {
  let enteredHours = 0
  let scheduledHours = 0
  for (const item of items) {
    enteredHours += item.semester_hours
    scheduledHours += projectHours(item.semester_hours, semesterWeeks).scheduledHours
  }
  return { enteredHours, scheduledHours, weeklyHours: scheduledHours / semesterWeeks }
}
