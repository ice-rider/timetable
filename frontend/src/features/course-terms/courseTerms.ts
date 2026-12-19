import { getJSON, putJSON } from '@/shared/api'

export type CourseTerm = {
  start_week?: number
  teaching_weeks: number
  confirmed: boolean
  draft_surplus_hours?: number
}

export type CourseTermItem = {
  item_id: number
  discipline: string
  kind: string
  required_hours: number
  draft_reserve_occurrences?: number
  editable: boolean
  reason?: string
  course_term: CourseTerm | null
}

export type CourseTermsSnapshot = {
  dataset_version_id: number
  revision: number
  semester_weeks?: number
  items: CourseTermItem[]
}

export const courseTermsKey = (datasetVersionID: number | null) =>
  ['dataset-course-terms', datasetVersionID] as const
const termsPath = (datasetVersionID: number) =>
  `/api/dataset-versions/${datasetVersionID}/course-terms`

export function listCourseTerms(
  datasetVersionID: number,
  signal?: AbortSignal,
): Promise<CourseTermsSnapshot> {
  return getJSON(termsPath(datasetVersionID), signal)
}

export function putCourseTerm(
  datasetVersionID: number,
  itemID: number,
  revision: number,
  term: CourseTerm | null,
): Promise<CourseTermsSnapshot> {
  return putJSON(`${termsPath(datasetVersionID)}/${itemID}`, { revision, course_term: term })
}

export type TermDraft = {
  start: string
  weeks: string
  confirmed: boolean
  surplus: string
  base: string | null
}

export const termSignature = (term: CourseTerm | null) =>
  term &&
  JSON.stringify([
    term.start_week ?? 0,
    term.teaching_weeks,
    term.confirmed,
    term.draft_surplus_hours ?? 0,
  ])

export function initialDraft(term: CourseTerm | null, semesterWeeks = 52): TermDraft {
  return {
    start: term?.start_week ? String(term.start_week) : '',
    weeks: String(term?.teaching_weeks ?? Math.min(12, semesterWeeks)),
    confirmed: term?.confirmed ?? false,
    surplus: String(term?.draft_surplus_hours ?? 0),
    base: termSignature(term),
  }
}

export function parseDraft(
  draft: TermDraft,
  semesterWeeks = 52,
  allowsSurplus = true,
): CourseTerm | null {
  const start = draft.start === '' ? 0 : Number(draft.start)
  const weeks = Number(draft.weeks)
  const surplus = Number(draft.surplus)
  if (
    (draft.start !== '' && !/^\d+$/.test(draft.start)) ||
    !/^\d+$/.test(draft.weeks) ||
    !/^\d+$/.test(draft.surplus) ||
    !Number.isInteger(start) ||
    start < 0 ||
    start > semesterWeeks ||
    !Number.isInteger(weeks) ||
    weeks < 1 ||
    weeks > semesterWeeks ||
    (start > 0 && start + weeks - 1 > semesterWeeks) ||
    !Number.isInteger(surplus) ||
    surplus < 0 ||
    surplus > 104 ||
    surplus % 2 !== 0 ||
    (!allowsSurplus && surplus !== 0)
  )
    return null
  return {
    start_week: start,
    teaching_weeks: weeks,
    confirmed: draft.confirmed,
    draft_surplus_hours: surplus,
  }
}

export type TermDrafts = Record<string, TermDraft>
const storageKey = (ownerID: number) => `timetable.course-term-drafts.v1.${ownerID}`

export function readDrafts(ownerID: number): TermDrafts {
  try {
    const stored: unknown = JSON.parse(sessionStorage.getItem(storageKey(ownerID)) ?? '{}')
    if (!stored || typeof stored !== 'object') return {}
    return Object.fromEntries(
      Object.entries(stored)
        .filter(
          ([key, value]) =>
            /^[1-9]\d*:[1-9]\d*$/.test(key) &&
            value &&
            typeof value === 'object' &&
            typeof value.start === 'string' &&
            typeof value.weeks === 'string' &&
            typeof value.surplus === 'string' &&
            typeof value.confirmed === 'boolean' &&
            (value.base === null || typeof value.base === 'string'),
        )
        .map(([key, value]) => [
          key,
          {
            start: value.start,
            weeks: value.weeks,
            surplus: value.surplus,
            confirmed: value.confirmed,
            base: value.base,
          },
        ]),
    )
  } catch {
    return {}
  }
}

export function writeDrafts(ownerID: number, drafts: TermDrafts): boolean {
  try {
    if (Object.keys(drafts).length === 0) sessionStorage.removeItem(storageKey(ownerID))
    else sessionStorage.setItem(storageKey(ownerID), JSON.stringify(drafts))
    return true
  } catch {
    return false
  }
}
