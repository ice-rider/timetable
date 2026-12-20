import { createBrowserRouter, Navigate } from 'react-router'
import { SchedulerPage } from '@/pages/scheduler'
import { RunsPage } from '@/pages/runs'
import { StatusPage } from '@/pages/status'
import { TimetablePage } from '@/pages/timetable'
import { AppLayout } from '../ui/AppLayout.tsx'

export const router = createBrowserRouter([
  {
    path: '/',
    element: <AppLayout />,
    children: [
      { index: true, element: <SchedulerPage /> },
      { path: 'make-timetable', element: <SchedulerPage /> },
      { path: 'make-timetable/:step', element: <SchedulerPage /> },
      { path: 'runs', element: <RunsPage /> },
      { path: 'runs/:runID', element: <RunsPage /> },
      { path: 'vizualize-timetable', element: <TimetablePage /> },
      { path: 'review', element: <Navigate to="/vizualize-timetable" replace /> },
      { path: 'status', element: <StatusPage /> },
    ],
  },
])
