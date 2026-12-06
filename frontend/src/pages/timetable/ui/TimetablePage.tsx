import { useState } from 'react'
import { useGeneratedTimetable } from '../model/useGeneratedTimetable.ts'
import { useTimetableUpload } from '../model/useTimetableUpload.ts'
import { useScheduleViewPreferences } from '../model/viewPreferences.ts'
import { TimetableWorkspace } from './TimetableWorkspace.tsx'
import { UploadScreen } from './UploadScreen.tsx'

export function TimetablePage() {
  const { phase, uploadFiles, reset } = useTimetableUpload()
  const generatedFileMissing = useGeneratedTimetable(uploadFiles)
  const [viewPreferences, setViewPreferences] = useScheduleViewPreferences()
  const [compactTeachers, setCompactTeachers] = useState(false)

  return (
    <div className="app-root min-h-screen bg-slate-50 text-slate-900">
      {phase.kind === 'ready' ? (
        <TimetableWorkspace
          model={phase.model}
          errors={phase.errors}
          reset={reset}
          viewPreferences={viewPreferences}
          setViewPreferences={setViewPreferences}
          compactTeachers={compactTeachers}
          setCompactTeachers={setCompactTeachers}
        />
      ) : (
        <UploadScreen
          phase={phase}
          generatedFileMissing={generatedFileMissing}
          onUpload={uploadFiles}
          onReset={reset}
        />
      )}
    </div>
  )
}
