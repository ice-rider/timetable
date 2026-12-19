export {
  createWeightProfile,
  deleteWeightProfile,
  getWeightProfile,
  listWeightProfiles,
  updateWeightProfile,
} from './api/weightProfiles.ts'
export {
  CRITERION_DESCRIPTIONS,
  DEFAULT_WEIGHTS,
  normalizeWeights,
  normalizeCriterionWeight,
  SOFT_CRITERIA,
} from './model/weights.ts'
export type { CriterionKey, Weights } from './model/weights.ts'
export type { WeightProfile } from './model/types.ts'
