const aliases: Record<string, string> = {
  mo: 'MO',
  mon: 'MO',
  пн: 'MO',
  понедельник: 'MO',
  tu: 'TU',
  tue: 'TU',
  вт: 'TU',
  вторник: 'TU',
  we: 'WE',
  wed: 'WE',
  ср: 'WE',
  среда: 'WE',
  th: 'TH',
  thu: 'TH',
  чт: 'TH',
  четверг: 'TH',
  fr: 'FR',
  fri: 'FR',
  пт: 'FR',
  пятница: 'FR',
  sa: 'SA',
  sat: 'SA',
  сб: 'SA',
  суббота: 'SA',
  su: 'SU',
  sun: 'SU',
  вс: 'SU',
  воскресенье: 'SU',
}
export const dayOf = (value?: string) => {
  const key = (value ?? '').trim().toLowerCase().replace(/\.$/u, '')
  return Object.prototype.hasOwnProperty.call(aliases, key) ? aliases[key] : undefined
}
