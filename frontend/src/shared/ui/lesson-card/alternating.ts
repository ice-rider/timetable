export function alternatingCards<T extends { id: number; alternating_with?: number }>(
  lessons: T[],
): T[][] {
  const byId = new Map(lessons.map((lesson) => [lesson.id, lesson]))
  const displayed = new Set<number>()
  const cards: T[][] = []
  for (const lesson of lessons) {
    if (displayed.has(lesson.id)) continue
    const partner = lesson.alternating_with ? byId.get(lesson.alternating_with) : undefined
    cards.push(partner ? [lesson, partner] : [lesson])
    displayed.add(lesson.id)
    if (partner) displayed.add(partner.id)
  }
  return cards
}
