import type { Dispatch, SetStateAction } from 'react'
import type { MergedModel } from '../model/types.ts'
import type { UploadError } from '../model/useTimetableUpload.ts'
import { useTimetableView } from '../model/useTimetableView.ts'
import type { ScheduleViewPreferences } from '../model/viewPreferences.ts'
import { CommonFreeSlots } from './CommonFreeSlots.tsx'
import { TimetableContent } from './TimetableContent.tsx'
import { TimetableNavigation } from './TimetableNavigation.tsx'
import { TimetableSummary } from './TimetableSummary.tsx'
import { TimetableToolbar } from './TimetableToolbar.tsx'
import { UploadWarning } from './UploadScreen.tsx'

interface Props {
  model: MergedModel
  errors: UploadError[]
  reset: () => void
  viewPreferences: ScheduleViewPreferences
  setViewPreferences: Dispatch<SetStateAction<ScheduleViewPreferences>>
  compactTeachers: boolean
  setCompactTeachers: (checked: boolean) => void
}

export function TimetableWorkspace({
  model,
  errors,
  reset,
  viewPreferences,
  setViewPreferences,
  compactTeachers,
  setCompactTeachers,
}: Props) {
  const view = useTimetableView(model)

  return (
    <div className="app-main mx-auto max-w-[1600px] px-4 py-4">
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
      />
      <TimetableContent
        model={model}
        view={view}
        viewPreferences={viewPreferences}
        compactTeachers={compactTeachers}
      />
      {view.commonFreeOpen && (
        <CommonFreeSlots
          open
          onClose={() => view.setCommonFreeOpen(false)}
          refs={view.commonFreeRefs}
          model={model}
          tab={view.tab}
        />
      )}
    </div>
  )
}
