import type {
  Criterion,
  Issue,
  Lesson,
  Period,
  Room,
  Source,
  Violation,
} from '@/entities/review-report'

/** Клиентская модель после слияния нескольких файлов. */
export interface MergedModel {
  periods: Period[]
  lessons: Lesson[]
  teachers: string[] // ключи, отсортированы
  groups: string[] // union lesson.audience[].group, отсортированы
  rooms: Room[] // union Report.rooms по key, отсортированы
  violations: Violation[]
  soft: Criterion[] // union по key, weighted/value суммарно
  softTotal: number
  sources: Source[]
  issues: Issue[]
  violatedLessons: Set<number> // lesson_id → участвует в violation
}
