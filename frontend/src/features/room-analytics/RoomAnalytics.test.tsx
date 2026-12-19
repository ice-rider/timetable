import { fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { RoomAnalytics as AnalyticsData } from '@/entities/review-report'
import { RoomAnalytics } from './RoomAnalytics'

const analytics: AnalyticsData = {
  rooms: [
    {
      building: '1',
      department: 'unknown',
      room: '101',
      week: '1',
      occupied_periods: 2,
      available_periods: null,
      shared: false,
      physical_room_candidate: true,
    },
    {
      building: '2',
      department: 'Math',
      room: '201',
      week: '1',
      occupied_periods: 3,
      available_periods: 7,
      shared: false,
      physical_room_candidate: true,
    },
  ],
  week_basis: 'teaching_weeks',
  equipment_shortages: [],
  other_department_use: [],
  availability_complete: false,
  equipment_data_available: false,
  department_data_available: false,
  limitations: ['Доступность части фонда неизвестна.'],
}

describe('RoomAnalytics', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('filters rows, preserves unknown partial availability, and exports the filtered set', async () => {
    const createObjectURL = vi.fn((_blob: Blob) => 'blob:rooms')
    vi.stubGlobal('URL', { ...URL, createObjectURL, revokeObjectURL: vi.fn() })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      expect(this.download).toBe('room-analytics.csv')
    })
    const { container } = render(<RoomAnalytics analytics={analytics} />)

    expect(
      [...container.querySelectorAll('p')].some((paragraph) =>
        paragraph.textContent?.includes('Доступно: неизвестно'),
      ),
    ).toBe(true)
    expect(screen.getByText('Доступность части фонда неизвестна.')).toBeInTheDocument()
    const building = screen.getByLabelText('Корпус')
    fireEvent.change(building, { target: { value: '2' } })
    expect(within(screen.getByRole('table')).getByText('201')).toBeInTheDocument()
    expect(within(screen.getByRole('table')).queryByText('101')).not.toBeInTheDocument()
    expect(
      [...container.querySelectorAll('p')].some(
        (paragraph) =>
          paragraph.textContent?.includes('Занято:') &&
          paragraph.textContent.includes('3') &&
          paragraph.textContent.includes('Доступно:') &&
          paragraph.textContent.includes('7'),
      ),
    ).toBe(true)

    fireEvent.click(screen.getByRole('button', { name: 'Экспорт CSV' }))
    expect(createObjectURL).toHaveBeenCalledOnce()
    const csv = await createObjectURL.mock.calls[0]![0].text()
    expect(csv).toContain('201')
    expect(csv).not.toContain('101')
    expect(click).toHaveBeenCalledOnce()
  })
})
