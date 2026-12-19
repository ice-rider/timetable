import type { Schedule } from '@/entities/schedule'
import type { HistoryMatch } from './api/history'

import { dayOf } from './historyDays'

export function compareClock(
  matches: HistoryMatch[],
  schedule: Pick<Schedule, 'dataset_version_id' | 'lessons'>,
) {
  // A dated observation or a bare label does not establish a weekly timetable.
  // This indicator compares start slots only; it is not semester or attendance coverage.
  const lessons = new Map(schedule.lessons.map((lesson) => [String(lesson.id), lesson]))
  const counts = {
    total: matches.length,
    unconfirmed: 0,
    wrongDataset: 0,
    unknown: 0,
    unplaced: 0,
    compared: 0,
    same: 0,
  }
  for (const match of matches) {
    if (match.state !== 'confirmed' || !match.activity_id || !match.manual) {
      counts.unconfirmed++
      continue
    }
    if (!schedule.dataset_version_id || match.dataset_version_id !== schedule.dataset_version_id) {
      counts.wrongDataset++
      continue
    }
    const row = match.historical
    const oldDay = dayOf(row?.day)
    if (
      !row ||
      row.date ||
      row.date_label ||
      !['compact', 'weekly_tandem', 'ie'].includes(row.format ?? '') ||
      !oldDay ||
      !Number.isInteger(row.period) ||
      (row.period ?? 0) < 1
    ) {
      counts.unknown++
      continue
    }
    const target = lessons.get(match.activity_id)
    if (!target || !target.placed) {
      counts.unplaced++
      continue
    }
    const newDay = dayOf(target.day)
    if (!newDay || !Number.isInteger(target.period) || (target.period ?? 0) < 1) {
      counts.unknown++
      continue
    }
    counts.compared++
    if (oldDay === newDay && row.period === target.period) counts.same++
  }
  return counts
}
