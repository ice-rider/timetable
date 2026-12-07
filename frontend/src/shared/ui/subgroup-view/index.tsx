import type { SubgroupMode } from './model.ts'

const modes = [
  ['standard', 'Обычный'],
  ['first', 'Подгруппа 1'],
  ['second', 'Подгруппа 2'],
  ['emphasis', 'Обе с выделением'],
] as const

export function SubgroupView({
  mode,
  onChange,
}: {
  mode: SubgroupMode
  onChange: (mode: SubgroupMode) => void
}) {
  return (
    <div className="subgroup-view no-print" role="group" aria-label="Режим подгрупп">
      {modes.map(([value, label]) => (
        <button
          key={value}
          type="button"
          aria-pressed={mode === value}
          onClick={() => onChange(value)}
        >
          {label}
        </button>
      ))}
    </div>
  )
}
