import type { Lesson } from '@/entities/review-report'
import { LessonCard as SlotLesson, subgroupLabels } from '@/shared/ui/lesson-card'

import { subgroupEmphasis } from '@/shared/ui/subgroup-view/model.ts'

export type LessonCardVariant = 'teacher' | 'group' | 'room'

interface Props {
  lesson: Lesson
  violated: boolean
  variant?: LessonCardVariant
  group?: string
  showWeek?: boolean
  emphasizeSubgroups?: boolean
  compact?: boolean
  dense?: boolean
  highlighted?: boolean
}

export function LessonCard({
  lesson,
  variant = 'teacher',
  group,
  showWeek,
  emphasizeSubgroups,
  ...appearance
}: Props) {
  const groups = [...new Set(lesson.audience.map((member) => member.group))].join(', ')
  const audience = lesson.audience.map((member) => ({
    group: member.group,
    part: member.subgroup ?? undefined,
  }))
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
      parity={showWeek ? lesson.parity : undefined}
      subgroups={subgroupLabels(audience, group)}
      subgroupAccent={emphasizeSubgroups ? subgroupEmphasis(audience, group) : undefined}
      note={lesson.note}
      {...appearance}
    />
  )
}
