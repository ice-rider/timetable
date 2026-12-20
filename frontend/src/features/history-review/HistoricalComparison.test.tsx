import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { HistoricalComparison } from './HistoricalComparison'
import type { HistoryMatch } from './api/history'

afterEach(() => vi.unstubAllGlobals())

it('does not request schedules until opened and never renders a zero percent for no comparable rows', async () => {
  const request = vi.fn(async (url: string) => {
    if (url === '/api/schedules') return Response.json([{ id: 8, name: 'Пилот' }])
    if (url === '/api/schedules/8') return Response.json({ dataset_version_id: 3, lessons: [] })
    throw new Error('unexpected request')
  })
  vi.stubGlobal('fetch', request)
  const match: HistoryMatch = {
    id: 1,
    historical_id: 'a',
    activity_id: '2',
    state: 'confirmed',
    confidence: 1,
    manual: true,
    dataset_version_id: 2,
    provenance: {},
    historical: { format: 'weekly_tandem', day: 'MO', period: 2 },
  }
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <HistoricalComparison matches={[match]} />
    </QueryClientProvider>,
  )
  expect(request).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: 'Сравнить время занятий' }))
  await screen.findByRole('option', { name: /Пилот/ })
  fireEvent.change(screen.getByRole('combobox'), { target: { value: '8' } })
  expect(await screen.findByText('Нет сопоставимых строк.')).toBeInTheDocument()
  expect(screen.getByText(/другая или неизвестная версия набора: 1/i)).toBeInTheDocument()
  expect(screen.queryByText(/0%/)).not.toBeInTheDocument()
  client.clear()
})
