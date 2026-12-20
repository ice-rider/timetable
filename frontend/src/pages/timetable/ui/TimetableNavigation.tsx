import type { Screen } from '../model/useTimetableView.ts'

const SCREENS: { id: Screen; label: string }[] = [
  { id: 'single-teacher', label: 'Преподаватель' },
  { id: 'single-group', label: 'Группа' },
  { id: 'multi-teacher', label: 'Несколько преподавателей' },
  { id: 'room', label: 'Кабинеты' },
  { id: 'compare', label: 'Сравнение' },
  { id: 'violations', label: 'Накладки и окна' },
]

interface Props {
  screen: Screen
  onChange: (screen: Screen) => void
}

export function TimetableNavigation({ screen, onChange }: Props) {
  return (
    <nav className="app-nav no-print mb-3 flex flex-wrap gap-1 border-b border-slate-200">
      {SCREENS.map((item) => (
        <button
          key={item.id}
          type="button"
          onClick={() => onChange(item.id)}
          className={
            'app-nav-button ' +
            'rounded-t px-3 py-1.5 text-sm ' +
            (screen === item.id
              ? 'bg-white font-medium text-slate-900 shadow-sm ring-1 ring-slate-200'
              : 'text-slate-600 hover:bg-white/60')
          }
          aria-pressed={screen === item.id}
        >
          {item.label}
        </button>
      ))}
    </nav>
  )
}
