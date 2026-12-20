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

it('shows all assigned teachers and filters lessons by each teacher', () => {
  const schedule: Schedule = {
    id: 9,
    name: 'Synthetic joint schedule',
    created_at: '2026-01-01T00:00:00Z',
    days: 1,
    periods_per_day: 2,
    periods: [],
    lessons: [
      {
        id: 1,
        placed: true,
        day: 'MO',
        period: 1,
        parity: 'every',
        discipline: 'Joint course',
        kind: 'lecture',
        teacher: 'Legacy Teacher',
        teacher_ids: [10, 11],
        teacher_names: ['Alpha Teacher', 'Beta Teacher'],
        teacher_mode: 'joint',
        audience: ['Group A'],
      },
      {
        id: 2,
        placed: true,
        day: 'MO',
        period: 2,
        parity: 'every',
        discipline: 'Reserved course',
        kind: 'seminar',
        teacher: 'Legacy Teacher',
        teacher_ids: [12, 13, 14],
        teacher_names: ['Gamma Teacher', 'Delta Teacher', 'Epsilon Teacher'],
        teacher_mode: 'reserved_all',
        audience: ['Group B'],
      },
    ],
    placed: 2,
    hard_violations: 0,
    soft_penalty: 0,
  }
  function ScheduleView() {
    return <Timetable schedule={schedule} filters={useScheduleFilters()} />
  }
  render(<ScheduleView />)

  expect(screen.getByText(/Alpha Teacher, Beta Teacher/)).toBeVisible()
  expect(screen.getByText('Совместное ведение')).toBeVisible()
  expect(screen.getByText(/Gamma Teacher, Delta Teacher \+1/)).toBeVisible()
  expect(screen.getByText('Зарезервированы все преподаватели')).toBeVisible()
  fireEvent.click(screen.getByText('Показать состав преподавателей'))
  expect(screen.getByText('Gamma Teacher, Delta Teacher, Epsilon Teacher')).toBeVisible()

  fireEvent.change(screen.getByLabelText('Тип фильтра'), { target: { value: 'teacher' } })
  fireEvent.change(screen.getByLabelText('Фильтр расписания'), {
    target: { value: 'Beta Teacher' },
  })
  expect(screen.getByText('Joint course')).toBeVisible()
  expect(screen.queryByText('Reserved course')).not.toBeInTheDocument()
})

it('labels shared, online, and external lesson locations without room names', () => {
  const schedule: Schedule = {
    id: 10,
    name: 'Synthetic locations',
    created_at: '2026-01-01T00:00:00Z',
    days: 1,
    periods_per_day: 3,
    periods: [],
    lessons: [
      {
        id: 1,
        placed: true,
        day: 'MO',
        period: 1,
        parity: 'every',
        discipline: 'Outdoor lesson',
        kind: 'practice',
        teacher: 'Synthetic Teacher',
        audience: ['Group A'],
        location_kind: 'shared_facility',
      },
      {
        id: 2,
        placed: true,
        day: 'MO',
        period: 2,
        parity: 'every',
        discipline: 'Remote lesson',
        kind: 'lecture',
        teacher: 'Synthetic Teacher',
        audience: ['Group A'],
        location_kind: 'online',
      },
      {
        id: 3,
        placed: true,
        day: 'MO',
        period: 3,
        parity: 'every',
        discipline: 'Off-campus lesson',
        kind: 'seminar',
        teacher: 'Synthetic Teacher',
        audience: ['Group A'],
        location_kind: 'external',
      },
    ],
    placed: 3,
    hard_violations: 0,
    soft_penalty: 0,
  }
  function ScheduleView() {
    return <Timetable schedule={schedule} filters={useScheduleFilters()} />
  }
  render(<ScheduleView />)

  expect(screen.getByText('Общая площадка')).toBeVisible()
  expect(screen.getByText('Онлайн')).toBeVisible()
  expect(screen.getByText('Внешнее место')).toBeVisible()
})

it('requires a resource filter before rendering a large plan but keeps counts and each resource', () => {
  const timetable = {
    name: 'Large workload',
    days: 1,
    periods_per_day: 2,
    lessons: Array.from({ length: 250 }, (_, index) => ({
      id: index + 1,
      placed: true,
      day: 'MO',
      period: 1,
      parity: 'every' as const,
      discipline: `Subject ${index}`,
      kind: 'lecture',
      teacher: `Teacher ${index}`,
      audience: [`Group ${index}`],
      room: `Room ${index}`,
    })),
    teaching_weeks: [1, 2],
    placed: 250,
    hard_violations: 0,
    soft_penalty: 3,
  }
  function Large() {
    return <Timetable schedule={timetable} filters={useScheduleFilters()} />
  }
  render(<Large />)
  expect(screen.queryByRole('table')).not.toBeInTheDocument()
  expect(screen.getByText(/одну группу, преподавателя или аудиторию/)).toBeVisible()
  expect(screen.getByText('250 размещено из 250 занятий')).toBeVisible()
  fireEvent.change(screen.getByLabelText('Фильтр расписания'), { target: { value: 'Group 248' } })
  expect(screen.getByRole('table')).toBeVisible()
  expect(screen.getByText('Subject 248')).toBeVisible()
  expect(screen.queryByText('Subject 249')).not.toBeInTheDocument()
  fireEvent.change(screen.getByLabelText('Тип фильтра'), { target: { value: 'teacher' } })
  expect(screen.queryByRole('table')).not.toBeInTheDocument()
  fireEvent.change(screen.getByLabelText('Фильтр расписания'), { target: { value: 'Teacher 249' } })
  expect(screen.getByText('Subject 249')).toBeVisible()
})
