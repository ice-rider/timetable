import type { Schedule } from '@/entities/schedule'
import { LessonCard as SlotLesson } from '@/shared/ui/lesson-card'

export function LessonCard({ lesson }: { lesson: Schedule['lessons'][number] }) {
  return (
    <SlotLesson
      subject={lesson.discipline}
      kind={lesson.kind}
      room={lesson.room}
      people={[lesson.audience.join(', '), lesson.teacher].filter(Boolean).join(' · ')}
      parity={lesson.parity}
    />
  )
}
