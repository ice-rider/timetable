import { useEffect, useRef } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { PENDING_TTX_STORAGE_KEY } from '@/shared/lib/timetable-handoff'

export function useGeneratedTimetable(uploadFiles: (files: File[]) => Promise<void>) {
  const { pathname, search } = useLocation()
  const navigate = useNavigate()
  const consumed = useRef(false)
  const requested = new URLSearchParams(search).get('generated') === '1'

  useEffect(() => {
    if (consumed.current || !requested) return

    consumed.current = true
    const ttx = window.sessionStorage.getItem(PENDING_TTX_STORAGE_KEY)
    if (!ttx) return

    window.sessionStorage.removeItem(PENDING_TTX_STORAGE_KEY)
    window.setTimeout(() => {
      void uploadFiles([
        new File([ttx], 'generated-schedule.ttx', { type: 'application/x-ndjson' }),
      ])
    }, 0)
    navigate(pathname, { replace: true })
  }, [navigate, pathname, requested, uploadFiles])

  return requested && !window.sessionStorage.getItem(PENDING_TTX_STORAGE_KEY)
}
