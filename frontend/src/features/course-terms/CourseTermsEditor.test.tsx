import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CourseTermsEditor } from './CourseTermsEditor'
import { type CourseTerm, type CourseTermsSnapshot } from './courseTerms'

const path = '/api/dataset-versions/17/course-terms'
const baseTerm: CourseTerm = { teaching_weeks: 12, confirmed: false }
function snapshot(revision = 2, course_term: CourseTerm | null = baseTerm): CourseTermsSnapshot {
  return {
    dataset_version_id: 17,
    revision,
    items: [
      {
        item_id: 41,
        discipline: 'Физика',
        kind: 'lecture',
        required_hours: 48,
        editable: true,
        course_term,
      },
      {
        item_id: 42,
        discipline: 'Механика',
        kind: 'lab',
        required_hours: 16,
        editable: false,
        reason: 'Лабораторные сроки фиксируются отдельно.',
        course_term: null,
      },
    ],
  }
}

function mount(version = 17, ownerID = 33) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <CourseTermsEditor
        ownerID={ownerID}
        datasetVersionID={version}
        visible
        versionPending={false}
        onRefreshVersion={vi.fn()}
      />
    </QueryClientProvider>,
  )
}

function open() {
  const details = screen.getByText('Сроки курсов').closest('details')!
  details.open = true
  fireEvent(details, new Event('toggle'))
}

async function selectPhysics() {
  fireEvent.click(await screen.findByRole('button', { name: /Физика · Лекция · №41/ }))
  return screen.getByRole('spinbutton', { name: 'Число учебных недель' })
}

describe('administrative course terms editor', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    sessionStorage.removeItem('timetable.course-term-drafts.v1.33')
    sessionStorage.removeItem('timetable.course-term-drafts.v1.34')
  })

  it('reads and saves only against the requested version and revision', async () => {
    const request = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      if (input === path && !init?.method) return Response.json(snapshot())
      if (input === `${path}/41` && init?.method === 'PUT') {
        return Response.json(
          snapshot(3, { teaching_weeks: 16, confirmed: true, draft_surplus_hours: 4 }),
        )
      }
      throw new Error(`Unexpected request: ${String(input)}`)
    })
    vi.stubGlobal('fetch', request)
    mount()
    expect(request).not.toHaveBeenCalled()
    open()
    const weeks = await selectPhysics()
    fireEvent.change(weeks, { target: { value: '16' } })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Срок подтверждён' }))
    const surplus = screen.getByRole('spinbutton', {
      name: 'Дополнительные академические часы в черновике',
    })
    fireEvent.change(surplus, { target: { value: '3' } })
    expect(screen.getByRole('button', { name: 'Сохранить срок' })).toBeDisabled()
    fireEvent.change(surplus, { target: { value: '4' } })
    fireEvent.click(screen.getByRole('button', { name: 'Сохранить срок' }))
    expect(await screen.findByText('Срок курса сохранён для новых сценариев.')).toBeInTheDocument()
    const put = request.mock.calls.find(([url]) => url === `${path}/41`)
    expect(JSON.parse(String(put?.[1]?.body))).toEqual({
      revision: 2,
      course_term: { start_week: 0, teaching_weeks: 16, confirmed: true, draft_surplus_hours: 4 },
    })
    fireEvent.click(screen.getByRole('button', { name: /Механика · Лабораторная · №42/ }))
    expect(screen.getByText('Лабораторные сроки фиксируются отдельно.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Сохранить срок' })).not.toBeInTheDocument()
  })

  it('preserves fields when a competing editor updates the revision', async () => {
    let conflict = false
    const writes: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: RequestInfo | URL, init?: RequestInit) => {
        if (url === path)
          return Response.json(
            conflict ? snapshot(3, { teaching_weeks: 15, confirmed: true }) : snapshot(),
          )
        if (url === `${path}/41` && init?.method === 'PUT') {
          writes.push(JSON.parse(String(init.body)))
          if (!conflict) {
            conflict = true
            return Response.json(
              { error: { code: 'course_terms_stale', message: 'Conflict' } },
              { status: 409 },
            )
          }
          return Response.json(snapshot(4, { teaching_weeks: 16, confirmed: false }))
        }
        throw new Error(`Unexpected request ${String(url)}`)
      }),
    )
    mount()
    open()
    const weeks = await selectPhysics()
    fireEvent.change(weeks, { target: { value: '16' } })
    fireEvent.click(screen.getByRole('button', { name: 'Сохранить срок' }))
    const rebase = await screen.findByRole('button', { name: 'Сравнил: оставить мои поля' })
    expect(weeks).toHaveValue(16)
    expect(screen.getByRole('button', { name: 'Сохранить срок' })).toBeDisabled()
    fireEvent.click(rebase)
    fireEvent.click(screen.getByRole('button', { name: 'Сохранить срок' }))
    await waitFor(() => expect(writes).toHaveLength(2))
    expect(writes[1]).toMatchObject({ revision: 3, course_term: { teaching_weeks: 16 } })
  })

  it('restores unsaved fields only for the same owner and dataset, without issuing a write', async () => {
    const request = vi.fn(async (url: RequestInfo | URL) =>
      Response.json({
        ...snapshot(),
        dataset_version_id: url === path ? 17 : 18,
      }),
    )
    vi.stubGlobal('fetch', request)
    const first = mount()
    open()
    fireEvent.change(await selectPhysics(), { target: { value: '19' } })
    await waitFor(() =>
      expect(sessionStorage.getItem('timetable.course-term-drafts.v1.33')).toContain(
        '"weeks":"19"',
      ),
    )
    expect(sessionStorage.getItem('timetable.course-term-drafts.v1.33')).not.toContain('Физика')
    first.unmount()

    const otherDataset = mount(18)
    open()
    expect(await selectPhysics()).toHaveValue(12)
    otherDataset.unmount()
    const otherOwner = mount(17, 34)
    open()
    expect(await selectPhysics()).toHaveValue(12)
    otherOwner.unmount()
    mount()
    open()
    expect(await selectPhysics()).toHaveValue(19)
    expect(request.mock.calls.map(([url]) => url)).toEqual([
      path,
      '/api/dataset-versions/18/course-terms',
      path,
      path,
    ])
  })
})
