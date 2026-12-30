import { fireEvent, render, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { MissingDiagnostics } from '@/entities/schedule'
import { MissingHoursPanel } from './MissingHoursPanel.tsx'

const data: MissingDiagnostics = {
  total_hours: 14,
  layer: 'full_time_part_time',
  by_reason: [
    { reason_code: 'room_domain_empty', missing_hours: 8 },
    { reason_code: 'series_shortfall', missing_hours: 6 },
  ],
  items: [
    {
      scope: 'lesson',
      lesson_id: 19,
      item_id: 3,
      missing_hours: 8,
      discipline: 'Математический анализ',
      kind: 'lecture',
      teacher_names: ['Учебный преподаватель'],
      audience_members: [{ group: 'ГРУППА-1', division: 'Лаборатория', part: 2 }],
      reason_code: 'room_domain_empty',
      reason: 'Не хватает мест в аудиториях нужного типа.',
      source_status: 'unknown',
    },
    {
      scope: 'series',
      item_id: 4,
      missing_hours: 6,
      discipline: 'Алгебра',
      kind: 'practice',
      teacher_names: [],
      audience_members: [{ group: 'ГРУППА-1' }, { group: 'ГРУППА-2' }],
      reason_code: 'series_shortfall',
      reason: 'Серия короче обязательного объёма.',
      source_status: 'recorded',
      source_file: 'test.csv',
      source_row: 9,
    },
  ],
}

describe('MissingHoursPanel', () => {
  it('preserves the exact total when reasons and audience filters narrow the display', () => {
    render(<MissingHoursPanel breakdown={data} />)
    expect(screen.getByRole('heading', { name: 'Не удалось разместить 14 ак. ч.' })).toBeVisible()
    expect(screen.getByText(/V2 · очная и очно-заочная/)).toBeVisible()
    expect(screen.getByText('ГРУППА-1, подгруппа 2 (Лаборатория)')).toBeVisible()
    expect(screen.getByText('Исходный файл и строка не зафиксированы')).toBeVisible()
    expect(screen.getByText('test.csv, строка 9')).toBeVisible()
    fireEvent.change(screen.getByLabelText('Причина'), { target: { value: 'series_shortfall' } })
    expect(screen.getByText('Алгебра')).toBeVisible()
    expect(screen.queryByText('Математический анализ')).toBeNull()
    expect(
      within(screen.getByRole('region', { name: 'Диагностика расчёта' })).getByRole('heading'),
    ).toHaveTextContent('14 ак. ч.')
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'отсутствует' } })
    expect(screen.getByRole('status')).toHaveTextContent('ничего не найдено')
  })

  it('keeps real rule messages separate from duplicated shortage rows', () => {
    const { rerender } = render(
      <MissingHoursPanel
        breakdown={data}
        warnings={['Нет подтверждения', 'Нет подтверждения']}
        violations={[
          { rule: 'H7', message: 'Уже показанный недобор', lesson_ids: [] },
          { rule: 'H1', message: 'Отдельное ограничение', lesson_ids: [] },
        ]}
      />,
    )
    expect(screen.getByText('Другие предупреждения и ограничения (2)')).toBeInTheDocument()
    expect(screen.queryByText('Уже показанный недобор')).toBeNull()
    expect(screen.getByText('Отдельное ограничение')).toBeInTheDocument()
    rerender(
      <MissingHoursPanel violations={[{ rule: 'H7', message: 'Старый отчёт', lesson_ids: [] }]} />,
    )
    expect(screen.getByText('Старый отчёт')).toBeInTheDocument()
  })

  it('does not derive unsupported historical identities or turn unknown into zero', () => {
    const { rerender } = render(<MissingHoursPanel missingHours={6} />)
    expect(screen.getByText(/Детализация по занятиям и причинам.*недоступна/)).toBeVisible()
    rerender(<MissingHoursPanel calendarsConfirmed={false} />)
    expect(screen.getByRole('heading', { name: 'Проверка расписания' })).toBeVisible()
    expect(screen.queryByText('Недобора часов нет')).toBeNull()
  })
})

it('does not report external OFP reconciliation as a missing classroom', () => {
  render(
    <MissingHoursPanel
      breakdown={{
        total_hours: 8,
        by_reason: [{ reason_code: 'external_pe_reconciliation', missing_hours: 8 }],
        items: [{ ...data.items[0]!, reason_code: 'external_pe_reconciliation' }],
      }}
    />,
  )
  expect(screen.getAllByText(/Внешняя ОФП есть.*вторая пара не создаётся/).length).toBeGreaterThan(
    0,
  )
  expect(screen.queryByText('Не назначена аудитория')).not.toBeInTheDocument()
})
