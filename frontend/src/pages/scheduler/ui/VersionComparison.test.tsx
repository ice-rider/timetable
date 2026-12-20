import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import type { ScenarioVersion } from '@/entities/scenario'
import { VersionComparison } from './VersionComparison.tsx'

it('loads a comparison only after a selection and shows every change in bounded pages', async () => {
  const versions = [
    { id: 7, schedule_id: 11, scenario_id: 1, kind: 'layer', layer: 'full_time' },
    { id: 8, schedule_id: 12, scenario_id: 1, kind: 'layer', layer: 'full_time_part_time' },
  ] as ScenarioVersion[]
  const response = {
    dataset_compatible: true,
    calendar_compatible: true,
    teaching_weeks: [1, 2],
    days: 1,
    periods_per_day: 2,
    right_metrics: {
      violations: Array.from({ length: 53 }, (_, index) => ({
        rule: 'H7',
        message: `Синтетическое сообщение ${index + 1}`,
        lesson_ids: [],
      })),
    },
    changes: {
      added: 53,
      removed: 0,
      changed: 0,
      changes: Array.from({ length: 53 }, (_, index) => ({
        lesson_id: index + 100,
        kind: 'added',
        after: { placed: true, day: 0, period: 1, weeks: index === 52 ? [2] : [1] },
      })),
    },
  }
  const api = vi.fn(
    async () =>
      new Response(JSON.stringify(response), { headers: { 'Content-Type': 'application/json' } }),
  )
  vi.stubGlobal('fetch', api)
  try {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <VersionComparison scenarioID={1} versions={versions} />
      </QueryClientProvider>,
    )
    expect(api).not.toHaveBeenCalled()
    fireEvent.change(screen.getByLabelText('Слева'), { target: { value: '7' } })
    expect(api).not.toHaveBeenCalled()
    fireEvent.change(screen.getByLabelText('Справа'), { target: { value: '8' } })
    const pager = await screen.findByRole('navigation', { name: 'Страницы изменений' })
    expect(within(pager).getByRole('status')).toHaveTextContent('1–24 из 53')
    expect(screen.getAllByRole('row')).toHaveLength(25)
    expect(screen.queryByRole('region', { name: 'Синхронизированные сетки изменений' })).toBeNull()
    fireEvent.click(within(pager).getByRole('button', { name: 'Следующие' }))
    expect(within(pager).getByRole('status')).toHaveTextContent('25–48 из 53')
    fireEvent.click(within(pager).getByRole('button', { name: 'Следующие' }))
    expect(within(pager).getByRole('status')).toHaveTextContent('49–53 из 53')
    expect(screen.getAllByRole('row')).toHaveLength(6)
    fireEvent.change(screen.getByLabelText('Неделя источника'), { target: { value: '2' } })
    expect(within(pager).getByRole('status')).toHaveTextContent('1–1 из 1')
    expect(screen.getByRole('cell', { name: '152' })).toBeVisible()
    expect(screen.queryByText(/Синтетическое сообщение 1$/)).not.toBeInTheDocument()
    const issues = screen.getByText('Сообщения справа (53)').closest('details')!
    fireEvent.click(within(issues).getByText('Сообщения справа (53)'))
    expect(await within(issues).findByText(/Синтетическое сообщение 1$/)).toBeVisible()
    expect(within(issues).queryByText(/Синтетическое сообщение 25$/)).not.toBeInTheDocument()
    fireEvent.click(within(issues).getByRole('button', { name: 'Следующие' }))
    expect(within(issues).getByText(/Синтетическое сообщение 25$/)).toBeVisible()
    expect(api).toHaveBeenCalledOnce()
  } finally {
    vi.unstubAllGlobals()
  }
})
