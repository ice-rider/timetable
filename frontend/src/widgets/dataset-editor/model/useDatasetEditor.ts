import { useRef, useState, type FormEvent } from 'react'
import {
  blankDataset,
  importDataset,
  projectHours,
  readDataset,
  type DatasetImportCounts,
  type PortableDataset,
} from '@/entities/dataset'
import { ApiError } from '@/shared/api'
import type {
  BuildingDraft,
  CurriculumDraft,
  DisciplineDraft,
  GroupDraft,
  RoomDraft,
  TeacherDraft,
} from './drafts.ts'
import type { SectionID } from './sections.ts'

export function useDatasetEditor(onImported: (counts: DatasetImportCounts) => void) {
  const [dataset, setDataset] = useState(() => blankDataset('Новое расписание'))
  const [sourceRevision, setSourceRevision] = useState(0)
  const [section, setSection] = useState<SectionID>('groups')
  const [group, setGroup] = useState<GroupDraft>({ key: '', course: 1, size: 25 })
  const [teacher, setTeacher] = useState<TeacherDraft>({ full_name: '', short_name: '' })
  const [discipline, setDiscipline] = useState<DisciplineDraft>({ name: '' })
  const [building, setBuilding] = useState<BuildingDraft>({ name: '', address: '' })
  const [room, setRoom] = useState<RoomDraft>({
    building: '',
    name: '',
    type: 'lecture',
    capacity: 0,
    source_status: 'unknown',
  })
  const [item, setItem] = useState<CurriculumDraft>({
    discipline: '',
    kind: 'lecture',
    teacher: '',
    room_type: 'lecture',
    group: '',
    semester_hours: 36,
  })
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [academicPeriod, setAcademicPeriod] = useState('')
  const pendingFileID = useRef(0)

  function updateDataset(change: (current: PortableDataset) => PortableDataset) {
    setDataset(change)
  }

  function addGroup(event: FormEvent) {
    event.preventDefault()
    if (dataset.groups.some((entry) => entry.key === group.key.trim())) {
      setError(`Группа «${group.key.trim()}» уже добавлена.`)
      return
    }
    updateDataset((current) => ({
      ...current,
      groups: [...current.groups, { ...group, key: group.key.trim() }],
    }))
    setGroup({ ...group, key: '' })
    setError('')
  }

  function addTeacher(event: FormEvent) {
    event.preventDefault()
    const key = `teacher-${dataset.teachers.length + 1}`
    updateDataset((current) => ({
      ...current,
      teachers: [...current.teachers, { ...teacher, key }],
    }))
    setTeacher({ full_name: '', short_name: '' })
    setError('')
  }

  function addDiscipline(event: FormEvent) {
    event.preventDefault()
    const key = `discipline-${dataset.disciplines.length + 1}`
    updateDataset((current) => ({
      ...current,
      disciplines: [...current.disciplines, { ...discipline, key }],
    }))
    setDiscipline({ name: '' })
    setError('')
  }

  function addBuilding(event: FormEvent) {
    event.preventDefault()
    const key = `building-${dataset.buildings.length + 1}`
    updateDataset((current) => ({
      ...current,
      buildings: [...current.buildings, { ...building, key }],
    }))
    setBuilding({ name: '', address: '' })
    setRoom((current) => ({ ...current, building: key }))
    setError('')
  }

  function addRoom(event: FormEvent) {
    event.preventDefault()
    if (!Number.isSafeInteger(room.capacity) || room.capacity < 1) {
      setError('Укажите подтверждённую вместимость аудитории целым положительным числом.')
      return
    }
    const key = `room-${dataset.rooms.length + 1}`
    updateDataset((current) => ({
      ...current,
      rooms: [...current.rooms, { ...room, key }],
    }))
    setRoom((current) => ({ ...current, name: '', capacity: 0, source_status: 'unknown' }))
    setError('')
  }

  function addCurriculumItem(event: FormEvent) {
    event.preventDefault()
    if (item.semester_hours < 1) {
      setError('Укажите академические часы за семестр.')
      return
    }
    const projected = projectHours(item.semester_hours, dataset.semester_weeks)
    if (projected.weeklyCount > 20) {
      setError('Такая нагрузка превышает поддерживаемую частоту занятий.')
      return
    }
    updateDataset((current) => ({
      ...current,
      curriculum_items: [
        ...current.curriculum_items,
        {
          discipline: item.discipline,
          kind: item.kind,
          teacher: item.teacher,
          room_type: item.room_type,
          semester_hours: item.semester_hours,
          audience: [{ group: item.group }],
        },
      ],
    }))
    setError('')
  }

  async function loadFile(file?: File) {
    if (!file) return
    const id = ++pendingFileID.current
    try {
      const imported = readDataset(JSON.parse(await file.text()))
      if (id !== pendingFileID.current) return
      setDataset(imported)
      setSourceRevision((revision) => revision + 1)
      setSection('load')
      setError('')
    } catch (reason) {
      if (id !== pendingFileID.current) return
      setError(reason instanceof Error ? reason.message : 'Не удалось прочитать JSON-файл.')
    }
  }

  function downloadFile() {
    const blob = new Blob([`${JSON.stringify(dataset, null, 2)}\n`], {
      type: 'application/json',
    })
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = 'timetable-dataset.json'
    anchor.click()
    URL.revokeObjectURL(url)
  }

  async function applyDataset() {
    const period = academicPeriod.trim()
    if (period.length > 120) {
      setError('Учебный период должен содержать не более 120 символов.')
      return
    }
    if (
      !window.confirm(
        'Загрузить новую версию исходных данных? Существующие расписания сохранятся и останутся доступными для чтения. Учётные записи и журнал действий сохранятся.',
      )
    ) {
      return
    }
    setBusy(true)
    setError('')
    try {
      onImported(await importDataset(dataset, period || undefined))
    } catch (reason) {
      setError(reason instanceof ApiError ? reason.message : 'Не удалось загрузить набор данных.')
    } finally {
      setBusy(false)
    }
  }

  function setSemesterWeeks(weeks: number) {
    updateDataset((current) => ({ ...current, semester_weeks: weeks }))
  }

  function removeCurriculumItem(index: number) {
    updateDataset((current) => ({
      ...current,
      curriculum_items: current.curriculum_items.filter((_, itemIndex) => itemIndex !== index),
    }))
  }

  return {
    dataset,
    sourceRevision,
    academicPeriod,
    setAcademicPeriod,
    section,
    setSection,
    error,
    busy,
    loadFile,
    downloadFile,
    applyDataset,
    setSemesterWeeks,
    removeCurriculumItem,
    groupForm: { value: group, onChange: setGroup, onSubmit: addGroup },
    teacherForm: { value: teacher, onChange: setTeacher, onSubmit: addTeacher },
    disciplineForm: { value: discipline, onChange: setDiscipline, onSubmit: addDiscipline },
    buildingForm: { value: building, onChange: setBuilding, onSubmit: addBuilding },
    roomForm: { value: room, onChange: setRoom, onSubmit: addRoom },
    curriculumForm: { value: item, onChange: setItem, onSubmit: addCurriculumItem },
  }
}
