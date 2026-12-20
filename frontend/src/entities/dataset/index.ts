export {
  fetchDatasetSummary,
  getDemoDatasetStatus,
  importDataset,
  loadDemoDataset,
} from './api/dataset.ts'
export {
  getTeacherDepartments,
  listDepartmentAliases,
  listDepartments,
  listFaculties,
  resolveDepartmentAlias,
  saveDepartment,
  saveDepartmentAlias,
  saveFaculty,
  saveTeacherDepartments,
} from './api/departments.ts'
export type {
  DepartmentAliasDTO,
  DepartmentDTO,
  DepartmentResolutionDTO,
  FacultyDTO,
} from './api/departments.ts'
export { projectHours, summarizeHours } from './lib/curriculumHours.ts'
export { blankDataset, readDataset } from './lib/portableDataset.ts'
export type {
  DatasetImportCounts,
  DatasetSummary,
  LessonKind,
  PortableDataset,
} from './model/types.ts'
