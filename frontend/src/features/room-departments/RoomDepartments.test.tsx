import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { RoomDepartments } from './RoomDepartments'

afterEach(() => vi.unstubAllGlobals())

it('filters without writing, cancels edits and saves a batch', async () => {
  const rooms = [1, 2].map((id) => ({
    id,
    building: 'North',
    name: `N${id}`,
    floor: String(id),
    status: 'available',
    equipment: id === 1 ? ['Projector'] : [],
    source: '01-Alpha',
    suggested_department: 'alpha',
    suggestion_status: 'resolved',
    confirmed: false,
    department_keys: [],
    shared: false,
    source_changed: false,
  }))
  const writes = vi.fn()
  vi.stubGlobal(
    'fetch',
    vi.fn(async (resource: string, init?: RequestInit) => {
      if (init?.method === 'PUT') writes(JSON.parse(String(init.body)))
      const body = resource.endsWith('/api/departments') ? [{ key: 'alpha', name: 'Alpha' }] : rooms
      return new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } })
    }),
  )
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <RoomDepartments />
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByText('Кафедры кабинетов'))
  const first = await screen.findByRole('checkbox', { name: 'North / N1' })
  fireEvent.click(first)
  fireEvent.click(screen.getByRole('button', { name: 'Отменить изменения' }))
  expect((first as HTMLInputElement).checked).toBe(false)

  fireEvent.change(screen.getByLabelText('Этаж'), { target: { value: '1' } })
  expect(screen.queryByRole('checkbox', { name: 'North / N2' })).toBeNull()
  expect(writes).not.toHaveBeenCalled()
  fireEvent.change(screen.getByLabelText('Этаж'), { target: { value: '' } })
  fireEvent.click(screen.getByRole('checkbox', { name: 'North / N1' }))
  fireEvent.click(screen.getByRole('checkbox', { name: 'North / N2' }))
  fireEvent.click(screen.getByRole('checkbox', { name: 'Общий фонд' }))
  fireEvent.click(screen.getByRole('button', { name: 'Подтвердить' }))
  await waitFor(() =>
    expect(writes).toHaveBeenCalledWith({
      room_ids: [1, 2],
      department_keys: ['alpha'],
      shared: true,
      clear: false,
    }),
  )
})
