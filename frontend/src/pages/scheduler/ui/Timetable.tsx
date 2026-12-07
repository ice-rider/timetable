import { useMemo, useState } from 'react'
import { lessonAudience, type Schedule } from '@/entities/schedule'
import type { useScheduleFilters } from '../model/useScheduleFilters.ts'
import { SubgroupView } from '@/shared/ui/subgroup-view'
import { matchesSubgroupMode, type SubgroupMode } from '@/shared/ui/subgroup-view/model.ts'
import { LessonCard } from './LessonCard.tsx'

const DAYS = ['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU']
const DAY_LABELS: Record<string, string> = {
  MO: 'Понедельник',
  TU: 'Вторник',
  WE: 'Среда',
  TH: 'Четверг',
  FR: 'Пятница',
  SA: 'Суббота',
  SU: 'Воскресенье',
}

type TimetableData = Omit<Schedule, 'id' | 'created_at' | 'periods'> & {
  created_at?: string
  periods?: Schedule['periods']
}

type Props = {
  schedule: TimetableData
  filters: ReturnType<typeof useScheduleFilters>
}

export function Timetable({
  schedule,
  filters: { kind, name, week, changeKind, setName, setWeek },
}: Props) {
  const days = DAYS.slice(0, schedule.days)
  const options = useMemo(() => {
    if (kind === 'group') {
      return [
        ...new Set(
          schedule.lessons.flatMap((lesson) => lessonAudience(lesson).map(({ group }) => group)),
        ),
      ].sort()
    }
    if (kind === 'teacher') {
      return [...new Set(schedule.lessons.map((lesson) => lesson.teacher))].sort()
    }
    return [
      ...new Set(schedule.lessons.flatMap((lesson) => (lesson.room ? [lesson.room] : []))),
    ].sort()
  }, [kind, schedule.lessons])
  const selected = options.includes(name) ? name : ''
  const group = kind === 'group' ? selected : ''
  const [subgroups, setSubgroups] = useState<{ group: string; mode: SubgroupMode }>()
  const hasSubgroups = useMemo(
    () =>
      Boolean(group) &&
      schedule.lessons.some((lesson) =>
        lessonAudience(lesson).some(
          (member) => member.group === group && (member.part === 1 || member.part === 2),
        ),
      ),
    [group, schedule.lessons],
  )
  const subgroupMode = hasSubgroups && subgroups?.group === group ? subgroups.mode : 'standard'
  const lessonsBySlot = useMemo(() => {
    const slots = new Map<string, Schedule['lessons']>()
    for (const lesson of schedule.lessons) {
      if (!lesson.placed || (lesson.parity !== 'every' && lesson.parity !== week)) continue
      if (group && !matchesSubgroupMode(lessonAudience(lesson), group, subgroupMode)) continue
      if (selected && kind === 'teacher' && lesson.teacher !== selected) continue
      if (selected && kind === 'room' && lesson.room !== selected) continue
      const slot = String(lesson.day) + ':' + String(lesson.period)
      const current = slots.get(slot)
      if (current) current.push(lesson)
      else slots.set(slot, [lesson])
    }
    return slots
  }, [group, kind, selected, schedule.lessons, subgroupMode, week])
  const periods = Array.from({ length: schedule.periods_per_day }, (_, index) => index + 1)
  const periodTimes = new Map((schedule.periods ?? []).map((period) => [period.number, period]))

  return (
    <div className="panel timetable-panel">
      <div className="timetable-toolbar">
        <div className="filter-control">
          <select
            aria-label="Тип фильтра"
            value={kind}
            onChange={(event) => changeKind(event.target.value as typeof kind)}
          >
            <option value="group">Группа</option>
            <option value="teacher">Преподаватель</option>
            <option value="room">Аудитория</option>
          </select>
          <select
            aria-label="Фильтр расписания"
            value={selected}
            onChange={(event) => setName(event.target.value)}
          >
            <option value="">Все</option>
            {options.map((option) => (
              <option key={option} value={option}>
                {option}
              </option>
            ))}
          </select>
        </div>
        <div className="week-tabs" role="group" aria-label="Неделя">
          <button className={week === 'odd' ? 'selected' : ''} onClick={() => setWeek('odd')}>
            Над чертой
          </button>
          <button className={week === 'even' ? 'selected' : ''} onClick={() => setWeek('even')}>
            Под чертой
          </button>
        </div>
        <div className="schedule-quality">
          <span className={schedule.hard_violations ? 'quality-bad' : 'quality-good'}>
            {schedule.hard_violations
              ? `${schedule.hard_violations} конфликтов`
              : 'Без жёстких конфликтов'}
          </span>
          <span>Штраф {Math.round(schedule.soft_penalty)}</span>
        </div>
      </div>
      {hasSubgroups && (
        <SubgroupView mode={subgroupMode} onChange={(mode) => setSubgroups({ group, mode })} />
      )}
      <div className="timetable-scroll">
        <table className="timetable-grid" style={{ minWidth: 94 + days.length * 132 }}>
          <colgroup>
            <col className="timetable-period-col" />
            {days.length > 0 && <col span={days.length} />}
          </colgroup>
          <thead>
            <tr>
              <th scope="col">Пара</th>
              {days.map((day) => (
                <th key={day} scope="col">
                  {DAY_LABELS[day]}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {periods.map((period) => {
              const time = periodTimes.get(period)
              return (
                <tr key={period}>
                  <th className="period-cell" scope="row">
                    <b>{period}</b>
                    <span>{time ? `${time.starts_at}–${time.ends_at}` : ''}</span>
                  </th>
                  {days.map((day) => (
                    <td key={day}>
                      {lessonsBySlot.get(day + ':' + period)?.map((lesson) => (
                        <LessonCard
                          key={lesson.id}
                          lesson={lesson}
                          group={group}
                          emphasizeSubgroups={subgroupMode === 'emphasis'}
                        />
                      ))}
                    </td>
                  ))}
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      <div className="timetable-footer">
        <span>
          {schedule.placed} размещено из {schedule.lessons.length} занятий
        </span>
        <span>
          {schedule.created_at
            ? `${schedule.name} · обновлено ${new Date(schedule.created_at).toLocaleString('ru-RU')}`
            : `${schedule.name} · черновик обновляется во время поиска`}
        </span>
      </div>
    </div>
  )
}
