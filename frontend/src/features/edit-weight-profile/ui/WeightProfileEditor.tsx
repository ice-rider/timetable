import { useState } from 'react'
import {
  DEFAULT_WEIGHTS,
  normalizeWeights,
  type WeightProfile,
  type Weights,
} from '@/entities/weight-profile'
import { toWeights } from '../model/rows.ts'
import { useWeightRows } from '../model/useWeightRows.ts'
import { WeightCriterionRow } from './WeightCriterionRow.tsx'

interface WeightProfileEditorProps {
  weights: Weights
  onChange: (weights: Weights) => void
  profiles?: WeightProfile[]
  selectedProfileId?: number | null
  onSelectProfile?: (id: number | null) => void
  onSaveProfile?: (name: string, weights: Weights) => void
  onDeleteProfile?: (id: number) => void
}

export function WeightProfileEditor({
  weights,
  onChange,
  profiles = [],
  selectedProfileId = null,
  onSelectProfile,
  onSaveProfile,
  onDeleteProfile,
}: WeightProfileEditorProps) {
  const rows = useWeightRows(weights, onChange)
  const [profileName, setProfileName] = useState('')

  function selectProfile(id: number | null) {
    onSelectProfile?.(id)
    const profile = profiles.find((item) => item.id === id)
    rows.resetRows(id == null ? { ...DEFAULT_WEIGHTS } : normalizeWeights(profile?.weights ?? {}))
  }

  function saveProfile(name: string, nextWeights: Weights) {
    onSaveProfile?.(name, nextWeights)
    rows.resetRows(normalizeWeights(nextWeights))
  }

  function deleteProfile(id: number) {
    onDeleteProfile?.(id)
    rows.resetRows({ ...DEFAULT_WEIGHTS })
  }

  return (
    <section className="weight-profile-editor" aria-label="Мягкие критерии и веса">
      <div className="weight-profile-heading">
        <div>
          <h3>Мягкие критерии</h3>
          <p className="muted">
            Больший вес даёт правилу больший вклад в оценку. Вес 0 отключает мягкое правило. Жёсткие
            запреты действуют независимо от весов. Активные правила отсортированы по весу.
          </p>
        </div>
        <span className="weight-total" title="Сумма весов активных критериев">
          Σ {rows.totalWeight}
        </span>
      </div>

      {rows.equalHigh && (
        <p className="weight-warning" role="status">
          ⚠️ Всем активным критериям поставлен одинаково высокий вес. Относительные приоритеты не
          изменятся — к хорошему результату это не приведёт.
        </p>
      )}

      {profiles.length > 0 && onSelectProfile && (
        <label className="field weight-profile-select">
          Профиль весов
          <select
            value={selectedProfileId ?? ''}
            onChange={(e) => selectProfile(e.target.value ? Number(e.target.value) : null)}
          >
            <option value="">Без сохранённого профиля</option>
            {profiles.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        </label>
      )}

      <div className="weight-list" role="list">
        {rows.ordered.map((row, index) => (
          <WeightCriterionRow
            key={row.key}
            row={row}
            position={index + 1}
            canUp={index > 0 && index < rows.activeCount}
            canDown={index < rows.activeCount - 1}
            dragging={rows.dragKey === row.key}
            dragOver={rows.dragOverKey === row.key}
            onDragStart={() => rows.onDragStart(row.key)}
            onDragOver={() => rows.setDragOverKey(row.key)}
            onDrop={() => rows.onDrop(row.key)}
            onDragEnd={rows.clearDrag}
            onToggle={(checked) => rows.toggle(row.key, checked)}
            onMove={(direction) => rows.move(row.key, direction)}
            onWeightChange={(weight) => rows.setWeight(row.key, weight)}
          />
        ))}
      </div>

      {rows.equalHigh && (
        <p className="weight-warning" role="status">
          ⚠️ Всем активным критериям поставлен одинаково высокий вес. Относительные приоритеты не
          изменятся — к хорошему результату это не приведёт.
        </p>
      )}

      {onSaveProfile && (
        <div className="weight-profile-save">
          <label className="field">
            Название профиля
            <input
              value={profileName}
              onChange={(e) => setProfileName(e.target.value)}
              placeholder="Например, компактный учебный день"
            />
          </label>
          <button
            type="button"
            className="quiet-button"
            disabled={!profileName.trim()}
            onClick={() => saveProfile(profileName.trim(), toWeights(rows.ordered))}
          >
            Сохранить профиль
          </button>
        </div>
      )}

      {selectedProfileId != null && onDeleteProfile && (
        <button
          type="button"
          className="quiet-button danger"
          onClick={() => deleteProfile(selectedProfileId)}
        >
          Удалить профиль
        </button>
      )}

      <div className="sr-only" aria-live="polite">
        {rows.live}
      </div>
    </section>
  )
}
