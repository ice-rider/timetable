export type WorkflowStepID =
  'upload' | 'reconcile' | 'settings' | 'full-time' | 'part-time' | 'distance' | 'review'

export type WorkflowStep = {
  id: WorkflowStepID
  label: string
  summary: string
  status: 'ready' | 'current' | 'complete' | 'blocked'
  reason?: string
}

export const WORKFLOW_STEPS: { id: WorkflowStepID; label: string; summary: string }[] = [
  { id: 'upload', label: 'Загрузка', summary: 'Наборы и исходные книги' },
  { id: 'reconcile', label: 'Сверка', summary: 'История и замечания источников' },
  { id: 'settings', label: 'Правила', summary: 'Кафедры, доступность, профили' },
  { id: 'full-time', label: 'Очная форма', summary: 'Слой 1 · V1' },
  { id: 'part-time', label: 'Очно-заочная', summary: 'Слой 2 · V2' },
  { id: 'distance', label: 'Заочная форма', summary: 'Слой 3 · V3' },
  { id: 'review', label: 'Проверка', summary: 'Результат и экспорт' },
]
