import { expect, it } from 'vitest'
import { alternatingCards } from './alternating.ts'

it('only joins reciprocal alternatives with the same block and disjoint actual weeks', () => {
  const a = { id: 1, alternating_with: 2, day: 'MO', period: 2, duration: 2, weeks: [1, 5] }
  const b = { ...a, id: 2, alternating_with: 1, weeks: [2, 6] }
  expect(alternatingCards([a, b])).toEqual([[a, b]])
  for (const other of [
    { ...b, weeks: [2, 5] },
    { ...b, period: 3 },
    { ...b, day: 'TU' },
    { ...b, duration: 1 },
    { ...b, alternating_with: 3 },
  ])
    expect(alternatingCards([a, other])).toEqual([[a], [other]])
})
