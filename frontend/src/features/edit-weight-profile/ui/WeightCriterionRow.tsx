import { CRITERION_DESCRIPTIONS } from '@/entities/weight-profile'
import type { Row } from '../model/rows.ts'

type Props = {
  row: Row
  position: number
  canUp: boolean
  canDown: boolean
  dragging: boolean
  dragOver: boolean
  onDragStart: () => void
  onDragOver: () => void
  onDrop: () => void
  onDragEnd: () => void
  onToggle: (checked: boolean) => void
  onMove: (direction: -1 | 1) => void
  onWeightChange: (weight: number) => void
}

export function WeightCriterionRow({
  row,
  position,
  canUp,
  canDown,
  dragging,
  dragOver,
  onDragStart,
  onDragOver,
  onDrop,
  onDragEnd,
  onToggle,
  onMove,
  onWeightChange,
}: Props) {
  const checked = row.weight > 0
  const disabled = !checked
  return (
    <div
      role="listitem"
      className={`weight-row ${disabled ? 'disabled' : 'checked'} ${dragOver ? 'drag-over' : ''}`}
      draggable={checked}
      aria-grabbed={dragging}
      onDragStart={onDragStart}
      onDragOver={(e) => {
        e.preventDefault()
        onDragOver()
      }}
      onDrop={(e) => {
        e.preventDefault()
        onDrop()
      }}
      onDragEnd={onDragEnd}
    >
      <span className="weight-grip" aria-hidden="true">
        {checked ? '⠿' : ''}
      </span>
      <input
        type="checkbox"
        checked={checked}
        aria-label={`Критерий ${row.title} ${checked ? 'активен' : 'выключен'}`}
        onChange={(e) => onToggle(e.target.checked)}
      />
      <div className="weight-name">
        <span className="weight-title">{row.title}</span>
        <code className="weight-key">{row.key}</code>
        <span
          className="weight-help"
          title={CRITERION_DESCRIPTIONS[row.key]}
          aria-label={CRITERION_DESCRIPTIONS[row.key]}
          role="note"
        >
          ?
        </span>
      </div>
      <div className="weight-arrows">
        <button
          type="button"
          aria-label={`Поднять ${row.title}`}
          disabled={!canUp}
          onClick={() => onMove(-1)}
        >
          ↑
        </button>
        <button
          type="button"
          aria-label={`Опустить ${row.title}`}
          disabled={!canDown}
          onClick={() => onMove(1)}
        >
          ↓
        </button>
      </div>
      <label className="weight-input-label">
        <span className="sr-only">Вес {row.title}</span>
        <input
          type="number"
          min={0}
          step={row.key === 'historical_preferences' ? 0.01 : 1}
          inputMode={row.key === 'historical_preferences' ? 'decimal' : 'numeric'}
          value={row.weight}
          disabled={disabled}
          aria-label={`Вес ${row.title}`}
          onChange={(e) => onWeightChange(e.target.value === '' ? 0 : Number(e.target.value))}
        />
      </label>
      <span className="weight-order" aria-hidden="true">
        {position}
      </span>
    </div>
  )
}
