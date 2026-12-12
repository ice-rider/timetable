import { getJSON, postJSON, putJSON } from '@/shared/api'
import type {
  AnalyzeIssuesInput,
  IssueMappingInput,
  ReconciliationResult,
} from '../model/types.ts'

export function listDatasetVersionIssues(
  datasetVersionId: number,
  signal?: AbortSignal,
): Promise<ReconciliationResult> {
  return getJSON(`/api/dataset-versions/${datasetVersionId}/issues`, signal)
}

export function analyzeDatasetVersionIssues(
  datasetVersionId: number,
  input: AnalyzeIssuesInput,
): Promise<ReconciliationResult> {
  return postJSON(`/api/dataset-versions/${datasetVersionId}/issues`, input)
}

export function resolveDatasetVersionIssue(
  datasetVersionId: number,
  issueId: number,
  input: IssueMappingInput,
): Promise<ReconciliationResult> {
  return putJSON(`/api/dataset-versions/${datasetVersionId}/issues/${issueId}`, input)
}
