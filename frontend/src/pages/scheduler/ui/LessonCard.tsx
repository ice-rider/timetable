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
  const nonPhysicalLocation =
    lesson.location_kind === 'shared_facility'
      ? 'Общая площадка'
      : lesson.location_kind === 'online'
        ? 'Онлайн'
        : lesson.location_kind === 'external'
          ? 'Внешнее место'
          : undefined
  const place = nonPhysicalLocation ?? (rows.length > 1 ? undefined : lesson.room)
  const teachers = lesson.teacher_names?.length ? lesson.teacher_names : [lesson.teacher]
  const visibleTeachers =
    teachers.length > 2
      ? `${teachers.slice(0, 2).join(', ')} +${teachers.length - 2}`
      : teachers.join(', ')
  const teacherMode = lesson.teacher_mode
    ? {
        single: 'Преподаватель',
        joint: 'Совместное ведение',
        reserved_all: 'Зарезервированы все преподаватели',
      }[lesson.teacher_mode]
    : undefined
  return (
    <SlotLesson
      subject={lesson.discipline}
      kind={lesson.kind}
      room={place}
      note={lesson.display_room ?? lesson.room_reason}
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
      people={[groups, visibleTeachers].filter(Boolean).join(' · ')}
      peopleDetails={teachers.length > 2 ? teachers : undefined}
      peopleDetailsLabel={teachers.length > 2 ? 'Показать состав преподавателей' : undefined}
      peopleCaption={teacherMode}
      subgroups={lesson.weeks ? [] : subgroupLabels(audience, group)}
      subgroupAccent={emphasizeSubgroups ? subgroupEmphasis(audience, group) : undefined}
    />
  )
}
