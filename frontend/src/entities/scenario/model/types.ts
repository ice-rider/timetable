export interface CreateScenarioInput {
  request_id: string
  name: string
  dataset_version_id: number
  weight_profile_id: number
  seed: number
}

export interface Scenario {
  id: number
  name: string
  dataset_version_id: number
  academic_period: string
  weight_profile_id: number
  seed: number
  root_version_id: number
}

export interface ScenarioVersion {
  id: number
  scenario_id: number
  kind: 'root' | 'result' | 'manual' | 'preview' | 'layer' | 'restore'
  parent_id?: number
  restored_from_version_id?: number
  vuc_day?: 'MO' | 'TH'
  vuc_version_id?: number
  layer?: 'full_time' | 'full_time_part_time' | 'all_forms'
  schedule_id?: number
  remaining_lesson_ids?: number[]
  warnings?: string[]
  complete?: boolean
  scenario_name?: string
  approved?: boolean
  created_at?: string
  author?: string
  placed?: number
  hard_violations?: number
  soft_penalty?: number
  preview_job_id?: string
  best_revision?: string
}

export interface ForkScenarioInput {
  request_id: string
  name: string
  version_id: number
}

export interface VUCDayVersionInput {
  parent_version_id: number
  day: 'MO' | 'TH'
}

export type ScenarioLayer = 'full_time' | 'full_time_part_time' | 'all_forms'

export interface ScenarioLayerState {
  scenario_id: number
  current_layer: ScenarioLayer | 'complete'
  active_job_id?: string
  result_job_id?: string
  parent_schedule_id?: number
  vuc_version_id?: number
  revision: number
}

export interface AdvanceScenarioLayerInput {
  revision: number
}

export interface RestoreScenarioVersionResult {
  scenario_id: number
  version_id: number
  schedule_id: number
  restored_from_version_id: number
  revision: number
  layer: ScenarioLayer
  complete: boolean
}
