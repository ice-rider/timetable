import type { LessonKind, PortableDataset } from '@/entities/dataset'
import type { FormEventHandler } from 'react'

export type GroupDraft = PortableDataset['groups'][number]
export type TeacherDraft = { full_name: string; short_name: string }
export type DisciplineDraft = { name: string }
export type BuildingDraft = { name: string; address: string }
export type RoomDraft = Omit<PortableDataset['rooms'][number], 'key'>
export type CurriculumDraft = {
  discipline: string
  kind: LessonKind
  teacher: string
  room_type: string
  group: string
  semester_hours: number
}

export interface DatasetFormProps<Draft> {
  value: Draft
  onChange: (value: Draft) => void
  onSubmit: FormEventHandler<HTMLFormElement>
}
