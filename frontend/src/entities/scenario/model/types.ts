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
  kind: 'root'
}
