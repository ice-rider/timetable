import { useState } from 'react'
import type { FilterKey } from './filterTeacherWeek.ts'
import type { EntityRef, ParityTab } from './schedule.ts'
import type { MergedModel } from './types.ts'

export type Screen =
  'single-teacher' | 'single-group' | 'multi-teacher' | 'room' | 'compare' | 'violations'

export function useTimetableView(model: MergedModel) {
  const [screen, setScreen] = useState<Screen>('single-teacher')
  const [tab, setTab] = useState<ParityTab>('collapse')
  const [filters, setFilters] = useState<Set<FilterKey>>(() => new Set(['all']))
  const [selectedLessonIds, setSelectedLessonIds] = useState<Set<number> | null>(null)
  const [teacher, setTeacher] = useState<string | null>(model.teachers[0] ?? null)
  const [group, setGroup] = useState<string | null>(model.groups[0] ?? null)
  const [selectedTeachers, setSelectedTeachers] = useState(() => model.teachers.slice(0, 2))
  const [selectedRooms, setSelectedRooms] = useState(() =>
    model.rooms.slice(0, 2).map((room) => room.key),
  )
  const [commonFreeOpen, setCommonFreeOpen] = useState(false)
  const [highlightCommonFree, setHighlightCommonFree] = useState(false)

  function changeScreen(next: Screen) {
    setScreen(next)
    setCommonFreeOpen(false)
    if (next !== 'single-teacher') setSelectedLessonIds(null)
  }

  function selectTeacher(name: string) {
    setTeacher(name)
    setSelectedLessonIds(null)
  }

  function selectViolation(lessonIds: number[]) {
    if (lessonIds.length === 0) {
      setSelectedLessonIds(null)
      return
    }
    const selectedIds = new Set(lessonIds)
    setSelectedLessonIds(selectedIds)
    const selectedTeacher = model.lessons.find(
      (lesson) => selectedIds.has(lesson.id) && lesson.teachers.length > 0,
    )?.teachers[0]
    if (selectedTeacher) openTeacher(selectedTeacher)
  }

  function openTeacher(name: string) {
    setScreen('single-teacher')
    setTeacher(name)
  }

  function openGroup(name: string) {
    setScreen('single-group')
    setGroup(name)
  }

  function openRoom(key: string) {
    setScreen('room')
    setSelectedRooms([key])
  }

  const commonFreeRefs: EntityRef[] =
    screen === 'multi-teacher'
      ? selectedTeachers.map((name) => ({ kind: 'teacher', name }))
      : selectedRooms.map((name) => ({ kind: 'room', name }))

  return {
    screen,
    changeScreen,
    openViolations: () => setScreen('violations'),
    tab,
    setTab,
    filters,
    setFilters,
    selectedLessonIds,
    selectViolation,
    teacher,
    selectTeacher,
    openTeacher,
    group,
    setGroup,
    openGroup,
    selectedTeachers,
    setSelectedTeachers,
    selectedRooms,
    setSelectedRooms,
    openRoom,
    commonFreeRefs,
    commonFreeOpen,
    setCommonFreeOpen,
    highlightCommonFree,
    setHighlightCommonFree,
  }
}

export type TimetableView = ReturnType<typeof useTimetableView>
