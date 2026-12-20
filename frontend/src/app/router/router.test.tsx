import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import { act } from 'react'
import { RouterProvider } from 'react-router'
import { expect, it, vi } from 'vitest'
import { router } from './index.tsx'

it('renders scheduler aliases and status and redirects review to visualization', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      if (url === '/api/healthz') return Response.json({ status: 'ok' })
      if (url === '/api/auth/me' || url === '/api/auth/refresh')
        return new Response(null, { status: 401 })
      throw new Error('Unexpected request: ' + url)
    }),
  )
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  try {
    render(
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    )
    expect(await screen.findByRole('heading', { name: 'Вход в рабочее место' })).toBeInTheDocument()
    await act(() => router.navigate('/make-timetable'))
    expect(screen.getByRole('heading', { name: 'Вход в рабочее место' })).toBeInTheDocument()
    await act(() => router.navigate('/status'))
    await waitFor(() => expect(screen.getByTestId('api-status')).toHaveTextContent('работает'))
    await act(() => router.navigate('/review'))
    expect(router.state.location.pathname).toBe('/vizualize-timetable')
    expect(screen.getByRole('heading', { name: 'Визуализация расписания' })).toBeInTheDocument()
  } finally {
    router.dispose()
    queryClient.clear()
    vi.unstubAllGlobals()
  }
})
