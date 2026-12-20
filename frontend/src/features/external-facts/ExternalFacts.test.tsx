import { render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import { ExternalFacts } from './ExternalFacts'
import { externalScheduleRows, portablePERows } from './model'

it('renders exact hall times and an all-day VUC fact apart from grid lessons', () => {
  render(
    <ExternalFacts
      facts={externalScheduleRows(
        [
          {
            kind: 'ofp',
            day: 'MO',
            start_minute: 515,
            end_minute: 608,
            group_ids: [1],
            group_labels: ['A'],
            weeks: [2],
          },
          { kind: 'vuc', day: 'FR', group_ids: [1], group_labels: ['A'] },
          {
            kind: 'ofp',
            day: 'SU',
            start_minute: 600,
            end_minute: 690,
            group_ids: [2],
            group_labels: ['B'],
          },
        ],
        'A',
        2,
      )}
    />,
  )
  expect(screen.getByText(/08:35–10:08/)).toHaveTextContent('Зал (внешнее место)')
  expect(screen.getByText(/Весь день; время не задано/)).not.toHaveTextContent(/00:00|23:59/)
  expect(screen.queryByText(/10:00–11:30/)).not.toBeInTheDocument()
})

it('retains workbook weekday, off-grid minutes, and unknown exact dates', () => {
  const [fact] = portablePERows(
    [
      {
        source_id: 'pe-1',
        sheet: 'Blank',
        source_row: 7,
        group: 'A',
        day: 0,
        declared_period: 1,
        start_minute: 479,
        end_minute: 541,
      },
    ],
    new Set(['Blank:7']),
  )
  expect(fact).toMatchObject({
    weekday: 'MO',
    start: '07:59',
    end: '09:01',
    weekly: true,
    offGrid: true,
    place: 'Зал',
  })
})
