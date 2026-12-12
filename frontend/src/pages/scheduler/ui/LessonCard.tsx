import { lessonAudience, type Schedule } from '@/entities/schedule'
import { LessonCard as SlotLesson, subgroupLabels } from '@/shared/ui/lesson-card'

import { subgroupEmphasis } from '@/shared/ui/subgroup-view/model.ts'

export function LessonCard({
  lesson,
  group,
  rows = [lesson],
  actualWeek = false,
  emphasizeSubgroups,
}: {
  lesson: Schedule['lessons'][number]
  rows?: Schedule['lessons']
  actualWeek?: boolean
  group?: string
  emphasizeSubgroups?: boolean
}) {
  const audience = lessonAudience(lesson)
  const groups = group ? '' : [...new Set(audience.map((member) => member.group))].join(', ')
  return (
    <SlotLesson
      subject={lesson.discipline}
      kind={lesson.kind}
      room={rows.length > 1 ? undefined : lesson.room}
      periodRange={
        lesson.period && (lesson.duration ?? 1) > 1
          ? `${lesson.period}–${lesson.period + lesson.duration! - 1}`
          : undefined
      }
      alternating={Boolean(lesson.alternating_with) && !actualWeek}
      calendarRows={rows
        .flatMap((row) =>
          row.weeks
            ? [
                [
                  subgroupLabels(lessonAudience(row), group).join(', '),
                  actualWeek ? '' : `Недели ${row.weeks.join(', ')}`,
                  rows.length > 1 ? row.room : '',
                ]
                  .filter(Boolean)
                  .join(' · '),
              ]
            : [],
        )
        .sort((a, b) => a.localeCompare(b, 'ru'))}
      people={[groups, lesson.teacher].filter(Boolean).join(' · ')}
      subgroups={lesson.weeks ? [] : subgroupLabels(audience, group)}
      subgroupAccent={emphasizeSubgroups ? subgroupEmphasis(audience, group) : undefined}
    />
  )
}
