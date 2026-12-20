import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { blankDataset } from '@/entities/dataset'
import { SchedulerPage } from './index'

describe('scheduler upload step', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('routes a portable file from the common queue into the local editor, with no API writes', async () => {
    const writes: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((resource: RequestInfo | URL, init?: RequestInit) => {
        const path = String(resource)
        if (init?.method && init.method !== 'GET') writes.push(path)
        if (path === '/api/auth/me')
          return Promise.resolve(
            Response.json({
              id: 1,
              login: 'dispatcher',
              role: 'admin',
              display_name: 'Диспетчер',
            }),
          )
        if (path === '/api/demo/dataset') return Promise.resolve(Response.json({ enabled: false }))
        return Promise.resolve(Response.json([]))
      }),
    )
    const router = createMemoryRouter(
      [{ path: '/make-timetable/:step', element: <SchedulerPage /> }],
      { initialEntries: ['/make-timetable/upload'] },
    )
    render(
      <QueryClientProvider
        client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
      >
        <RouterProvider router={router} />
      </QueryClientProvider>,
    )
    const picker = await screen.findByLabelText('Выбрать файлы источников')
    const editor = document.querySelector<HTMLDetailsElement>('#dataset-editor')!
    expect(editor.open).toBe(false)
    expect(picker.compareDocumentPosition(editor) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    const source = blankDataset('Синтетический набор')
    source.groups = [{ key: 'TEST-GRP', course: 2, size: 15 }]
    fireEvent.change(picker, {
      target: { files: [new File([JSON.stringify(source)], 'opaque-dataset')] },
    })
    const open = await screen.findByRole('button', { name: 'Открыть в редакторе набора' })
    expect(editor.open).toBe(false)
    fireEvent.click(open)
    await waitFor(() => expect(editor.open).toBe(true))
    expect(router.state.location.hash).toBe('#dataset-editor')
    expect(editor).toHaveFocus()
    const summary = within(editor).getByText('учебных групп').parentElement!
    await waitFor(() => expect(within(summary).getByText('1')).toBeInTheDocument())
    expect(writes).toEqual([])
  })
})
