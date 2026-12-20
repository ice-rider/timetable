import type { PortableDataset } from '@/entities/dataset'

export const SECTIONS = [
  { id: 'groups', label: 'Группы', icon: '01' },
  { id: 'teachers', label: 'Преподаватели', icon: '02' },
  { id: 'disciplines', label: 'Дисциплины', icon: '03' },
  { id: 'rooms', label: 'Аудитории', icon: '04' },
  { id: 'load', label: 'Учебная нагрузка', icon: '05' },
] as const

export type SectionID = (typeof SECTIONS)[number]['id']
export function sectionCount(dataset: PortableDataset, section: SectionID): number {
  switch (section) {
    case 'groups':
      return dataset.groups.length
    case 'teachers':
      return dataset.teachers.length
    case 'disciplines':
      return dataset.disciplines.length
    case 'rooms':
      return dataset.rooms.length
    case 'load':
      return dataset.curriculum_items.length
  }
}
