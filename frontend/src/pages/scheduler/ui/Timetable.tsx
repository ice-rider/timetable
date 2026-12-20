import { useMemo, useState, useSyncExternalStore } from 'react'
import { lessonAudience, type Schedule } from '@/entities/schedule'
import type { useScheduleFilters } from '../model/useScheduleFilters.ts'
import { SubgroupView } from '@/shared/ui/subgroup-view'
import { matchesSubgroupMode, type SubgroupMode } from '@/shared/ui/subgroup-view/model.ts'
import { alternatingCards } from '@/shared/ui/lesson-card/alternating'
import { LessonCard } from './LessonCard.tsx'

const narrowScreen = 'screen and (max-width: 640px)'
const media = () => window.matchMedia?.(narrowScreen)
function subscribeToNarrowScreen(changed: () => void) {
  const query = media()
  query?.addEventListener('change', changed)
  return () => query?.removeEventListener('change', changed)
}
const isNarrowScreen = () => Boolean(media()?.matches)
const isServerNarrow = () => false

// The grid is a timetable for a resource, not a dump of every department.
// Small plans still retain the unfiltered overview.
const unfilteredLimit = 240
const RESOURCE_PROMPT = {
  group: 'Выберите группу',
  teacher: 'Выберите преподавателя',
  room: 'Выберите аудиторию',
} as const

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

export interface MoveDestination {
  day: string
  period: number
}

type Props = {
  schedule: TimetableData
  filters: ReturnType<typeof useScheduleFilters>
  onMove?: (lesson: Schedule['lessons'][number], destination?: MoveDestination) => void
  moveLessonID?: number
}

export function Timetable({
  schedule,
  onMove,
  moveLessonID,
  filters: { kind, name, week, changeKind, setName, setWeek },
}: Props) {
  const [weekNumber, setWeekNumber] = useState(0)
  const [mobileDay, setMobileDay] = useState('MO')
  const [dragging, setDragging] = useState<number>()
  const [over, setOver] = useState<string>()
  const actualWeek = schedule.teaching_weeks?.includes(weekNumber) ? weekNumber : 0
  const isMobile = useSyncExternalStore(subscribeToNarrowScreen, isNarrowScreen, isServerNarrow)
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
  const awaitingResource = schedule.lessons.length > unfilteredLimit && !selected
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
    if (awaitingResource) return slots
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
    awaitingResource,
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

  const selection = schedule.lessons.find((lesson) => lesson.id === moveLessonID)
  const activeMobileDay = days.includes(mobileDay) ? mobileDay : days[0]
  const pinned = useMemo(
    () => new Set(schedule.lessons.filter((lesson) => lesson.pinned).map((lesson) => lesson.id)),
    [schedule.lessons],
  )
  const movable = (lesson: Schedule['lessons'][number]) =>
    !lesson.pinned &&
    (lesson.alternating_with === undefined || !pinned.has(lesson.alternating_with))
  const source = schedule.lessons.find((lesson) => lesson.id === dragging)
  const targetFits = (lesson: Schedule['lessons'][number] | undefined, period: number) =>
    Boolean(
      lesson && movable(lesson) && period + (lesson.duration ?? 1) - 1 <= schedule.periods_per_day,
    )

  const renderSlot = (day: string, period: number) => {
    const lessons = lessonsBySlot.get(day + ':' + period) ?? []
    return (
      <>
        {alternatingCards(lessons.filter((lesson) => (lesson.period ?? period) < period)).map(
          (rows) => {
            const lesson = rows[0]!
            const start = lesson.period!
            const range = `${start}–${start + (lesson.duration ?? 1) - 1}`
            return (
              <span
                key={lesson.id}
                className="native-occupied-band"
                role="img"
                aria-label={`${lesson.discipline} · пары ${range}`}
              >
                <span aria-hidden="true">{range}</span>
              </span>
            )
          },
        )}
        {alternatingCards(lessons.filter((lesson) => lesson.period === period)).map((rows) => {
          const lesson = rows[0]!
          const edit = Boolean(onMove && rows.every(movable))
          return (
            <div
              className={`native-schedule-card${rows.some((row) => row.id === moveLessonID) ? ' is-move-source' : ''}`}
              key={lesson.id}
              draggable={edit}
              onDragStart={(event) => {
                if (!edit) return
                event.dataTransfer.effectAllowed = 'move'
                event.dataTransfer.setData('text/plain', String(lesson.id))
                setDragging(lesson.id)
              }}
              onDragEnd={() => {
                setDragging(undefined)
                setOver(undefined)
              }}
            >
              <LessonCard
                lesson={lesson}
                rows={rows}
                actualWeek={actualWeek !== 0}
                group={group}
                emphasizeSubgroups={subgroupMode === 'emphasis'}
              />
              {edit && (
                <button
                  className="quiet-button native-move-start"
                  type="button"
                  aria-pressed={rows.some((row) => row.id === moveLessonID)}
                  onClick={() => onMove?.(lesson)}
                  aria-label={`Перенести: ${lesson.discipline}`}
                >
                  Перенести
                </button>
              )}
            </div>
          )
        })}
        {selection && onMove && targetFits(selection, period) && (
          <button
            className="native-drop-target quiet-button"
            type="button"
            onClick={() => onMove(selection, { day, period })}
            aria-label={`Выбрать место: ${DAY_LABELS[day]}, пара ${period}`}
          >
            Выбрать
          </button>
        )}
      </>
    )
  }
  const dropProps = (day: string, period: number) => ({
    onDragOver: (event: React.DragEvent) => {
      if (!onMove || !targetFits(source, period)) return
      event.preventDefault()
      event.dataTransfer.dropEffect = 'move'
      setOver(`${day}:${period}`)
    },
    onDragLeave: () => setOver((key) => (key === `${day}:${period}` ? undefined : key)),
    onDrop: (event: React.DragEvent) => {
      if (!source || !onMove || !targetFits(source, period)) return
      event.preventDefault()
      setDragging(undefined)
      setOver(undefined)
      onMove(source, { day, period })
    },
  })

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
            <option value="">
              {schedule.lessons.length > unfilteredLimit ? RESOURCE_PROMPT[kind] : 'Все'}
            </option>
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
      {onMove && !awaitingResource && (
        <p className="native-move-help muted">
          {selection
            ? `Выберите место для «${selection.discipline}» в сетке или форме.`
            : 'Перетащите занятие или нажмите «Перенести». Изменения не сохраняются без подтверждения.'}
        </p>
      )}
      {awaitingResource ? (
        <div className="native-filter-notice" role="status">
          <strong>{RESOURCE_PROMPT[kind]}, чтобы открыть сетку</strong>
          <p className="muted">
            В больших расписаниях сетка показывает одну группу, преподавателя или аудиторию за раз.
            Диагностика и итоговые числа относятся ко всему варианту.
          </p>
        </div>
      ) : !isMobile ? (
        <div className="timetable-scroll native-timetable-desktop">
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
                      <td
                        key={day}
                        data-schedule-slot={`${day}:${period}`}
                        className={over === `${day}:${period}` ? 'is-drop-target' : undefined}
                        {...dropProps(day, period)}
                      >
                        {renderSlot(day, period)}
                      </td>
                    ))}
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      ) : (
        <div className="native-timetable-mobile">
          <div className="native-day-tabs" role="group" aria-label="День недели">
            {days.map((day) => (
              <button
                key={day}
                type="button"
                className="quiet-button"
                aria-pressed={day === activeMobileDay}
                aria-label={DAY_LABELS[day]}
                onClick={() => setMobileDay(day)}
              >
                {DAY_LABELS[day]?.slice(0, 2)}
              </button>
            ))}
          </div>
          {activeMobileDay && (
            <section aria-label={DAY_LABELS[activeMobileDay]}>
              {periods.map((period) => {
                const time = periodTimes.get(period)
                const cell = lessonsBySlot.get(`${activeMobileDay}:${period}`) ?? []
                if (!cell.length && !selection && !source) return null
                return (
                  <div
                    className={`native-mobile-slot${over === `${activeMobileDay}:${period}` ? ' is-drop-target' : ''}`}
                    key={period}
                    {...dropProps(activeMobileDay, period)}
                  >
                    <div className="native-slot-axis">
                      <strong>{period}</strong>
                      {time && (
                        <span>
                          {time.starts_at}–{time.ends_at}
                        </span>
                      )}
                    </div>
                    <div>{renderSlot(activeMobileDay, period)}</div>
                  </div>
                )
              })}
              {!selection &&
                !source &&
                periods.every((period) => !lessonsBySlot.has(`${activeMobileDay}:${period}`)) && (
                  <p className="muted">На этот день занятий нет.</p>
                )}
            </section>
          )}
        </div>
      )}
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
