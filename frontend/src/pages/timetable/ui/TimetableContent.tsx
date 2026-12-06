import { filterTeacherWeek } from '../model/filterTeacherWeek.ts'
import { groupWeek, roomsWeek, teacherWeek, teachersWeek } from '../model/schedule.ts'
import type { MergedModel } from '../model/types.ts'
import type { TimetableView } from '../model/useTimetableView.ts'
import type { ScheduleViewPreferences } from '../model/viewPreferences.ts'
import { ComparePanel } from './ComparePanel.tsx'
import { FilterChips } from './FilterChips.tsx'
import { MultiTeacherGrid } from './MultiTeacherGrid.tsx'
import { RoomGrid } from './RoomGrid.tsx'
import { ScheduleGrid } from './ScheduleGrid.tsx'
import { ViolationsPage } from './ViolationsPage.tsx'

interface Props {
  model: MergedModel
  view: TimetableView
  viewPreferences: ScheduleViewPreferences
  compactTeachers: boolean
}

export function TimetableContent({ model, view, viewPreferences, compactTeachers }: Props) {
  const {
    screen,
    tab,
    teacher,
    group,
    selectedTeachers,
    selectedRooms,
    filters,
    setFilters,
    selectedLessonIds,
    highlightCommonFree,
    openTeacher,
    openGroup,
    openRoom,
  } = view
  const dense = viewPreferences.density === 'compact'
  const layout = viewPreferences.orientation

  return (
    <>
      {screen === 'single-teacher' && (
        <div className="app-filters no-print mb-3">
          <FilterChips
            active={filters}
            onChange={setFilters}
            hasViolations={model.violatedLessons.size > 0}
          />
        </div>
      )}

      {screen === 'single-teacher' &&
        (teacher ? (
          <ScheduleGrid
            week={filterTeacherWeek(
              teacherWeek(model, teacher, tab),
              filters,
              model.violatedLessons,
              selectedLessonIds,
            )}
            violated={model.violatedLessons}
            variant="teacher"
            tab={tab}
            dense={dense}
            layout={layout}
            highlightedIds={selectedLessonIds ?? undefined}
          />
        ) : (
          <p className="text-slate-600">Выберите преподавателя.</p>
        ))}

      {screen === 'single-group' &&
        (group ? (
          <ScheduleGrid
            week={groupWeek(model, group, tab)}
            violated={model.violatedLessons}
            variant="group"
            tab={tab}
            dense={dense}
            layout={layout}
          />
        ) : (
          <p className="text-slate-600">Выберите группу.</p>
        ))}

      {screen === 'multi-teacher' &&
        (selectedTeachers.length > 0 ? (
          <MultiTeacherGrid
            week={teachersWeek(model, selectedTeachers, tab)}
            violated={model.violatedLessons}
            compact={compactTeachers}
            dense={dense}
            layout={layout}
            highlightCommonFree={highlightCommonFree}
            tab={tab}
          />
        ) : (
          <p className="text-slate-600">Выберите хотя бы одного преподавателя.</p>
        ))}

      {screen === 'room' &&
        (selectedRooms.length > 0 ? (
          <RoomGrid
            week={roomsWeek(model, selectedRooms, tab)}
            violated={model.violatedLessons}
            highlightCommonFree={highlightCommonFree}
            dense={dense}
            layout={layout}
            tab={tab}
          />
        ) : (
          <p className="text-slate-600">Выберите хотя бы один кабинет.</p>
        ))}

      {screen === 'compare' && (
        <ComparePanel model={model} tab={tab} dense={dense} layout={layout} />
      )}

      {screen === 'violations' && (
        <ViolationsPage
          model={model}
          onOpenTeacher={openTeacher}
          onOpenGroup={openGroup}
          onOpenRoom={openRoom}
        />
      )}
    </>
  )
}
