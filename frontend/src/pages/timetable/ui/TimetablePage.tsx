import { useState } from 'react'
import { useGeneratedTimetable } from '../model/useGeneratedTimetable.ts'
import { useTimetableUpload } from '../model/useTimetableUpload.ts'
import { useScheduleViewPreferences } from '../model/viewPreferences.ts'
import { TimetableWorkspace } from './TimetableWorkspace.tsx'
import { UploadScreen } from './UploadScreen.tsx'

export function TimetablePage() {
  const { phase, uploadFiles, reset } = useTimetableUpload()
  const saved = useGeneratedTimetable(uploadFiles)
  const resetView = () => {
    saved.close?.()
    reset()
  }
  const [viewPreferences, setViewPreferences] = useScheduleViewPreferences()
  const [compactTeachers, setCompactTeachers] = useState(false)

  return (
    <div className="app-root min-h-screen bg-slate-50 text-slate-900">
      {saved.loading ? (
        <p role="status" className="mx-auto max-w-3xl px-4 py-16">
          Открываем сохранённое расписание…
        </p>
      ) : saved.error ? (
        <div className="mx-auto max-w-3xl px-4 py-16">
          <p role="alert">Не удалось открыть сохранённое расписание: {saved.error}</p>
          {saved.retry && (
            <button className="quiet-button" type="button" onClick={saved.retry}>
              Повторить
            </button>
          )}
          <button className="quiet-button" type="button" onClick={resetView}>
            К выбору файла
          </button>
        </div>
      ) : phase.kind === 'ready' ? (
        <TimetableWorkspace
          model={phase.model}
          errors={phase.errors}
          draftEditorHref={saved.draftEditorHref}
          nativeDraft={saved.nativeDraft}
          externalFacts={saved.externalFacts}
          reset={resetView}
          viewPreferences={viewPreferences}
          setViewPreferences={setViewPreferences}
          compactTeachers={compactTeachers}
          setCompactTeachers={setCompactTeachers}
        />
      ) : (
        <UploadScreen
          phase={phase}
          generatedFileMissing={saved.generatedFileMissing}
          onUpload={uploadFiles}
          onReset={saved.retry ?? resetView}
        />
      )}
    </div>
  )
}
