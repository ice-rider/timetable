type AlternatingLesson = {
  id: number
  alternating_with?: number
  day?: string
  period?: number
  duration?: number
  weeks?: number[]
  parity?: 'every' | 'odd' | 'even'
}

function isPair(a: AlternatingLesson, b: AlternatingLesson): boolean {
  if (a.id === b.id || b.alternating_with !== a.id) return false
  if (a.day !== b.day || a.period !== b.period || (a.duration ?? 1) !== (b.duration ?? 1))
    return false
  if (a.weeks?.length && b.weeks?.length) {
    return !a.weeks.some((week) => b.weeks?.includes(week))
  }
  return (a.parity === 'odd' && b.parity === 'even') || (a.parity === 'even' && b.parity === 'odd')
}

export function alternatingCards<T extends AlternatingLesson>(lessons: T[]): T[][] {
  const byId = new Map(lessons.map((lesson) => [lesson.id, lesson]))
  const displayed = new Set<number>()
  const cards: T[][] = []
  for (const lesson of lessons) {
    if (displayed.has(lesson.id)) continue
    const partner = lesson.alternating_with ? byId.get(lesson.alternating_with) : undefined
    const pair =
      partner && !displayed.has(partner.id) && isPair(lesson, partner) ? partner : undefined
    cards.push(pair ? [lesson, pair] : [lesson])
    displayed.add(lesson.id)
    if (pair) displayed.add(pair.id)
  }
  return cards
}
