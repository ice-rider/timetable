import type { Dispatch, SetStateAction } from 'react'
import type { MergedModel } from '../model/types.ts'
import type { TimetableView } from '../model/useTimetableView.ts'
import type { ScheduleViewPreferences } from '../model/viewPreferences.ts'
import { DensityToggle } from './DensityToggle.tsx'
import { GroupPicker } from './GroupPicker.tsx'
import { OrientationToggle } from './OrientationToggle.tsx'
import { ParityTabs } from './ParityTabs.tsx'
import { RoomPicker } from './RoomPicker.tsx'
import { TeacherPicker } from './TeacherPicker.tsx'
import { TeacherSelect } from './TeacherSelect.tsx'

interface Props {
  model: MergedModel
  view: TimetableView
  viewPreferences: ScheduleViewPreferences
  setViewPreferences: Dispatch<SetStateAction<ScheduleViewPreferences>>
  teachingWeeks?: number[]
  actualWeek?: number
  setActualWeek?: (week: number) => void
  compactTeachers: boolean
  setCompactTeachers: (checked: boolean) => void
}

export function TimetableToolbar({
  model,
  view,
  viewPreferences,
  setViewPreferences,
  compactTeachers,
  teachingWeeks,
  actualWeek,
  setActualWeek,
  setCompactTeachers,
}: Props) {
  const {
    screen,
    teacher,
    selectTeacher,
    group,
    setGroup,
    selectedTeachers,
    setSelectedTeachers,
    selectedRooms,
    setSelectedRooms,
    tab,
    setTab,
    highlightCommonFree,
    setHighlightCommonFree,
    setCommonFreeOpen,
  } = view

  return (
    <div className="app-toolbar no-print mb-3 flex flex-wrap items-center gap-3">
      {screen === 'single-teacher' && (
        <TeacherSelect teachers={model.teachers} value={teacher} onChange={selectTeacher} />
      )}

      {screen !== 'violations' && (
        <>
          {screen !== 'compare' && (
            <OrientationToggle
              value={viewPreferences.orientation}
              onChange={(orientation) =>
                setViewPreferences((current) => ({ ...current, orientation }))
              }
            />
          )}
          <DensityToggle
            value={viewPreferences.density}
            onChange={(density) => setViewPreferences((current) => ({ ...current, density }))}
          />
        </>
      )}

      {screen === 'single-group' && (
        <GroupPicker groups={model.groups} value={group} onChange={setGroup} />
      )}

      {screen === 'multi-teacher' && (
        <>
          <TeacherPicker
            teachers={model.teachers}
            selected={selectedTeachers}
            onChange={setSelectedTeachers}
          />
          <label className="app-checkbox flex items-center gap-1 text-sm">
            <input
              type="checkbox"
              checked={compactTeachers}
              onChange={(event) => setCompactTeachers(event.target.checked)}
            />
            Компактно
          </label>
          <CommonFreeControls
            highlighted={highlightCommonFree}
            onHighlight={setHighlightCommonFree}
            disabled={selectedTeachers.length === 0}
            onShow={() => setCommonFreeOpen(true)}
          />
        </>
      )}

      {screen === 'room' && (
        <>
          <RoomPicker rooms={model.rooms} selected={selectedRooms} onChange={setSelectedRooms} />
          <CommonFreeControls
            highlighted={highlightCommonFree}
            onHighlight={setHighlightCommonFree}
            disabled={selectedRooms.length === 0}
            onShow={() => setCommonFreeOpen(true)}
          />
        </>
      )}

      {screen !== 'violations' && Boolean(teachingWeeks?.length) && (
        <select
          className="app-input"
          aria-label="Учебная неделя"
          value={actualWeek}
          onChange={(event) => setActualWeek?.(Number(event.target.value))}
        >
          <option value={0}>Двухнедельный вид</option>
          {teachingWeeks?.map((n) => (
            <option key={n} value={n}>
              Неделя {n}
            </option>
          ))}
        </select>
      )}
      {screen !== 'violations' && !actualWeek && <ParityTabs value={tab} onChange={setTab} />}
    </div>
  )
}

interface CommonFreeControlsProps {
  highlighted: boolean
  onHighlight: (value: boolean) => void
  disabled: boolean
  onShow: () => void
}

function CommonFreeControls({
  highlighted,
  onHighlight,
  disabled,
  onShow,
}: CommonFreeControlsProps) {
  return (
    <>
      <label className="app-checkbox flex items-center gap-1 text-sm">
        <input
          type="checkbox"
          checked={highlighted}
          onChange={(event) => onHighlight(event.target.checked)}
        />
        Общие окна
      </label>
      <button
        type="button"
        onClick={onShow}
        disabled={disabled}
        className="app-button rounded border border-slate-300 px-3 py-1 text-sm hover:bg-slate-100 disabled:opacity-50"
      >
        Показать только результаты
      </button>
    </>
  )
}
