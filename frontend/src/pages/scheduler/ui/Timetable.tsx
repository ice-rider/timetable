import { Fragment, useMemo, useState } from 'react'
import { lessonAudience, type Schedule } from '@/entities/schedule'
import type { useScheduleFilters } from '../model/useScheduleFilters.ts'
import { SubgroupView } from '@/shared/ui/subgroup-view'
import { matchesSubgroupMode, type SubgroupMode } from '@/shared/ui/subgroup-view/model.ts'
import { alternatingCards } from '@/shared/ui/lesson-card/alternating'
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
  onMove?: (lesson: Schedule['lessons'][number]) => void
}

export function Timetable({
  schedule,
  onMove,
  filters: { kind, name, week, changeKind, setName, setWeek },
}: Props) {
  const [weekNumber, setWeekNumber] = useState(0)
  const actualWeek = schedule.teaching_weeks?.includes(weekNumber) ? weekNumber : 0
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
      return [
        ...new Set(
          schedule.lessons.flatMap((lesson) =>
            lesson.teacher_names?.length ? lesson.teacher_names : [lesson.teacher],
          ),
        ),
      ].sort()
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
      if (!lesson.placed) continue
      if (schedule.teaching_weeks) {
        if (actualWeek && !lesson.weeks?.includes(actualWeek)) continue
      } else if (lesson.parity !== 'every' && lesson.parity !== week) continue
      if (group && !matchesSubgroupMode(lessonAudience(lesson), group, subgroupMode)) continue
      if (
        selected &&
        kind === 'teacher' &&
        !(lesson.teacher_names?.length ? lesson.teacher_names : [lesson.teacher]).includes(selected)
      )
        continue
      if (selected && kind === 'room' && lesson.room !== selected) continue
      if (!lesson.period) continue
      for (let period = lesson.period; period < lesson.period + (lesson.duration ?? 1); period++) {
        const slot = `${lesson.day}:${period}`
        const current = slots.get(slot)
        if (current) current.push(lesson)
        else slots.set(slot, [lesson])
      }
    }
    return slots
  }, [
    group,
    kind,
    selected,
    schedule.lessons,
    schedule.teaching_weeks,
    subgroupMode,
    week,
    actualWeek,
  ])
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
        {schedule.teaching_weeks ? (
          <select
            aria-label="Учебная неделя"
            value={actualWeek}
            onChange={(event) => setWeekNumber(Number(event.target.value))}
          >
            <option value={0}>Двухнедельный вид</option>
            {schedule.teaching_weeks.map((n) => (
              <option key={n} value={n}>
                Неделя {n}
              </option>
            ))}
          </select>
        ) : (
          <div className="week-tabs" role="group" aria-label="Неделя">
            <button className={week === 'odd' ? 'selected' : ''} onClick={() => setWeek('odd')}>
              Над чертой
            </button>
            <button className={week === 'even' ? 'selected' : ''} onClick={() => setWeek('even')}>
              Под чертой
            </button>
          </div>
        )}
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
                      {lessonsBySlot
                        .get(day + ':' + period)
                        ?.some((lesson) => lesson.period! < period) && (
                        <span className="slot-lesson-meta">Продолжение блока</span>
                      )}
                      {alternatingCards(
                        (lessonsBySlot.get(day + ':' + period) ?? []).filter(
                          (lesson) => lesson.period === period,
                        ),
                      ).map((rows) => (
                        <Fragment key={rows[0]!.id}>
                          <LessonCard
                            lesson={rows[0]!}
                            rows={rows}
                            actualWeek={actualWeek !== 0}
                            group={group}
                            emphasizeSubgroups={subgroupMode === 'emphasis'}
                          />
                          {onMove && !rows[0]!.pinned && (
                            <button
                              className="quiet-button"
                              type="button"
                              onClick={() => onMove(rows[0]!)}
                              aria-label={`Перенести: ${rows[0]!.discipline}`}
                            >
                              Перенести
                            </button>
                          )}
                        </Fragment>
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
