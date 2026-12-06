import { useState } from 'react'
import type { User } from '@/entities/session'
import { DatasetEditor } from '@/widgets/dataset-editor'
import { useGeneration, type GenerationSettings } from '../model/useGeneration.ts'
import { useSavedSchedule } from '../model/useSavedSchedule.ts'
import { useScheduleFilters } from '../model/useScheduleFilters.ts'
import { useWorkspaceDataset } from '../model/useWorkspaceDataset.ts'
import { DatasetSummaryPanel } from './DatasetSummaryPanel.tsx'
import { GenerationForm } from './GenerationForm.tsx'
import { GenerationProgress } from './GenerationProgress.tsx'
import { SavedSchedule } from './SavedSchedule.tsx'
import { SchedulePreview } from './SchedulePreview.tsx'
import { WorkspaceHeader } from './WorkspaceHeader.tsx'

export function Workspace({ user, onLogout }: { user: User; onLogout: () => void }) {
  const [selectedScheduleID, setSelectedScheduleID] = useState<number | null>(null)
  const [notice, setNotice] = useState('')
  const generation = useGeneration(() => setSelectedScheduleID(null))
  const { job, busy } = generation
  const currentJob = job.data
  const saved = useSavedSchedule(currentJob, selectedScheduleID)
  const filters = useScheduleFilters(saved.schedule.data)
  const { dataset, demoStatus, loadDemo, onImported } = useWorkspaceDataset((message) => {
    generation.resetJob()
    setSelectedScheduleID(null)
    setNotice(message)
  })

  function start(settings: GenerationSettings) {
    generation.start.mutate(settings, { onSuccess: () => setNotice('') })
  }

  return (
    <div className="workspace">
      <WorkspaceHeader user={user} onLogout={onLogout} />
      <section className="generation-layout">
        <GenerationForm
          busy={busy}
          starting={generation.start.isPending}
          startError={generation.start.error?.message}
          continueError={generation.proceed.error?.message}
          lessonCount={dataset.data?.lessons}
          canLoadDemo={Boolean(demoStatus.data?.enabled)}
          notice={notice}
          onStart={start}
        />
        <DatasetSummaryPanel
          dataset={dataset}
          demoStatus={demoStatus}
          loadDemo={loadDemo}
          busy={busy}
        />
      </section>

      {job.isError && (
        <p className="error">Не удалось восстановить задачу генерации: {job.error.message}</p>
      )}
      {currentJob && (
        <GenerationProgress
          currentJob={currentJob}
          busy={busy}
          updatedAt={job.dataUpdatedAt}
          stopPending={generation.stop.isPending}
          continuePending={generation.proceed.isPending}
          stopError={generation.stop.error?.message}
          onStop={generation.stopAndSave}
        />
      )}
      {busy && currentJob?.preview && (
        <SchedulePreview preview={currentJob.preview} filters={filters} />
      )}
      <div id="dataset-editor">
        <DatasetEditor onImported={onImported} />
      </div>
      <SavedSchedule {...saved} filters={filters} onSelect={setSelectedScheduleID} />
    </div>
  )
}
