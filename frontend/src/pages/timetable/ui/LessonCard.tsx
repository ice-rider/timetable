import type { Lesson } from '@/entities/review-report'
import { LessonCard as SlotLesson } from '@/shared/ui/lesson-card'

export type LessonCardVariant = 'teacher' | 'group' | 'room'

interface Props {
  lesson: Lesson
  violated: boolean
  variant?: LessonCardVariant
  compact?: boolean
  dense?: boolean
  highlighted?: boolean
}

export function LessonCard({ lesson, variant = 'teacher', ...appearance }: Props) {
  const groups = lesson.audience
    .map(({ group, subgroup }) => (subgroup ? `${group} п/г ${subgroup}` : group))
    .join(', ')
  const teachers = lesson.teachers.join(', ')
  const people =
    variant === 'room'
      ? [groups, teachers].filter(Boolean).join(' · ')
      : variant === 'group'
        ? teachers
        : groups
  const room =
    lesson.room ||
    (lesson.place === 'online'
      ? 'Онлайн'
      : lesson.place === 'none'
        ? 'Без аудитории'
        : lesson.place)

  return (
    <SlotLesson
      subject={lesson.discipline}
      kind={lesson.lesson_type}
      people={people}
      room={room}
      parity={lesson.parity}
      note={lesson.note}
      {...appearance}
    />
  )
}
