import { getJSON, putJSON } from '@/shared/api'

export interface FacultyDTO {
  key: string
  name: string
}

export interface DepartmentDTO {
  key: string
  name: string
  faculty_key?: string
}

export interface DepartmentAliasDTO {
  department_key: string
  alias: string
  normalized: string
  verified: boolean
}

export interface DepartmentResolutionDTO {
  status: 'unresolved' | 'resolved' | 'ambiguous'
  department_key: string
  candidate_count: number
}

export const listFaculties = (signal?: AbortSignal) =>
  getJSON<FacultyDTO[]>('/api/faculties', signal)
export const listDepartments = (signal?: AbortSignal) =>
  getJSON<DepartmentDTO[]>('/api/departments', signal)
export const listDepartmentAliases = (signal?: AbortSignal) =>
  getJSON<DepartmentAliasDTO[]>('/api/department-aliases', signal)
export const resolveDepartmentAlias = (name: string, signal?: AbortSignal) =>
  getJSON<DepartmentResolutionDTO>(
    `/api/department-aliases?name=${encodeURIComponent(name)}`,
    signal,
  )
export const saveFaculty = (key: string, name: string) =>
  putJSON<FacultyDTO>(`/api/faculties/${encodeURIComponent(key)}`, { name })
export const saveDepartment = (key: string, input: { name: string; faculty_key?: string }) =>
  putJSON<DepartmentDTO>(`/api/departments/${encodeURIComponent(key)}`, input)
export const saveDepartmentAlias = (input: Omit<DepartmentAliasDTO, 'normalized'>) =>
  putJSON<DepartmentAliasDTO>('/api/department-aliases', input)
export const getTeacherDepartments = (id: number, signal?: AbortSignal) =>
  getJSON<string[]>(`/api/teachers/${id}/departments`, signal)
export const saveTeacherDepartments = (id: number, department_keys: string[]) =>
  putJSON<string[]>(`/api/teachers/${id}/departments`, { department_keys })
