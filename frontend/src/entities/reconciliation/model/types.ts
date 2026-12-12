export interface IssueRowInput {
  sheet: string
  row: number
  teacher: string
  teacher_inherited?: boolean
}

export interface AnalyzeIssuesInput {
  source: string
  layer: string
  rows: IssueRowInput[]
  previous_dataset_version_id?: number
}

export interface IssueMappingInput {
  mapping: string
}

export interface Issue {
  id: number
  dataset_version_id: number
  document_version_id: number
  source: string
  sheet: string
  row: number
  field: string
  code: string
  severity: 'blocking' | 'warning'
  description: string
  suggestion: string
  state: 'open' | 'resolved' | 'recheck'
  layer: string
  mapping?: string
  author_id?: number
}

export interface ReconciliationResult {
  issues: Issue[]
  blocked_layers: string[]
}
