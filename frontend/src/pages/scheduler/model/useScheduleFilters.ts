import { useMemo, useState } from 'react'
import type { Schedule } from '@/entities/schedule'

type FilterKind = 'group' | 'teacher' | 'room'
type Week = 'odd' | 'even'

export function useScheduleFilters(schedule?: Schedule) {
  const [kind, setKind] = useState<FilterKind>('group')
  const [name, setName] = useState('')
  const [week, setWeek] = useState<Week>('odd')
  const options = useMemo(() => {
    const lessons = schedule?.lessons ?? []
    if (kind === 'group') {
      return [...new Set(lessons.flatMap((lesson) => lesson.audience))].sort()
    }
    if (kind === 'teacher') {
      return [...new Set(lessons.map((lesson) => lesson.teacher))].sort()
    }
    return [
      ...new Set(
        lessons.map((lesson) => lesson.room).filter((room): room is string => Boolean(room)),
      ),
    ].sort()
  }, [kind, schedule])

  function changeKind(value: FilterKind) {
    setKind(value)
    setName('')
  }

  return { kind, name, options, week, changeKind, setName, setWeek }
}
