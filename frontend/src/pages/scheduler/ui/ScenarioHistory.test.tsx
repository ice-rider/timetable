import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { ScenarioVersion } from '@/entities/scenario'
import { afterEach, expect, it, vi } from 'vitest'
import { orderHistory } from '../model/orderHistory.ts'
import { ScenarioHistory } from './ScenarioHistory.tsx'

afterEach(() => vi.unstubAllGlobals())

it('counts and orders unique lineage events even when the branch is very deep', () => {
  const versions: ScenarioVersion[] = [{ id: 1, scenario_id: 1, kind: 'root' }]
  for (let id = 2; id <= 5000; id++) {
    versions.push({ id, scenario_id: 1, kind: 'manual', parent_id: id - 1 })
  }
  versions.push({ id: 5001, scenario_id: 2, kind: 'root', parent_id: 2 }, versions[2]!)
  const rows = orderHistory(versions)
  expect(rows).toHaveLength(5001)
  expect(rows.at(-2)).toMatchObject({ version: { id: 5000 }, depth: 4999 })
  expect(rows.at(-1)).toMatchObject({ version: { id: 5001, scenario_id: 2 }, depth: 2 })
})

it('allows reopening a read-only preview and sends branch actions to the selected node owner', async () => {
  const open = vi.fn()
  const onBranch = vi.fn()
  const calls = vi.fn(async () => new Response(JSON.stringify({ id: 3 }), { status: 201 }))
  vi.stubGlobal('fetch', calls)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ScenarioHistory
        versions={[
          { id: 1, scenario_id: 1, kind: 'root' },
          { id: 2, scenario_id: 2, kind: 'root', parent_id: 1 },
          {
            id: 3,
            scenario_id: 2,
            kind: 'preview',
            parent_id: 2,
            preview_job_id: 'a',
            best_revision: 'b',
          },
        ]}
        onOpen={vi.fn()}
        onOpenPreview={open}
        onBranch={onBranch}
      />
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByRole('button', { name: /Предпросмотр · #3/ }))
  fireEvent.click(screen.getByRole('button', { name: 'Открыть предпросмотр' }))
  expect(open).toHaveBeenCalledWith('a', 'b')
  expect(screen.queryByRole('button', { name: 'Утвердить' })).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: /Корень сценария · #2/ }))
  fireEvent.change(screen.getByLabelText('Название ответвления'), { target: { value: 'Ветка' } })
  fireEvent.click(screen.getByRole('button', { name: 'Ответвить от версии' }))
  await waitFor(() => expect(onBranch).toHaveBeenCalledOnce())
  expect(calls).toHaveBeenCalledWith(
    '/api/scenarios/2/branches',
    expect.objectContaining({ method: 'POST' }),
  )
})

it('requires explicit confirmation and forwards the exact surplus before approval', async () => {
  const confirm = vi.fn((_message: string) => false)
  const requests = vi.fn(async (path: RequestInfo | URL, init?: RequestInit) => {
    if (path === '/api/schedules/17') return Response.json({ id: 17, surplus_hours: 8 })
    if (path === '/api/scenarios/1/versions/2/approve') return Response.json({ approved: true })
    throw new Error(`Unexpected request ${String(path)} ${init?.method ?? ''}`)
  })
  vi.stubGlobal('confirm', confirm)
  vi.stubGlobal('fetch', requests)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ScenarioHistory
        versions={[
          {
            id: 2,
            scenario_id: 1,
            kind: 'layer',
            layer: 'all_forms',
            schedule_id: 17,
            complete: true,
          },
        ]}
        selectedScheduleID={17}
        onOpen={vi.fn()}
        onOpenPreview={vi.fn()}
        onBranch={vi.fn()}
      />
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Утвердить' }))
  await waitFor(() => expect(confirm).toHaveBeenCalledWith(expect.stringContaining('8 акад. ч.')))
  expect(requests.mock.calls.map(([path]) => path)).toEqual(['/api/schedules/17'])
  confirm.mockReturnValue(true)
  const approve = await screen.findByRole('button', { name: 'Утвердить' })
  fireEvent.click(approve)
  await waitFor(() =>
    expect(requests).toHaveBeenCalledWith(
      '/api/scenarios/1/versions/2/approve',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ confirm_surplus_hours: 8 }),
      }),
    ),
  )
})

it('restores an owned historical schedule using the displayed scenario revision', async () => {
  const restored = vi.fn()
  const request = vi.fn(async (path: RequestInfo | URL, init?: RequestInit) => {
    expect(path).toBe('/api/scenarios/1/versions/2/restore')
    expect(JSON.parse(String(init?.body))).toEqual({ revision: 15 })
    return Response.json(
      {
        scenario_id: 1,
        version_id: 4,
        schedule_id: 44,
        restored_from_version_id: 2,
        revision: 16,
        layer: 'full_time',
        complete: true,
      },
      { status: 201 },
    )
  })
  const confirm = vi.fn((_message: string) => false)
  vi.stubGlobal('fetch', request)
  vi.stubGlobal('confirm', confirm)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ScenarioHistory
        versions={[
          { id: 2, scenario_id: 1, kind: 'manual', layer: 'full_time', schedule_id: 42 },
          { id: 3, scenario_id: 1, kind: 'manual', layer: 'full_time', schedule_id: 43 },
        ]}
        selectedVersionID={2}
        restoreContext={{
          scenarioID: 1,
          revision: 15,
          parentScheduleID: 43,
          activeJob: false,
          hasDraft: false,
          datasetMatches: true,
        }}
        onOpen={vi.fn()}
        onOpenPreview={vi.fn()}
        onBranch={vi.fn()}
        onRestored={restored}
      />
    </QueryClientProvider>,
  )
  const button = screen.getByRole('button', { name: 'Восстановить новой версией' })
  fireEvent.click(button)
  expect(request).not.toHaveBeenCalled()
  confirm.mockReturnValue(true)
  fireEvent.click(button)
  await waitFor(() =>
    expect(restored).toHaveBeenCalledWith(
      expect.objectContaining({ schedule_id: 44, restored_from_version_id: 2 }),
    ),
  )
})
