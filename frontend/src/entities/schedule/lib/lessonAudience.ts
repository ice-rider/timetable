import type { Schedule, ScheduleAudienceMember } from '../model/types.ts'

export function lessonAudience(lesson: Schedule['lessons'][number]): ScheduleAudienceMember[] {
  // A stored generation preview can predate audience_members.
  return (
    lesson.audience_members ??
    lesson.audience.map((label) => {
      const subgroup = /^(.*) · п\/г ([1-9]\d*)$/u.exec(label)
      return subgroup ? { group: subgroup[1]!, part: Number(subgroup[2]) } : { group: label }
    })
  )
}
