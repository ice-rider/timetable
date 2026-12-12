import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import type { Schedule } from '@/entities/schedule'
import { useScheduleFilters } from '../model/useScheduleFilters'
import { Timetable } from './Timetable'

it('renders a linked lab once and shows only the attending subgroup in a teaching week', () => {
  const lesson: Schedule['lessons'][number] = {
    id: 1,
    placed: true,
    day: 'MO',
    period: 1,
    parity: 'odd',
    duration: 2,
    weeks: [1, 5, 9, 13],
    alternating_with: 2,
    discipline: 'Тестовая лабораторная',
    kind: 'lab',
    teacher: 'Преподаватель',
    audience: ['Группа'],
    audience_members: [{ group: 'Группа', division: 'lab', part: 1 }],
    room: 'Лаборатория',
  }
  const timetable = {
    name: 'Тестовое расписание',
    days: 1,
    periods_per_day: 2,
    lessons: [
      lesson,
      {
        ...lesson,
        id: 2,
        parity: 'even' as const,
        weeks: [2, 6, 10, 14],
        alternating_with: 1,
        audience_members: [{ group: 'Группа', division: 'lab', part: 2 }],
      },
    ],
    teaching_weeks: [1, 2, 3, 5, 6, 9, 10, 13, 14],
    placed: 2,
    hard_violations: 0,
    soft_penalty: 0,
  }
  function ScheduleView() {
    return <Timetable schedule={timetable} filters={useScheduleFilters()} />
  }
  render(<ScheduleView />)
  expect(screen.getAllByText('Тестовая лабораторная')).toHaveLength(1)
  expect(screen.getByText('Подгруппы чередуются')).toBeVisible()
  expect(screen.getByText(/Недели 1, 5, 9, 13/)).toBeVisible()
  expect(screen.getByText(/Недели 2, 6, 10, 14/)).toBeVisible()
  fireEvent.change(screen.getByLabelText('Учебная неделя'), { target: { value: '2' } })
  expect(screen.queryByText('Подгруппы чередуются')).toBeNull()
  expect(screen.queryByText(/п\/г 1/i)).toBeNull()
  expect(screen.getByText(/п\/г 2/i)).toBeVisible()
  fireEvent.change(screen.getByLabelText('Учебная неделя'), { target: { value: '3' } })
  expect(screen.queryByText('Тестовая лабораторная')).toBeNull()
})
