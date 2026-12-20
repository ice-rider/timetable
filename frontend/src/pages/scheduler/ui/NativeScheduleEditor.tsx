import { useState } from 'react'
import type { Schedule } from '@/entities/schedule'
import type { useScheduleFilters } from '../model/useScheduleFilters.ts'
import { MoveLesson } from './MoveLesson.tsx'
import { Timetable, type MoveDestination } from './Timetable.tsx'

export function NativeScheduleEditor({
  schedule,
  filters,
  canEdit,
  draftEnabled,
  scenarioID,
  layerRevision,
  onSaved,
}: {
  schedule: Schedule
  filters: ReturnType<typeof useScheduleFilters>
  canEdit: boolean
  draftEnabled?: boolean
  scenarioID?: number
  layerRevision?: number
  onSaved: (id?: number) => Promise<unknown>
}) {
  const [move, setMove] = useState<{
    lesson: Schedule['lessons'][number]
    target?: MoveDestination
  }>()
  const editable =
    canEdit && schedule.teaching_weeks && !schedule.archived && (!scenarioID || draftEnabled)
  return (
    <>
      {editable && move && (
        <MoveLesson
          key={`${move.lesson.id}/${move.target?.day ?? ''}/${move.target?.period ?? ''}`}
          schedule={schedule}
          lesson={move.lesson}
          onSaved={onSaved}
          draftEnabled={Boolean(scenarioID && draftEnabled)}
          scenarioID={scenarioID}
          layerRevision={layerRevision}
          initialTarget={move.target}
          onClose={() => setMove(undefined)}
        />
      )}
      <Timetable
        schedule={schedule}
        filters={filters}
        moveLessonID={move?.lesson.id}
        onMove={editable ? (lesson, target) => setMove({ lesson, target }) : undefined}
      />
    </>
  )
}
