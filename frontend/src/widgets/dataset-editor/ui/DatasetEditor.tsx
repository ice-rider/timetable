import { useEffect, useMemo, useRef } from 'react'
import { summarizeHours, type DatasetImportCounts } from '@/entities/dataset'
import { SECTIONS } from '../model/sections.ts'
import { useDatasetEditor } from '../model/useDatasetEditor.ts'
import { BuildingForm } from './forms/BuildingForm.tsx'
import { CurriculumForm } from './forms/CurriculumForm.tsx'
import { DisciplineForm } from './forms/DisciplineForm.tsx'
import { GroupForm } from './forms/GroupForm.tsx'
import { RoomForm } from './forms/RoomForm.tsx'
import { TeacherForm } from './forms/TeacherForm.tsx'
import { CurriculumList } from './CurriculumList.tsx'
import { DatasetEditorFooter } from './DatasetEditorFooter.tsx'
import { DatasetEditorHeader } from './DatasetEditorHeader.tsx'
import { DatasetSteps } from './DatasetSteps.tsx'
import { DatasetSummaryCards } from './DatasetSummaryCards.tsx'
import { DatasetSummaryPanel } from './DatasetSummaryPanel.tsx'

export function DatasetEditor({
  onImported,
  queuedFile,
}: {
  onImported: (counts: DatasetImportCounts) => void
  queuedFile?: File
}) {
  const editor = useDatasetEditor(onImported)
  const lastLoaded = useRef<File>(undefined)
  const loadFile = editor.loadFile
  useEffect(() => {
    if (!queuedFile || queuedFile === lastLoaded.current) return
    lastLoaded.current = queuedFile
    void loadFile(queuedFile)
  }, [queuedFile, loadFile])
  const { dataset, section } = editor
  const selectedSection = SECTIONS.find((entry) => entry.id === section)
  const totals = useMemo(
    () => summarizeHours(dataset.curriculum_items, dataset.semester_weeks),
    [dataset.curriculum_items, dataset.semester_weeks],
  )

  return (
    <section className="dataset-editor panel" aria-labelledby="dataset-editor-title">
      <DatasetEditorHeader loadFile={editor.loadFile} downloadFile={editor.downloadFile} />
      <label className="dataset-period-field">
        Учебный период (необязательно)
        <input
          type="text"
          maxLength={120}
          value={editor.academicPeriod}
          onChange={(event) => editor.setAcademicPeriod(event.target.value)}
          placeholder="Например, 2026/27 · осень"
        />
      </label>
      <DatasetSummaryCards dataset={dataset} enteredHours={totals.enteredHours} />

      <div className="dataset-builder">
        <DatasetSteps dataset={dataset} section={section} setSection={editor.setSection} />

        <div className="dataset-work-area">
          <div className="dataset-form-area">
            <div className="section-title">
              <div>
                <span className="eyebrow">ШАГ {selectedSection?.icon}</span>
                <h3>{selectedSection?.label}</h3>
              </div>
              <span className="data-status">Изменения локально в редакторе</span>
            </div>
            {section === 'groups' && <GroupForm {...editor.groupForm} />}
            {section === 'teachers' && <TeacherForm {...editor.teacherForm} />}
            {section === 'disciplines' && <DisciplineForm {...editor.disciplineForm} />}
            {section === 'rooms' && (
              <div className="dataset-room-forms">
                <BuildingForm {...editor.buildingForm} />
                <RoomForm
                  {...editor.roomForm}
                  buildings={dataset.buildings}
                  roomTypes={dataset.room_types}
                />
              </div>
            )}
            {section === 'load' && (
              <CurriculumForm
                {...editor.curriculumForm}
                dataset={dataset}
                onSemesterWeeksChange={editor.setSemesterWeeks}
              />
            )}
          </div>
          <DatasetSummaryPanel dataset={dataset} totals={totals} />
        </div>

        {section === 'load' && dataset.curriculum_items.length > 0 && (
          <CurriculumList
            key={editor.sourceRevision}
            dataset={dataset}
            onRemove={editor.removeCurriculumItem}
          />
        )}
        {editor.error && (
          <p className="error dataset-error" role="alert">
            {editor.error}
          </p>
        )}
        <DatasetEditorFooter
          dataset={dataset}
          busy={editor.busy}
          applyDataset={editor.applyDataset}
        />
      </div>
    </section>
  )
}
