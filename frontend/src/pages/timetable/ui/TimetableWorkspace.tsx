import { ExternalFacts } from '@/features/external-facts/ExternalFacts'
import { externalScheduleRows, type ScheduleExternalFact } from '@/features/external-facts/model'
import { useState, type Dispatch, type SetStateAction } from 'react'
import { Link } from 'react-router'
import type { MergedModel } from '../model/types.ts'
import type { UploadError } from '../model/useTimetableUpload.ts'
import { useTimetableView } from '../model/useTimetableView.ts'
import type { ScheduleViewPreferences } from '../model/viewPreferences.ts'
import { CommonFreeSlots } from './CommonFreeSlots.tsx'
import { TimetableContent } from './TimetableContent.tsx'
import { TimetableNavigation } from './TimetableNavigation.tsx'
import { TimetableSummary } from './TimetableSummary.tsx'
import { TimetableToolbar } from './TimetableToolbar.tsx'
import type { NativeDraftHandoff } from '../model/useGeneratedTimetable.ts'
import { VisualizerDraft } from './VisualizerDraft.tsx'
import { UploadWarning } from './UploadScreen.tsx'

interface Props {
  model: MergedModel
  errors: UploadError[]
  draftEditorHref?: string
  nativeDraft?: NativeDraftHandoff
  externalFacts?: ScheduleExternalFact[]
  reset: () => void
  viewPreferences: ScheduleViewPreferences
  setViewPreferences: Dispatch<SetStateAction<ScheduleViewPreferences>>
  compactTeachers: boolean
  setCompactTeachers: (checked: boolean) => void
}

export function TimetableWorkspace({
  model,
  errors,
  draftEditorHref,
  nativeDraft,
  externalFacts = [],
  reset,
  viewPreferences,
  setViewPreferences,
  compactTeachers,
  setCompactTeachers,
}: Props) {
  const view = useTimetableView(model)
  const [actualWeek, setActualWeek] = useState(0)
  const [editingDraft, setEditingDraft] = useState(false)
  const teachingWeeks = [
    ...new Set(model.sources.flatMap((source) => source.teaching_weeks ?? [])),
  ].sort((a, b) => a - b)
  const weekModel: MergedModel = actualWeek
    ? {
        ...model,
        sources: model.sources.map((source) => ({ ...source, teaching_weeks: [actualWeek] })),
        lessons: model.lessons
          .filter((lesson) =>
            lesson.weeks
              ? lesson.weeks.includes(actualWeek)
              : lesson.parity === 'every' || (actualWeek % 2 === 1) === (lesson.parity === 'odd'),
          )
          .map((lesson) => ({
            ...lesson,
            parity: 'every',
            alternating_with: undefined,
            weeks: undefined,
          })),
      }
    : model
  const weekView = actualWeek ? { ...view, tab: 'odd' as const } : view

  if (editingDraft && nativeDraft)
    return <VisualizerDraft handoff={nativeDraft} onExit={() => setEditingDraft(false)} />

  return (
    <div className="timetable-workspace">
      <p className="schedule-view-only no-print">
        {draftEditorHref ? (
          <>
            {nativeDraft && (
              <button type="button" className="quiet-button" onClick={() => setEditingDraft(true)}>
                Перенос в черновике
              </button>
            )}{' '}
            <Link to={draftEditorHref}>Черновик в планировщике</Link>
          </>
        ) : (
          'Просмотр расписания. Переносы доступны в черновике соответствующего сценария, не в просмотре файла.'
        )}
      </p>
      {errors.length > 0 && <UploadWarning errors={errors} />}
      <TimetableSummary
        model={model}
        selectedLessonIds={view.selectedLessonIds}
        onSelectViolation={view.selectViolation}
        onOpenViolations={view.openViolations}
        onReset={reset}
      />
      <TimetableNavigation screen={view.screen} onChange={view.changeScreen} />
      <TimetableToolbar
        model={model}
        view={view}
        viewPreferences={viewPreferences}
        setViewPreferences={setViewPreferences}
        compactTeachers={compactTeachers}
        setCompactTeachers={setCompactTeachers}
        teachingWeeks={teachingWeeks}
        actualWeek={actualWeek}
        setActualWeek={setActualWeek}
      />
      <ExternalFacts
        facts={externalScheduleRows(
          externalFacts,
          view.screen === 'single-group' ? view.group : undefined,
          actualWeek,
        )}
      />
      <TimetableContent
        model={weekModel}
        view={weekView}
        viewPreferences={viewPreferences}
        compactTeachers={compactTeachers}
      />
      {view.commonFreeOpen && (
        <CommonFreeSlots
          open
          onClose={() => view.setCommonFreeOpen(false)}
          refs={view.commonFreeRefs}
          model={weekModel}
          tab={weekView.tab}
        />
      )}
    </div>
  )
}
