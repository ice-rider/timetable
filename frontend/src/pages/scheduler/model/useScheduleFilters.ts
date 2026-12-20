import { useState } from 'react'

type FilterKind = 'group' | 'teacher' | 'room'
type Week = 'odd' | 'even'

export function useScheduleFilters() {
  const [kind, setKind] = useState<FilterKind>('group')
  const [name, setName] = useState('')
  const [week, setWeek] = useState<Week>('odd')

  function changeKind(value: FilterKind) {
    setKind(value)
    setName('')
  }

  return { kind, name, week, changeKind, setName, setWeek }
}
