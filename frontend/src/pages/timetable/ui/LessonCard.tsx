import type { Lesson } from '@/entities/review-report'
import { LessonCard as SlotLesson, subgroupLabels } from '@/shared/ui/lesson-card'

import { subgroupEmphasis } from '@/shared/ui/subgroup-view/model.ts'

export type LessonCardVariant = 'teacher' | 'group' | 'room'

interface Props {
  lesson: Lesson
  rows?: Lesson[]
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
  rows = [lesson],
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
  const teacherNames = lesson.teachers.join(', ')
  const teachers =
    lesson.lesson_type === 'lab' && lesson.teachers.length > 1
      ? `${teacherNames} (все резервируют пару)`
      : teacherNames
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
      room={rows.length > 1 ? undefined : room}
      periodRange={
        (lesson.duration ?? 1) > 1
          ? `${lesson.period}–${lesson.period + lesson.duration! - 1}`
          : undefined
      }
      alternating={Boolean(lesson.alternating_with)}
      calendarRows={rows
        .flatMap((row) =>
          row.weeks
            ? [
                [
                  subgroupLabels(
                    row.audience.map((member) => ({
                      group: member.group,
                      part: member.subgroup ?? undefined,
                    })),
                    group,
                  ).join(', '),
                  `Недели ${row.weeks.join(', ')}`,
                  rows.length > 1 ? row.room : '',
                ]
                  .filter(Boolean)
                  .join(' · '),
              ]
            : [],
        )
        .sort((a, b) => a.localeCompare(b, 'ru'))}
      parity={showWeek ? lesson.parity : undefined}
      subgroups={lesson.weeks ? [] : subgroupLabels(audience, group)}
      subgroupAccent={emphasizeSubgroups ? subgroupEmphasis(audience, group) : undefined}
      note={lesson.note}
      {...appearance}
    />
  )
}
