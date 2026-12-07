import { lessonAudience, type Schedule } from '@/entities/schedule'
import { LessonCard as SlotLesson, subgroupLabels } from '@/shared/ui/lesson-card'

import { subgroupEmphasis } from '@/shared/ui/subgroup-view/model.ts'

export function LessonCard({
  lesson,
  group,
  emphasizeSubgroups,
}: {
  lesson: Schedule['lessons'][number]
  group?: string
  emphasizeSubgroups?: boolean
}) {
  const audience = lessonAudience(lesson)
  const groups = group ? '' : [...new Set(audience.map((member) => member.group))].join(', ')
  return (
    <SlotLesson
      subject={lesson.discipline}
      kind={lesson.kind}
      room={lesson.room}
      people={[groups, lesson.teacher].filter(Boolean).join(' · ')}
      subgroups={subgroupLabels(audience, group)}
      subgroupAccent={emphasizeSubgroups ? subgroupEmphasis(audience, group) : undefined}
    />
  )
}
