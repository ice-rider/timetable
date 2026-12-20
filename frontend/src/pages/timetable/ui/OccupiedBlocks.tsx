import type { Lesson } from '@/entities/review-report'
import { alternatingCards } from '@/shared/ui/lesson-card/alternating'

// Keep each occupied band visible even when a different lesson starts inside
// this block. Do not row-span the grid: that would hide independent collisions.
export function OccupiedBlocks({ lessons, period }: { lessons: Lesson[]; period: number }) {
  const continuing = lessons.filter((lesson) => lesson.period < period)
  return alternatingCards(continuing).map((rows) => {
    const lesson = rows[0]!
    const range = `${lesson.period}–${lesson.period + (lesson.duration ?? 1) - 1}`
    const title = `${lesson.discipline} · пары ${range}`
    return (
      <span
        className="schedule-occupied-band"
        role="img"
        key={lesson.id}
        title={title}
        aria-label={title}
      >
        <span aria-hidden="true">{range}</span>
      </span>
    )
  })
}
